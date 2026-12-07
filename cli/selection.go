package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/arran4/gocdm/cmd"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
	"github.com/arran4/gocdm/session"
)

type selectionFiles struct {
	home      func() (string, error)
	loadUser  func(string, *config.AccountInfo) (*config.Config, error)
	loadState func(string, int) (*config.State, error)
}

type presentSessionMenu func(context.Context, string, []string, []string, int, int, string, string) (int, error)

type sessionSelector struct {
	files    selectionFiles
	discover func(string) ([]session.Session, error)
	menu     presentSessionMenu
}

func newSessionSelector() sessionSelector {
	return sessionSelector{
		files: selectionFiles{home: os.UserHomeDir, loadUser: func(path string, account *config.AccountInfo) (*config.Config, error) {
			return config.LoadConfigForUser(path, account.HomeDir, account.UID, os.Geteuid() == 0 && account.UID != 0)
		}, loadState: config.LoadStateForUser},
		menu: func(ctx context.Context, title string, names, details []string, start, index int, theme, version string) (int, error) {
			return dialog.ShowMenu(title, names, details, start, index, theme, version, dialog.ContextOption{Context: ctx})

		},
	}
}

func chooseSession(ctx context.Context, request Selection, mode OperatingMode, cfg *config.Config, account *config.AccountInfo, streams Streams) (SessionChoice, error) {
	if mode == ModeGettyLogin {
		return chooseAuthenticatedSession(ctx, request, cfg, account, streams)
	}
	return newSessionSelector().choose(ctx, request, mode, cfg, account, streams)
}

func (selector sessionSelector) choose(ctx context.Context, request Selection, mode OperatingMode, cfg *config.Config, account *config.AccountInfo, streams Streams) (SessionChoice, error) {
	if err := ctx.Err(); err != nil {
		return SessionChoice{}, err
	}
	var home string
	state := &config.State{}
	if mode == ModeGettyLogin {
		home = account.HomeDir
		var err error
		cfg, err = selector.files.loadUser(request.ConfigPath, account)
		if err != nil {
			return SessionChoice{}, fmt.Errorf("Error loading config: %w", err)
		}
		if config.ValidateHomeDir(home) == nil {
			loaded, err := selector.files.loadState(home, account.UID)
			if err != nil {
				if _, outputErr := fmt.Fprintf(streams.Err, "Warning: failed to load saved session state: %v\n", err); outputErr != nil {
					return SessionChoice{}, fmt.Errorf("write selection warning: %w", outputErr)
				}
			} else {
				state = loaded
			}
		}
	} else {
		var err error
		home, err = selector.files.home()
		if err != nil {
			if _, outputErr := fmt.Fprintf(streams.Err, "Warning: cannot determine user home: %v\n", err); outputErr != nil {
				return SessionChoice{}, fmt.Errorf("write selection warning: %w", outputErr)
			}
		}
		if home != "" {
			loaded, err := selector.files.loadState(home, -1)
			if err != nil {
				if _, outputErr := fmt.Fprintf(streams.Err, "Warning: failed to load saved session state: %v\n", err); outputErr != nil {
					return SessionChoice{}, fmt.Errorf("write selection warning: %w", outputErr)
				}
			} else {
				state = loaded
			}
		}
	}
	discoveryHome := home
	if mode == ModeGettyLogin && config.ValidateHomeDir(home) != nil {
		discoveryHome = ""
	}
	discover := selector.discover
	if discover == nil {
		source := session.NewDiscoverer()
		source.Notices = streams.Err
		discover = source.Discover
	}
	sessions, err := resolveSessions(cfg, discoveryHome, discover)
	if err != nil {
		return SessionChoice{}, err
	}
	return presentSession(ctx, request, cfg, state, sessions, home, selector.menu)
}

func presentSession(ctx context.Context, request Selection, cfg *config.Config, state *config.State, sessions []session.Session, home string, menu presentSessionMenu) (SessionChoice, error) {
	if len(sessions) == 0 {
		return SessionChoice{}, fmt.Errorf("no sessions are available")
	}
	var err error
	index := session.PreferredIndex(sessions, state.LastSessionID, state.LastSession)
	if len(sessions) != 1 || request.ForceMenu {
		names, details := make([]string, len(sessions)), make([]string, len(sessions))
		labelCount := make(map[string]int)
		for _, candidate := range sessions {
			labelCount[safeMenuText(candidate.Name)]++
		}
		for i, candidate := range sessions {
			label := safeMenuText(candidate.Name)
			names[i] = label
			if labelCount[label] > 1 {
				if kind, err := candidate.Type.XDGType(); err == nil {
					names[i] = fmt.Sprintf("%s (%s)", label, kind)
				}
			}
			details[i] = fmt.Sprintf("Name: %s\nExec: %s\nType: %s\nPath: %s", label, safeMenuText(candidate.Exec), candidate.Type, safeMenuText(candidate.Path))
		}
		index, err = menu(ctx, "Console Display Manager", names, details, cfg.CountFrom, index, cfg.DialogRC, Version)
		if err != nil {
			return SessionChoice{}, &cmd.ErrExitCode{Code: 2, Err: fmt.Errorf("Selection cancelled or error: %w", err)}
		}
	}
	if index < 0 || index >= len(sessions) {
		return SessionChoice{}, fmt.Errorf("Invalid selection index: %d", index)
	}
	return SessionChoice{Config: cfg, Session: sessions[index], Home: home}, nil
}
