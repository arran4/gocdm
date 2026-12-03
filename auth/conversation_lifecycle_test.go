package auth

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

type scriptedConversation struct {
	responses      []string
	prompts        []Prompt
	messages       []Notice
	failAt         int
	failure        error
	messageFailure error
}

func (conversation *scriptedConversation) Prompt(prompt Prompt) (string, error) {
	index := len(conversation.prompts)
	conversation.prompts = append(conversation.prompts, prompt)
	conversation.messages = append(conversation.messages, prompt.Notices...)
	if conversation.failure != nil && index == conversation.failAt {
		return "", conversation.failure
	}
	if index >= len(conversation.responses) {
		return "", errors.New("unexpected prompt")
	}
	return conversation.responses[index], nil
}
func (conversation *scriptedConversation) Messages(notices []Notice) error {
	conversation.messages = append(conversation.messages, notices...)
	return conversation.messageFailure
}
func startFakeConversation(conversation Conversation, handle *fakePAMHandle) (LoginSession, error) {
	return runPAMConversation(conversation, "tty2", func(respond func(pamConvStyle, string) (string, error)) (pamHandle, error) {
		handle.conv = respond
		return handle, nil
	})
}

func TestPAMConversationUsesDistinctResponsesAndOrderedNotices(t *testing.T) {
	t.Parallel()
	conversation := &scriptedConversation{responses: []string{"entered-user", "password-response", "654321"}}
	handle := &fakePAMHandle{pamUser: "canonical-user", onAuth: func(respond func(pamConvStyle, string) (string, error)) {
		_, _ = respond(convTextInfo, "Before identity")
		for index, request := range []struct {
			style pamConvStyle
			text  string
		}{{convPromptEchoOn, "Account:"}, {convPromptEchoOff, "Secret:"}, {convPromptEchoOff, "Verification code:"}} {
			response, err := respond(request.style, request.text)
			if err != nil || response != conversation.responses[index] {
				t.Fatalf("prompt %d did not receive its distinct response", index)
			}
		}
		_, _ = respond(convTextInfo, "Authentication complete")
	}, onAcctMgmt: func(respond func(pamConvStyle, string) (string, error)) {
		_, _ = respond(convErrorMsg, "Account notice")
	}, onOpen: func(respond func(pamConvStyle, string) (string, error)) {
		_, _ = respond(convTextInfo, "Session notice")
	}, onClose: func(respond func(pamConvStyle, string) (string, error)) {
		_, _ = respond(convTextInfo, "Logout notice")
	}}
	transaction, err := startFakeConversation(conversation, handle)
	if err != nil {
		t.Fatal(err)
	}
	if transaction.Username() != "canonical-user" {
		t.Fatal("canonical identity was lost")
	}
	if err := transaction.OpenSession(); err != nil {
		t.Fatal(err)
	}
	if err := transaction.CloseSession(); err != nil {
		t.Fatal(err)
	}
	if err := transaction.CloseSession(); err != nil {
		t.Fatal(err)
	}
	if got := transaction.DrainNotices(); len(got) != 0 {
		t.Fatalf("interactive notices would be duplicated: %v", got)
	}
	want := []Notice{{NoticeInfo, "Before identity"}, {NoticeInfo, "Authentication complete"}, {NoticeError, "Account notice"}, {NoticeInfo, "Session notice"}, {NoticeInfo, "Logout notice"}}
	if !reflect.DeepEqual(conversation.messages, want) {
		t.Fatalf("notice order=%v", conversation.messages)
	}
	if len(conversation.prompts) != 3 || conversation.prompts[0].Style != PromptVisible || conversation.prompts[1].Style != PromptHidden || conversation.prompts[2].Style != PromptHidden {
		t.Fatal("echo policy changed")
	}
	if strings.Count(strings.Join(handle.events, "|"), "end") != 1 {
		t.Fatalf("transaction ended more than once: %v", handle.events)
	}
}

func TestPAMConversationCancellationCannotBeIgnoredByModule(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"authentication", "account", "credentials", "open", "close"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			conversation := &scriptedConversation{failure: ErrConversationCancelled}
			handle := &fakePAMHandle{}
			prompt := func(respond func(pamConvStyle, string) (string, error)) {
				_, _ = respond(convPromptEchoOff, "Challenge:")
			}
			switch stage {
			case "authentication":
				handle.onAuth = prompt
			case "account":
				handle.onAcctMgmt = prompt
			case "credentials":
				handle.onSetCred = func(flag pamCredFlag, respond func(pamConvStyle, string) (string, error)) {
					if flag == credEstablish {
						prompt(respond)
					}
				}
			case "open":
				handle.onOpen = prompt
			case "close":
				handle.onClose = prompt
			}
			transaction, err := startFakeConversation(conversation, handle)
			if err == nil {
				err = transaction.OpenSession()
			}
			if err == nil {
				err = transaction.CloseSession()
			}
			if !errors.Is(err, ErrConversationCancelled) {
				t.Fatalf("ignored cancellation at %s: %v", stage, err)
			}
			if transaction != nil {
				if cleanup := transaction.CloseSession(); cleanup != nil {
					t.Fatal(cleanup)
				}
			}
			if strings.Count(strings.Join(handle.events, "|"), "end") != 1 {
				t.Fatalf("cleanup=%v", handle.events)
			}
			if stage == "open" && !strings.Contains(strings.Join(handle.events, "|"), "close_session|setcred:delete|end") {
				t.Fatalf("opened resources not rolled back: %v", handle.events)
			}
		})
	}
}

func TestPAMEssentialFailuresPreserveCleanupCauses(t *testing.T) {
	t.Parallel()
	failure := errors.New("essential failure")
	cleanup := errors.New("cleanup failure")
	for _, stage := range []string{"tty", "canonical", "canonical-empty", "environment", "notice"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			conversation := &scriptedConversation{}
			handle := &fakePAMHandle{endErr: cleanup}
			switch stage {
			case "tty":
				handle.ttyErr = failure
			case "canonical":
				handle.userErr = failure
			case "canonical-empty":
				handle.pamUser = " "
			case "environment":
				handle.envErr = failure
			case "notice":
				conversation.messageFailure = failure
				handle.onAuth = func(respond func(pamConvStyle, string) (string, error)) { _, _ = respond(convTextInfo, "Notice") }
			}
			transaction, err := startFakeConversation(conversation, handle)
			if stage == "environment" {
				if err != nil {
					t.Fatal(err)
				}
				_, err = transaction.Env()
				err = errors.Join(err, transaction.CloseSession())
			}
			if stage != "canonical-empty" && !errors.Is(err, failure) {
				t.Fatalf("lost essential cause: %v", err)
			}
			if !errors.Is(err, cleanup) {
				t.Fatalf("lost teardown cause: %v", err)
			}
			if strings.Count(strings.Join(handle.events, "|"), "end") != 1 {
				t.Fatalf("cleanup=%v", handle.events)
			}
		})
	}
}

func TestPAMExpiredTokenUsesNewPromptsWithoutReauthentication(t *testing.T) {
	t.Parallel()
	conversation := &scriptedConversation{responses: []string{"new-response", "new-confirmation"}}
	handle := &fakePAMHandle{acctErr: ErrNewAuthTokenRequired, onToken: func(respond func(pamConvStyle, string) (string, error)) {
		for index, label := range []string{"New token:", "Confirm token:"} {
			response, err := respond(convPromptEchoOff, label)
			if err != nil || response != conversation.responses[index] {
				t.Fatal("password change reused an unrelated response")
			}
		}
	}}
	transaction, err := startFakeConversation(conversation, handle)
	if err != nil {
		t.Fatal(err)
	}
	if err := transaction.CloseSession(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(handle.events, []string{"set_tty:tty2", "authenticate", "acct_mgmt", "change_token", "get_user", "end"}) {
		t.Fatalf("password policy order=%v", handle.events)
	}
}

func TestOnlyCleanCredentialRejectionIsRetryable(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"ordinary rejection", "conversation failure", "cleanup failure", "account policy"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			conversation := &scriptedConversation{}
			handle := &fakePAMHandle{authErr: ErrAuthenticationRejected}
			switch scenario {
			case "conversation failure":
				conversation.failure = errors.New("input unavailable")
				handle.onAuth = func(respond func(pamConvStyle, string) (string, error)) {
					_, _ = respond(convPromptEchoOff, "Challenge:")
				}
			case "cleanup failure":
				handle.endErr = errors.New("native end failed")
			case "account policy":
				handle.authErr = nil
				handle.acctErr = ErrAuthenticationRejected
			}
			transaction, err := startFakeConversation(conversation, handle)
			if err == nil || transaction != nil {
				t.Fatal("failed authentication returned a transaction")
			}
			if RetryableAuthentication(err) != (scenario == "ordinary rejection") {
				t.Fatalf("unsafe retry decision at %s: %v", scenario, err)
			}
		})
	}
}
