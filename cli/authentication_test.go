package cli

import (
	"bytes"
	"context"
	"errors"
	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/config"
	"io"
	"strings"
	"testing"
)

type authenticationFunction func(auth.Conversation, string) (auth.LoginSession, error)

func (function authenticationFunction) AuthenticateConversation(conversation auth.Conversation, tty string) (auth.LoginSession, error) {
	return function(conversation, tty)
}

func TestAuthenticationTransfersOrClosesItsTransaction(t *testing.T) {
	for _, scenario := range []string{"success", "account-failure", "cancel-after-authentication", "cancel-after-lookup", "cleanup-failure"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var events []string
			transaction := &ownedTransaction{events: &events}
			failure := errors.New("account failed")
			cleanup := errors.New("close failed")
			if scenario == "cleanup-failure" {
				transaction.closeErr = cleanup
			}
			service := newAuthenticationServices()
			service.tty = func(io.Reader) (string, error) { return "tty9", nil }
			service.conversation = func(context.Context, Selection, *config.Config, Streams) (auth.Conversation, error) {
				return &testConversation{responses: []string{"entered-user", "private-response"}}, nil
			}
			service.newAuthenticator = func(name string) auth.ConversationAuthenticator {
				if name != "test-service" {
					t.Fatalf("service=%q", name)
				}
				return authenticationFunction(func(conversation auth.Conversation, tty string) (auth.LoginSession, error) {
					user, response, err := testConversationCredentials(conversation)
					if err != nil || tty != "tty9" || user != "entered-user" || response != "private-response" {
						t.Fatal("conversation or terminal input was lost")
					}
					if scenario == "cancel-after-authentication" {
						cancel()
					}
					return transaction, nil
				})
			}
			service.lookup = func(name, _ string) (*config.AccountInfo, error) {
				if name != "canonical-user" {
					t.Fatalf("lookup used noncanonical account %q", name)
				}
				if scenario == "account-failure" || scenario == "cleanup-failure" {
					return nil, failure
				}
				if scenario == "cancel-after-lookup" {
					cancel()
				}
				return &config.AccountInfo{Username: name, UID: 1001, GID: 1002}, nil
			}
			var output bytes.Buffer
			account, owned, err := service.run(ctx, Selection{PAMService: "test-service"}, config.DefaultConfig(), Streams{In: bytes.NewReader(nil), Out: &output, Err: &output})
			if scenario == "success" {
				if err != nil || owned != transaction || transaction.closes != 0 || account.Username != "canonical-user" {
					t.Fatalf("ownership err=%v closes=%d", err, transaction.closes)
				}
			} else {
				want := failure
				if strings.HasPrefix(scenario, "cancel-") {
					want = auth.ErrConversationCancelled
				}
				if !errors.Is(err, want) || owned != nil || transaction.closes != 1 {
					t.Fatalf("failed ownership err=%v closes=%d", err, transaction.closes)
				}
			}
			if scenario == "cleanup-failure" && !errors.Is(err, cleanup) {
				t.Fatalf("cleanup cause lost: %v", err)
			}
			if output.Len() != 0 || (err != nil && strings.Contains(err.Error(), "private-response")) {
				t.Fatal("authentication rendered a response")
			}
		})
	}
}
