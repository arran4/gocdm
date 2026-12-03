package cli

import (
	"fmt"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
	"io"
)

// authenticationServices owns only the capabilities needed by one login attempt.
// Its defaults are constructed locally, without process-wide test hooks.
type authenticationServices struct {
	newAuthenticator func(string) auth.Authenticator
	prompt           func(io.Reader, io.Writer) (string, string, error)
	tui              func(string, string, string, func(string, string) error) (string, string, error)
	lookup           func(string, string) (*config.AccountInfo, error)
	passwdFile       string
}

func newAuthenticationServices() authenticationServices {
	return authenticationServices{
		newAuthenticator: func(service string) auth.Authenticator { return auth.NewPAMAuthenticator(service) },
		prompt:           auth.PromptCredentials,
		tui: func(title, theme, version string, authenticate func(string, string) error) (string, string, error) {
			return dialog.ShowLogin(title, theme, version, authenticate)
		},
		lookup:     config.LookupAccount,
		passwdFile: "/etc/passwd",
	}
}

func authenticateAccount(request Selection, cfg *config.Config, streams Streams) (*config.AccountInfo, auth.LoginSession, error) {
	return newAuthenticationServices().run(request, cfg, streams)
}

// authenticateAccount transfers transaction ownership only after account lookup.
// All failures before that transfer close the transaction here.
func (service authenticationServices) run(request Selection, cfg *config.Config, streams Streams) (account *config.AccountInfo, transaction auth.LoginSession, result error) {
	defer func() {
		if result != nil && transaction != nil {
			result = joinSessionCleanup(result, "close failed authentication", transaction.CloseSession())
			transaction = nil
		}
	}()
	authenticator := service.newAuthenticator(request.PAMService)
	authenticate := func(username, password string) error {
		var err error
		transaction, err = authenticator.Authenticate(username, password)
		return err
	}
	var username string
	if !request.ConsoleLogin {
		var err error
		username, _, err = service.tui("Console Display Manager - Login", cfg.DialogRC, Version, authenticate)
		if err != nil {
			return nil, transaction, fmt.Errorf("Authentication prompt failed or cancelled: %w", err)
		}
	} else {
		for {
			prompted, password, err := service.prompt(streams.In, streams.Out)
			if err != nil {
				return nil, transaction, fmt.Errorf("Authentication prompt failed: %w", err)
			}
			username = prompted
			err = authenticate(username, password)
			password = ""
			if err == nil {
				break
			}
			if _, err := fmt.Fprintf(streams.Err, "Authentication failed: %v\n", err); err != nil {
				return nil, transaction, err
			}
		}
	}
	if transaction != nil && transaction.Username() != "" {
		username = transaction.Username()
	}
	account, err := service.lookup(username, service.passwdFile)
	if err != nil {
		return nil, transaction, fmt.Errorf("Failed to resolve authenticated account %q: %w", username, err)
	}
	return account, transaction, nil
}
