package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/cmd"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
)

var Version = "dev"

func saveInternalState(home, sessionName, sessionID, uidText string) error {
	if os.Geteuid() == 0 {
		return fmt.Errorf("refusing internal state write as root")
	}
	uid, err := strconv.Atoi(uidText)
	if err != nil || uid <= 0 {
		return fmt.Errorf("invalid internal state uid %q", uidText)
	}
	if err := config.SafeSaveSelectionAt(home, config.State{LastSession: sessionName, LastSessionID: session.ID(sessionID)}, uid); err != nil {
		return fmt.Errorf("failed to save state: %w", err)
	}
	return nil
}

// Selection contains the application inputs after command parsing.
// ConsoleLogin selects the line-oriented adapter; the default uses the TUI.
type Selection struct {
	ConfigPath        string
	Mode              ModeSelection
	DryRun            bool
	ForceMenu         bool
	ConsoleLogin      bool
	PAMService        string
	DebugEnv          bool
	health            *healthReport
	briefingStateHome *string
}

// RunSession selects and launches a session. Parsing and process exit belong to
// the generated executable. The authenticated transaction outlives all child work.
// Options are Streams, ProcessContext and the named operation types in operations.go.
// Later options of the same type win. Operations acquire their own narrow resources.
func RunSession(request Selection, opts ...any) (result error) {
	if os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() {
		return fmt.Errorf("GoCDM does not support installation with setuid or setgid")
	}
	streams := (Streams{}).defaults()
	ctx := context.Background()
	hostContext := false
	process := defaultProcessContext()
	configure := ConfigurationOperation(loadInvocationConfig)
	authenticate := AuthenticationOperation(authenticateAccount)
	systemPAM := true
	selectSession := SelectionOperation(chooseSession)
	planSession := PlanningOperation(planSessionLaunch)
	execute := ExecutionOperation(launchSelectedSession)
	for _, raw := range opts {
		switch option := raw.(type) {
		case SessionContext:
			if option.Context == nil {
				return fmt.Errorf("nil SessionContext option")
			}
			ctx = option.Context
			hostContext = true
		case Streams:
			streams = option.defaults()
		case ProcessContext:
			process = option
		case ConfigurationOperation:
			if option == nil {
				return fmt.Errorf("nil ConfigurationOperation option")
			}
			configure = option
		case AuthenticationOperation:
			if option == nil {
				return fmt.Errorf("nil AuthenticationOperation option")
			}
			authenticate = option
			systemPAM = false
		case SelectionOperation:
			if option == nil {
				return fmt.Errorf("nil SelectionOperation option")
			}
			selectSession = option
		case PlanningOperation:
			if option == nil {
				return fmt.Errorf("nil PlanningOperation option")
			}
			planSession = option
		case ExecutionOperation:
			if option == nil {
				return fmt.Errorf("nil ExecutionOperation option")
			}
			execute = option
		default:
			return fmt.Errorf("unsupported session option %T", raw)
		}
	}

	if request.Mode == "" {
		request.Mode = ModeAuto
	}
	if request.PAMService == "" {
		request.PAMService = "login"
	}
	mode, _, err := ResolveOperatingMode(request.Mode, process, request.DryRun)
	if err != nil {
		return err
	}
	cfg, err := configure(request, mode)
	if mode == ModeGettyLogin && systemPAM && !request.DryRun {
		request.health = systemHealth().startup(ctx, request, mode, nil, cfg, err, streams)
		if request.ConsoleLogin || err != nil {
			if outputErr := request.health.writeStage(streams.Err, diagStartup); outputErr != nil {
				return outputErr
			}
		}
	}
	if err != nil {
		return fmt.Errorf("Error loading config: %w", err)
	}
	if err := validateTTYStreams(request.DryRun, streams, process.IsTerminal); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if mode == ModeGettyLogin && !hostContext {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	var account *config.AccountInfo
	var transaction auth.LoginSession
	if mode == ModeGettyLogin {
		if systemPAM {
			unlock, err := lockPAMThread()
			if err != nil {
				return err
			}
			defer unlock()
		}
		account, transaction, err = authenticate(ctx, request, cfg, streams)
		if err != nil {
			return err
		}
		defer func() {
			if transaction != nil {
				result = joinSessionCleanup(result, "close PAM transaction", transaction.CloseSession())
			}
		}()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// PAM may change its environment when the selected session opens. This
	// snapshot is provisional; the launch helper verifies the final state.
	if mode == ModeGettyLogin && systemPAM && !request.DryRun && transaction != nil && account != nil && account.UID > 0 {
		if environment, envErr := transaction.Env(); envErr == nil {
			stateHome := config.EnvSliceToMap(environment)["XDG_STATE_HOME"]
			request.briefingStateHome = &stateHome
		}
	}
	chosen, err := selectSession(ctx, request, mode, cfg, account, streams)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	plan, err := planSession(request, mode, chosen, streams)
	if err != nil {
		request.health.record(diagSelection, "selected-session", diagError, "The selected command or terminal could not be planned. See the login error for details.")
		return errors.Join(err, request.health.showStage(ctx, request, streams.Err, diagSelection))
	}
	request.health.record(diagSelection, "selected-session", diagOK, "The session command and terminal policy were planned in the authenticated context. Executable resolution happens under the account's credentials.")
	if request.DryRun {
		return describeSessionLaunch(streams.Out, plan)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return execute(ctx, request, mode, chosen, plan, account, transaction, streams)
}

// joinSessionCleanup keeps a child exit status while making cleanup failures
// visible to the generated renderer, including after a successful child exit.
func joinSessionCleanup(result error, operation string, cleanup error) error {
	if cleanup == nil {
		return result
	}
	cleanup = fmt.Errorf("%s: %w", operation, cleanup)
	var exit *cmd.ErrExitCode
	if errors.As(result, &exit) {
		code := exit.Code
		if code == 0 {
			code = 1
		}
		return &cmd.ErrExitCode{Code: code, Err: errors.Join(exit.Err, cleanup)}
	}
	return errors.Join(result, cleanup)
}

func setPAMSessionMetadata(loginSession auth.LoginSession, stype session.Kind, desktopSession, currentDesktop, vt string) error {
	if loginSession == nil {
		return nil
	}
	sessionType, err := stype.XDGType()
	if err != nil {
		return err
	}
	values := [][2]string{{"XDG_SESSION_TYPE", sessionType}, {"XDG_SESSION_CLASS", "user"}}
	if stype == session.Wayland || stype == session.X11 {
		values = append(values, [2]string{"XDG_SESSION_DESKTOP", desktopSession}, [2]string{"XDG_CURRENT_DESKTOP", currentDesktop})
	}
	if vt != "" {
		values = append(values, [2]string{"XDG_VTNR", vt}, [2]string{"XDG_SEAT", "seat0"})
	}
	for _, value := range values {
		if value[1] == "" {
			continue
		}
		if err := loginSession.SetEnv(value[0], value[1]); err != nil {
			return fmt.Errorf("set PAM variable %s: %w", value[0], err)
		}
	}
	return nil
}

func resolveSessionCwd(homeDir string, notices io.Writer) (string, error) {
	return resolveSessionCwdWithStat(homeDir, os.Stat, notices)
}

func resolveSessionCwdWithStat(homeDir string, stat func(string) (os.FileInfo, error), notices io.Writer) (string, error) {
	return resolveSessionDirectory(homeDir, func(dir string) error {
		if dir == "/" {
			return nil
		}
		info, err := stat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%q is not a directory", dir)
		}
		return nil
	}, notices)
}

func resolveSessions(cfg *config.Config, homeDir string, discover func(string) ([]session.Session, error)) ([]session.Session, error) {
	if len(cfg.BinList) == 0 {
		sessions, err := discover(homeDir)
		if err != nil {
			return nil, fmt.Errorf("Error discovering sessions: %w", err)
		}
		if len(sessions) == 0 {
			return nil, fmt.Errorf("No sessions found.")
		}
		return sessions, nil
	}

	sessions := make([]session.Session, 0, len(cfg.BinList))
	seen := make(map[session.ID]bool)
	for i := 0; i < len(cfg.BinList); i++ {
		name := cfg.BinList[i]
		if i < len(cfg.NameList) {
			name = cfg.NameList[i]
		}
		sType := "X"
		if i < len(cfg.FlagList) {
			sType = cfg.FlagList[i]
		}
		kind, err := session.ParseKind(sType)
		if err != nil {
			return nil, fmt.Errorf("configured session %d: %w", i+1, err)
		}
		key, err := session.ConfiguredID(kind, cfg.BinList[i])
		if err != nil {
			return nil, fmt.Errorf("configured session %d: %w", i+1, err)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		sessions = append(sessions, session.Session{
			ID:   key,
			Name: name,
			Exec: cfg.BinList[i],
			Type: kind,
		})
	}
	return sessions, nil
}

func resolveSessionDirectory(homeDir string, chdir func(string) error, notices io.Writer) (string, error) {
	if err := config.ValidateHomeDir(homeDir); err != nil {
		if _, warnErr := fmt.Fprintf(notices, "Warning: invalid home directory %q (%v); falling back to /\n", homeDir, err); warnErr != nil {
			return "", warnErr
		}
		if rootErr := chdir("/"); rootErr != nil {
			return "", fmt.Errorf("fallback working directory /: %w", rootErr)
		}
		return "/", nil
	}
	if err := chdir(homeDir); err != nil {
		if _, warnErr := fmt.Fprintf(notices, "Warning: cannot change directory to %q (%v); falling back to /\n", homeDir, err); warnErr != nil {
			return "", warnErr
		}
		if rootErr := chdir("/"); rootErr != nil {
			return "", fmt.Errorf("fallback working directory /: %w", rootErr)
		}
		return "/", nil
	}
	return homeDir, nil
}

// isSecureTTYPath validates that the provided string is a valid virtual terminal path.
// It must reside securely in /dev/ (no subdirectories), start with "/dev/tty",
// be followed by a valid number, and actually be a character device on the filesystem.
func isSecureTTYPath(path string) bool {
	return isSecureTTYPathWithStat(path, os.Stat)
}

func validateTTYStreams(dryRun bool, streams Streams, isTerminal func(int) bool) error {
	if dryRun {
		return nil
	}
	fd := func(stream any) int {
		if file, ok := stream.(interface{ Fd() uintptr }); ok {
			return int(file.Fd())
		}
		return -1
	}
	if isTerminal == nil || !isTerminal(fd(streams.In)) || !isTerminal(fd(streams.Out)) {
		return fmt.Errorf("gocdm must be launched from an interactive TTY")
	}
	return nil
}
