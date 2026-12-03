package auth

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"io"
	"strings"
	"testing"
)

//go:embed testdata/conversation/*
var conversationFixtures embed.FS

func TestConsoleConversationUsesActualSequenceAndDescriptor(t *testing.T) {
	t.Parallel()
	input, err := conversationFixtures.Open("testdata/conversation/visible.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	notice, err := conversationFixtures.ReadFile("testdata/conversation/notices.txt")
	if err != nil {
		t.Fatal(err)
	}
	var output, diagnostics bytes.Buffer
	hidden := []string{"password-response", "654321"}
	index := 0
	conversation, err := NewConsoleConversation(descriptorReader{Reader: input, descriptor: 57}, &output, &diagnostics, PasswordReader(func(fd int) ([]byte, error) {
		if fd != 57 {
			t.Fatalf("foreign input descriptor %d", fd)
		}
		response := hidden[index]
		index++
		return []byte(response), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	for index, prompt := range []Prompt{{Style: PromptVisible, Text: "Account: ", Notices: []Notice{{NoticeInfo, string(notice)}}}, {Style: PromptHidden, Text: "Password challenge: "}, {Style: PromptHidden, Text: "Verification: "}, {Style: PromptVisible, Text: "Additional visible challenge: "}} {
		response, err := conversation.Prompt(prompt)
		want := []string{"entered-user", "password-response", "654321", "visible-challenge"}[index]
		if err != nil || response != want {
			t.Fatalf("sequence failed at prompt %d: %v", index, err)
		}
	}
	if !strings.HasPrefix(output.String(), string(notice)) || !strings.Contains(output.String(), "Verification:") {
		t.Fatal("PAM labels/notices were lost")
	}
	for _, secret := range append(hidden, "entered-user", "visible-challenge") {
		if strings.Contains(output.String()+diagnostics.String(), secret) {
			t.Fatal("adapter wrote a response")
		}
	}
}

type conversationFailWriter struct{ failure error }

func (writer conversationFailWriter) Write([]byte) (int, error) { return 0, writer.failure }

func TestConsoleFailuresAndOptionsAreLocal(t *testing.T) {
	t.Parallel()
	failure := errors.New("output unavailable")
	conversation, err := NewConsoleConversation(strings.NewReader(""), conversationFailWriter{failure}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.Prompt(Prompt{Style: PromptHidden, Text: "Challenge:"}); !errors.Is(err, failure) {
		t.Fatalf("output cause lost: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	conversation, err = NewConsoleConversation(strings.NewReader(""), io.Discard, io.Discard, ConversationContext{Context: ctx})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.Prompt(Prompt{Style: PromptVisible}); !errors.Is(err, ErrConversationCancelled) || !errors.Is(err, context.Canceled) {
		t.Fatalf("context cancellation lost: %v", err)
	}
	conversation, err = NewConsoleConversation(strings.NewReader(""), io.Discard, io.Discard, PasswordReader(func(int) ([]byte, error) { t.Fatal("earlier reader called"); return nil, nil }), PasswordReader(func(int) ([]byte, error) { return []byte("last-reader"), nil }))
	if err != nil {
		t.Fatal(err)
	}
	if response, err := conversation.Prompt(Prompt{Style: PromptHidden}); err != nil || response != "last-reader" {
		t.Fatalf("option precedence failed: %v", err)
	}
	if err := FlushNotices([]Notice{{NoticeError, "Policy notice"}}, io.Discard, conversationFailWriter{failure}); !errors.Is(err, failure) {
		t.Fatalf("notice writer failure lost: %v", err)
	}
}

func TestFixedCredentialsFailClosedOnAdditionalChallenges(t *testing.T) {
	t.Parallel()
	handle := &fakePAMHandle{onAuth: func(respond func(pamConvStyle, string) (string, error)) {
		_, _ = respond(convPromptEchoOff, "First challenge:")
		_, _ = respond(convPromptEchoOff, "Second challenge:")
	}}
	transaction, err := runPAMAuthenticate("alice", "initial-response", "tty2", func(respond func(pamConvStyle, string) (string, error)) (pamHandle, error) {
		handle.conv = respond
		return handle, nil
	})
	if err == nil || transaction != nil || strings.Contains(err.Error(), "initial-response") || !strings.Contains(err.Error(), "additional hidden PAM prompts") {
		t.Fatalf("legacy adapter did not fail closed: %v", err)
	}
	if strings.Count(strings.Join(handle.events, "|"), "end") != 1 {
		t.Fatalf("legacy transaction leaked: %v", handle.events)
	}
}
