package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/arran4/gocdm/auth"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	conversation, err := auth.NewConsoleConversation(os.Stdin, os.Stdout, os.Stderr, auth.ConversationContext{Context: ctx})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	answer, err := conversation.Prompt(auth.Prompt{Style: auth.PromptVisible, Text: "Account: "})
	if err != nil || answer != "fixture-user" {
		fmt.Fprintln(os.Stderr, "visible response failed", err)
		os.Exit(1)
	}
	answer, err = conversation.Prompt(auth.Prompt{Style: auth.PromptHidden, Text: "Challenge: "})
	if errors.Is(err, auth.ErrConversationCancelled) && answer == "" {
		fmt.Println("CANCELLED")
		return
	}
	if err != nil || answer != "fixture-secret" {
		fmt.Fprintln(os.Stderr, "hidden response failed", err)
		os.Exit(1)
	}
	fmt.Println("ACCEPTED")
}
