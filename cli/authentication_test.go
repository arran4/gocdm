package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/config"
)

type authenticationFunction func(string, string) (auth.LoginSession, error)

func (f authenticationFunction) Authenticate(user, password string) (auth.LoginSession, error) {
	return f(user, password)
}

func TestAuthenticationTransfersOrClosesItsTransaction(t *testing.T) {
	for _, scenario := range []string{"success", "account-failure", "cancel-after-authentication", "cleanup-failure"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			var events []string
			transaction := &ownedTransaction{events: &events}
			failure := errors.New("account or prompt failed")
			cleanupFailure := errors.New("close failed")
			if scenario == "cleanup-failure" {
				transaction.closeErr = cleanupFailure
			}
			service := newAuthenticationServices()
			service.newAuthenticator = func(name string) auth.Authenticator {
				if name != "test-service" {
					t.Fatalf("PAM service=%q", name)
				}
				return authenticationFunction(func(user, password string) (auth.LoginSession, error) {
					if user != "entered-user" || password != "private-response" {
						t.Fatal("prompt inputs not forwarded to authenticator")
					}
					return transaction, nil
				})
			}
			service.tui = func(_, _, _ string, authenticate func(string, string) error) (string, string, error) {
				if err := authenticate("entered-user", "private-response"); err != nil {
					return "", "", err
				}
				if scenario == "cancel-after-authentication" {
					return "", "", failure
				}
				return "entered-user", "private-response", nil
			}
			service.lookup = func(name, path string) (*config.AccountInfo, error) {
				if name != "canonical-user" {
					t.Fatalf("lookup used entered name %q", name)
				}
				if scenario == "account-failure" || scenario == "cleanup-failure" {
					return nil, failure
				}
				return &config.AccountInfo{Username: name, UID: 1001, GID: 1002}, nil
			}
			var output bytes.Buffer
			account, owned, err := service.run(Selection{PAMService: "test-service"}, config.DefaultConfig(), Streams{Out: &output, Err: &output})
			if scenario == "success" {
				if err != nil || owned != transaction || transaction.closes != 0 || account.Username != "canonical-user" {
					t.Fatalf("account=%v owned=%v closes=%d error=%v", account, owned, transaction.closes, err)
				}
			} else if !errors.Is(err, failure) || owned != nil || transaction.closes != 1 {
				t.Fatalf("failed authentication leaked or duplicated ownership: owned=%v closes=%d error=%v", owned, transaction.closes, err)
			}
			if scenario == "cleanup-failure" && !errors.Is(err, cleanupFailure) {
				t.Fatalf("lost cleanup error: %v", err)
			}
			if output.Len() != 0 || (err != nil && strings.Contains(err.Error(), "private-response")) {
				t.Fatalf("authentication rendered responses: output=%q error=%v", output.String(), err)
			}
		})
	}
}
