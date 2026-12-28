package cli

import (
	"context"
	"io"
	"os"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/internal/dashboard"
	"github.com/arran4/gocdm/session"
)

// Streams belongs to one invocation. Nil fields use the real process streams;
// production therefore keeps the original terminal descriptors.
type Streams struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

func (s Streams) defaults() Streams {
	if s.In == nil {
		s.In = os.Stdin
	}
	if s.Out == nil {
		s.Out = os.Stdout
	}
	if s.Err == nil {
		s.Err = os.Stderr
	}
	return s
}

// AuthenticationOperation transfers an authenticated transaction to the caller
// on success. On failure it must close any transaction it acquired.
type AuthenticationOperation func(context.Context, Selection, *config.Config, Streams) (*config.AccountInfo, auth.LoginSession, error)
type ConfigurationOperation func(Selection, OperatingMode) (*config.Config, error)
type SelectionOperation func(context.Context, Selection, OperatingMode, *config.Config, *config.AccountInfo, Streams) (SessionChoice, error)
type PlanningOperation func(Selection, OperatingMode, SessionChoice, Streams) (LaunchPlan, error)
type ExecutionOperation func(context.Context, Selection, OperatingMode, SessionChoice, LaunchPlan, *config.AccountInfo, auth.LoginSession, Streams) error

// SessionContext supplies a host-managed lifetime. When omitted, direct getty
// mode owns SIGINT/SIGTERM cancellation from authentication through logout.
// A supplied context leaves signal policy with the embedding host.
type SessionContext struct{ Context context.Context }

// SessionChoice is the selected session and the configuration used to select it.
type SessionChoice struct {
	Config            *config.Config
	Session           session.Session
	Home              string
	Briefing          briefingReceipt
	DashboardOverflow []dashboard.Panel
}

func loadInvocationConfig(request Selection, mode OperatingMode) (*config.Config, error) {
	if mode == ModeGettyLogin {
		if os.Geteuid() == 0 {
			return config.NewLoader(config.ConfigPaths{System: config.SystemConfigPath, LegacySystem: config.LegacySystemConfigPath}, trustedConfigFiles{}).LoadSystem(request.ConfigPath)
		}
		return config.LoadSystemConfig(request.ConfigPath)
	}
	return config.LoadConfig(request.ConfigPath)
}
