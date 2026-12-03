package auth

import (
	"context"
	"errors"
	"fmt"
	"io"

	"golang.org/x/term"
)

var ErrAuthenticationRejected = errors.New("PAM rejected authentication")

var ErrConversationCancelled = errors.New("authentication cancelled")
var ErrNewAuthTokenRequired = errors.New("PAM requires an authentication token change")

type PromptStyle int

const (
	PromptVisible PromptStyle = iota
	PromptHidden
)

// Prompt contains PAM's label, echo policy, and messages preceding this prompt.
// Responses are never diagnostic data and must not be retained by an adapter.
type Prompt struct {
	Style   PromptStyle
	Text    string
	Notices []Notice
}

// Conversation is synchronous: each prompt receives its own response. Messages
// are delivered once, before the next prompt or at the end of a PAM stage.
type Conversation interface {
	Prompt(Prompt) (string, error)
	Messages([]Notice) error
}

type ConversationAuthenticator interface {
	AuthenticateConversation(Conversation, string) (LoginSession, error)
}

type ConversationContext struct{ Context context.Context }

// ConsoleConversation retains the supplied streams and real input descriptor.
// It reads no credentials until PAM asks for a response.
type ConsoleConversation struct {
	input            io.Reader
	output, errors   io.Writer
	password         PasswordReader
	context          context.Context
	passwordOverride bool
}

// NewConsoleConversation accepts PasswordReader and ConversationContext options;
// later options of the same type win.
func NewConsoleConversation(input io.Reader, output, errorOutput io.Writer, opts ...any) (*ConsoleConversation, error) {
	conversation := &ConsoleConversation{input: input, output: output, errors: errorOutput, password: term.ReadPassword, context: context.Background()}
	if input == nil || output == nil || errorOutput == nil {
		return nil, fmt.Errorf("console conversation requires input and output streams")
	}
	for _, raw := range opts {
		switch option := raw.(type) {
		case PasswordReader:
			if option == nil {
				return nil, fmt.Errorf("nil password reader")
			}
			conversation.password = option
			conversation.passwordOverride = true
		case ConversationContext:
			if option.Context == nil {
				return nil, fmt.Errorf("nil conversation context")
			}
			conversation.context = option.Context
		default:
			return nil, fmt.Errorf("unsupported console conversation option %T", raw)
		}
	}
	return conversation, nil
}

func (conversation *ConsoleConversation) Messages(notices []Notice) error {
	return FlushNotices(notices, conversation.output, conversation.errors)
}

func (conversation *ConsoleConversation) Prompt(prompt Prompt) (string, error) {
	if err := conversation.context.Err(); err != nil {
		return "", errors.Join(ErrConversationCancelled, err)
	}
	if err := conversation.Messages(prompt.Notices); err != nil {
		return "", err
	}
	fd := -1
	if file, ok := conversation.input.(interface{ Fd() uintptr }); ok {
		fd = int(file.Fd())
	}
	if (!conversation.passwordOverride || prompt.Style == PromptVisible) && fd >= 0 && term.IsTerminal(fd) {
		response, err := readTerminalResponse(conversation.context, fd, prompt.Style, prompt.Text, conversation.output)
		_, newlineErr := fmt.Fprintln(conversation.output)
		if err != nil || newlineErr != nil {
			return "", errors.Join(err, newlineErr)
		}
		return response, errors.Join(err, newlineErr)
	}
	if _, err := fmt.Fprint(conversation.output, prompt.Text); err != nil {
		return "", err
	}
	switch prompt.Style {
	case PromptVisible:
		return readPromptLine(conversation.input)
	case PromptHidden:
		response, err := conversation.password(fd)
		if err != nil {
			return "", err
		}
		if _, err := fmt.Fprintln(conversation.output); err != nil {
			return "", err
		}
		return string(response), nil
	default:
		return "", fmt.Errorf("unsupported conversation prompt style %d", prompt.Style)
	}
}

// fixedConversation is the compatibility boundary for callers which already
// supplied credentials. It supports each credential once and rejects extra
// challenges instead of recycling answers. The interactive CLI does not use it.
type fixedConversation struct {
	username, password string
	visible, hidden    bool
	notices            *noticeBuffer
}

func (conversation *fixedConversation) Messages(notices []Notice) error {
	for _, notice := range notices {
		conversation.notices.Add(notice.Style, notice.Text)
	}
	return nil
}

func (conversation *fixedConversation) Prompt(prompt Prompt) (string, error) {
	if err := conversation.Messages(prompt.Notices); err != nil {
		return "", err
	}
	switch prompt.Style {
	case PromptVisible:
		if conversation.visible {
			return "", fmt.Errorf("fixed credentials cannot answer additional visible PAM prompts; use an interactive conversation")
		}
		conversation.visible = true
		response := conversation.username
		conversation.username = ""
		return response, nil
	case PromptHidden:
		if conversation.hidden {
			return "", fmt.Errorf("fixed credentials cannot answer additional hidden PAM prompts; use an interactive conversation")
		}
		conversation.hidden = true
		response := conversation.password
		conversation.password = ""
		return response, nil
	default:
		return "", fmt.Errorf("unsupported conversation prompt style %d", prompt.Style)
	}
}
