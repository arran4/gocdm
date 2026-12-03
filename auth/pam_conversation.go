package auth

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// StageError identifies a PAM operation without including any response values.
type StageError struct {
	Stage string
	Err   error
}

type CleanupError struct{ Err error }

func (err *CleanupError) Error() string { return "PAM cleanup: " + err.Err.Error() }
func (err *CleanupError) Unwrap() error { return err.Err }

type ConversationError struct{ Err error }

func (err *ConversationError) Error() string { return "PAM conversation: " + err.Err.Error() }
func (err *ConversationError) Unwrap() error { return err.Err }

// Retry only an ordinary credential rejection after successful teardown.
// Policy, transport, cancellation and cleanup failures require a fresh action.
func RetryableAuthentication(err error) bool {
	var stage *StageError
	var cleanup *CleanupError
	var conversation *ConversationError
	return errors.Is(err, ErrAuthenticationRejected) && errors.As(err, &stage) && stage.Stage == "PAM authentication" && !errors.As(err, &cleanup) && !errors.As(err, &conversation) && !errors.Is(err, ErrConversationCancelled)
}

func (err *StageError) Error() string { return err.Stage + " failed: " + err.Err.Error() }
func (err *StageError) Unwrap() error { return err.Err }

type conversationState struct {
	mu           sync.Mutex
	conversation Conversation
	pending      noticeBuffer
	failure      error
	reported     bool
}

func (state *conversationState) respond(style pamConvStyle, text string) (string, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.failure != nil {
		state.reported = false
		return "", state.failure
	}
	switch style {
	case convTextInfo:
		state.pending.Add(NoticeInfo, text)
		return "", nil
	case convErrorMsg:
		state.pending.Add(NoticeError, text)
		return "", nil
	case convPromptEchoOn, convPromptEchoOff:
		promptStyle := PromptVisible
		if style == convPromptEchoOff {
			promptStyle = PromptHidden
		}
		response, err := state.conversation.Prompt(Prompt{Style: promptStyle, Text: text, Notices: state.pending.Drain()})
		if err != nil {
			err = &ConversationError{Err: err}
			state.failure = err
			state.reported = false
		}
		return response, err
	default:
		state.failure = &ConversationError{Err: fmt.Errorf("unsupported PAM conversation style %d", style)}
		state.reported = false
		return "", state.failure
	}
}

func (state *conversationState) finishStage(stage string, operation error) error {
	state.mu.Lock()
	defer state.mu.Unlock()
	var delivery error
	if notices := state.pending.Drain(); len(notices) > 0 {
		delivery = state.conversation.Messages(notices)
		if delivery != nil {
			delivery = &ConversationError{Err: delivery}
		}
	}
	if delivery != nil && state.failure == nil {
		state.failure, delivery = delivery, nil
		state.reported = false
	}
	var failure error
	if !state.reported {
		failure = state.failure
		state.reported = true
	}
	combined := errors.Join(operation, failure, delivery)
	if combined != nil {
		return &StageError{Stage: stage, Err: combined}
	}
	return nil
}

type pamTokenChanger interface{ ChangeAuthToken() error }

func runPAMConversation(conversation Conversation, tty string, start func(func(pamConvStyle, string) (string, error)) (pamHandle, error)) (LoginSession, error) {
	if conversation == nil {
		return nil, fmt.Errorf("PAM conversation is required")
	}
	state := &conversationState{conversation: conversation}
	handle, err := start(state.respond)
	if err = state.finishStage("PAM start", err); err != nil {
		if handle != nil {
			err = errors.Join(err, state.finishStage("PAM end", handle.End()))
		}
		return nil, err
	}
	if handle == nil {
		return nil, fmt.Errorf("PAM start returned no transaction")
	}
	abort := func(stage string, cause error) (LoginSession, error) {
		return nil, formatStageError(stage, cause, "", state.finishStage("PAM end", handle.End()))
	}
	if tty != "" {
		if err := state.finishStage("PAM TTY assignment", handle.SetItemTTY(tty)); err != nil {
			return abort("PAM setup failed", err)
		}
	}
	if err := state.finishStage("PAM authentication", handle.Authenticate()); err != nil {
		return abort("PAM authentication failed", err)
	}
	accountErr := handle.AcctMgmt()
	if errors.Is(accountErr, ErrNewAuthTokenRequired) {
		// Consume expiry messages before changing tokens. The configured PAM stack
		// supplies every current/new/confirmation prompt and enforces its policy.
		if err := state.finishStage("PAM account policy", nil); err != nil {
			return abort("account management failed", err)
		}
		changer, ok := handle.(pamTokenChanger)
		if !ok {
			return abort("account management failed", fmt.Errorf("%w; this PAM backend cannot change tokens; update the password through a supported login or passwd", accountErr))
		}
		if err := state.finishStage("PAM password change", changer.ChangeAuthToken()); err != nil {
			return abort("password change failed", err)
		}
	} else if err := state.finishStage("PAM account policy", accountErr); err != nil {
		return abort("account management failed", err)
	}
	username, identityErr := handle.GetItemUser()
	if err := state.finishStage("PAM canonical identity", identityErr); err != nil {
		return abort("PAM canonical identity failed", err)
	}
	if username == "" || username != strings.TrimSpace(username) {
		return abort("PAM canonical identity failed", fmt.Errorf("PAM returned an empty or invalid canonical account"))
	}
	var legacy *noticeBuffer
	if fixed, ok := conversation.(*fixedConversation); ok {
		legacy = fixed.notices
	}
	return &managedLoginSession{handle: handle, username: username, conversation: state, notices: legacy}, nil
}
