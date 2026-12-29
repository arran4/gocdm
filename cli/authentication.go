package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
	"github.com/arran4/gocdm/internal/dashboard"
	"github.com/arran4/gocdm/internal/dashboard/builtins"
)

type authenticationServices struct {
	newAuthenticator func(string) auth.ConversationAuthenticator
	conversation     func(context.Context, Selection, *config.Config, Streams) (auth.Conversation, error)
	tty              func(io.Reader) (string, error)
	lookup           func(string, string) (*config.AccountInfo, error)
	passwdFile       string
}

func newAuthenticationServices() authenticationServices {
	return authenticationServices{
		newAuthenticator: auth.NewPAMConversationAuthenticator,
		conversation: func(ctx context.Context, request Selection, cfg *config.Config, streams Streams) (auth.Conversation, error) {
			if request.ConsoleLogin {
				return auth.NewConsoleConversation(streams.In, streams.Out, streams.Err, auth.ConversationContext{Context: ctx})
			}
			options := []any{dialog.ContextOption{Context: ctx}, request.health.dialogOption(), dialog.LoginStatusOption{Fields: cfg.LoginStatus}}
			if stage := cfg.Dashboard.Stage(dashboard.Login); stage.Configured {
				modules, err := cfg.Dashboard.Resolve(dashboard.Login, builtins.Registry())
				if err != nil {
					return nil, err
				}
				options = append(options, dialog.DashboardOption{Enabled: true, Mode: stage.Mode, Collect: func(ctx context.Context) []dashboard.Panel {
					return dashboard.Collect(ctx, modules, dialog.HostDashboardSource())
				}})
			}
			if os.Geteuid() == 0 && cfg.DialogRC != "" {
				theme, err := readTheme(cfg.DialogRC, trustedConfigFiles{})
				if err != nil {
					return nil, err
				}
				options = append(options, dialog.ThemeOption{Theme: theme})
			}
			return dialog.NewConversation("Console Display Manager - Login", cfg.DialogRC, Version, options...), nil
		},
		tty: authenticationTTY, lookup: config.LookupAccount, passwdFile: "/etc/passwd",
	}
}

func authenticationTTY(input io.Reader) (string, error) {
	file, ok := input.(interface{ Fd() uintptr })
	if !ok {
		return "", fmt.Errorf("PAM authentication requires a terminal input descriptor")
	}
	path, err := os.Readlink("/proc/self/fd/" + strconv.FormatUint(uint64(file.Fd()), 10))
	if err != nil {
		return "", fmt.Errorf("resolve PAM terminal: %w", err)
	}
	if !strings.HasPrefix(path, "/dev/") {
		return "", fmt.Errorf("PAM input descriptor is not a terminal device")
	}
	return strings.TrimPrefix(path, "/dev/"), nil
}

func authenticateAccount(ctx context.Context, request Selection, cfg *config.Config, streams Streams) (*config.AccountInfo, auth.LoginSession, error) {
	return newAuthenticationServices().run(ctx, request, cfg, streams)
}

// Ownership transfers only after canonical lookup and cancellation checks.
// A failed attempt closes any acquired transaction before retry or return.
func (service authenticationServices) run(ctx context.Context, request Selection, cfg *config.Config, streams Streams) (account *config.AccountInfo, transaction auth.LoginSession, result error) {
	defer func() {
		if result != nil && transaction != nil {
			result = joinSessionCleanup(result, "close failed authentication", transaction.CloseSession())
			transaction = nil
		}
	}()
	tty, err := service.tty(streams.In)
	if err != nil {
		return nil, nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, errors.Join(auth.ErrConversationCancelled, err)
		}
		conversation, err := service.conversation(ctx, request, cfg, streams)
		if err != nil {
			return nil, nil, fmt.Errorf("create authentication conversation: %w", err)
		}
		if conversation == nil {
			return nil, nil, fmt.Errorf("authentication conversation is missing")
		}
		transaction, err = service.newAuthenticator(request.PAMService).AuthenticateConversation(conversation, tty)
		if err == nil {
			break
		}
		if transaction != nil {
			err = joinSessionCleanup(err, "close failed authentication", transaction.CloseSession())
			transaction = nil
			return nil, nil, err
		}
		if !auth.RetryableAuthentication(err) || ctx.Err() != nil {
			return nil, nil, err
		}
		if err := conversation.Messages([]auth.Notice{{Style: auth.NoticeError, Text: fmt.Sprintf("Authentication failed: %v", err)}}); err != nil {
			return nil, nil, err
		}
	}
	if transaction == nil {
		return nil, nil, fmt.Errorf("authentication returned no transaction")
	}
	if err := ctx.Err(); err != nil {
		return nil, transaction, errors.Join(auth.ErrConversationCancelled, err)
	}
	username := transaction.Username()
	if username == "" {
		return nil, transaction, fmt.Errorf("authenticated transaction returned no canonical account")
	}
	account, err = service.lookup(username, service.passwdFile)
	if err != nil {
		return nil, transaction, fmt.Errorf("resolve authenticated account: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, transaction, errors.Join(auth.ErrConversationCancelled, err)
	}
	return account, transaction, nil
}
