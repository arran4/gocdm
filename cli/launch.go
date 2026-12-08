package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/cmd"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
	"github.com/arran4/gocdm/x11"
)

type LaunchPlan struct {
	Kind       session.Kind
	Binary     string
	Args       []string
	ShellEnv   string
	LoginArg0  string
	Display    int
	VT         string
	ExistingX  bool
	ServerArgs []string
}

type xDisplayPlanner interface {
	IsDisplayActive(int) bool
	FindFreeDisplay() (int, error)
	GetVT(string, int) (string, error)
}

type systemXDisplays struct{}

func (systemXDisplays) IsDisplayActive(display int) bool              { return x11.IsDisplayActive(display) }
func (systemXDisplays) FindFreeDisplay() (int, error)                 { return x11.FindFreeDisplay() }
func (systemXDisplays) GetVT(tty string, display int) (string, error) { return x11.GetVT(tty, display) }

type launchPlanner struct {
	lookPath            func(string) (string, error)
	shellsFile          string
	displays            xDisplayPlanner
	loginVT             func(Streams) (loginVT, error)
	supportsX           bool
	deferUserResolution bool
	goos, supportTier   string
}

func newLaunchPlanner() launchPlanner {
	return launchPlanner{lookPath: exec.LookPath, shellsFile: session.ShellsFile, displays: systemXDisplays{}, loginVT: readLoginVT, supportsX: supportsXSessions(), goos: runtime.GOOS, supportTier: platformSupportTier()}
}

func planSessionLaunch(request Selection, mode OperatingMode, chosen SessionChoice, streams Streams) (LaunchPlan, error) {
	planner := newLaunchPlanner()
	planner.deferUserResolution = mode == ModeGettyLogin
	return planner.plan(request, mode, chosen, streams)
}

func (planner launchPlanner) plan(request Selection, mode OperatingMode, chosen SessionChoice, streams Streams) (LaunchPlan, error) {
	selected, cfg := chosen.Session, chosen.Config
	plan := LaunchPlan{Kind: selected.Type}
	if _, err := plan.Kind.XDGType(); err != nil {
		return plan, err
	}
	switch plan.Kind {
	case session.Console:
		if mode == ModeGettyLogin && planner.loginVT != nil {
			login, err := planner.loginVT(streams)
			if err != nil && !request.DryRun {
				return plan, err
			}
			plan.VT = login.number
		}
		parts, err := config.SplitCommand(selected.Exec)
		if err != nil {
			return plan, fmt.Errorf("Invalid command: %w", err)
		}
		if len(parts) == 0 {
			return plan, fmt.Errorf("Empty command")
		}
		plan.Binary, plan.Args = parts[0], parts
		if request.DryRun || planner.deferUserResolution {
			if mode == ModeGettyLogin && len(parts) == 1 && (selected.IsShell || (!planner.deferUserResolution && session.IsRegisteredShell(parts[0], parts[0], planner.shellsFile))) {
				plan.LoginArg0 = "-" + filepath.Base(parts[0])
			}
			return plan, nil
		}
		console, err := BuildConsoleLaunchPlan(selected, mode, planner.lookPath, planner.shellsFile)
		if err != nil {
			return plan, err
		}
		plan.Binary, plan.Args, plan.ShellEnv = console.Binary, console.Args, console.ShellEnv
	case session.Wayland:
		if mode == ModeGettyLogin {
			login, err := planner.loginVT(streams)
			if err != nil {
				return plan, err
			}
			plan.VT = login.number
		}
		parts, err := ParseGraphicalExec(selected.Exec)
		if err != nil {
			return plan, fmt.Errorf("Invalid Wayland session command: %w", err)
		}
		plan.Binary, plan.Args = parts[0], parts
		if !request.DryRun && !planner.deferUserResolution {
			plan.Binary, err = planner.lookPath(parts[0])
			if err != nil {
				return plan, fmt.Errorf("Command not found: %s: %w", parts[0], err)
			}
		}
	case session.X11:
		plan.ServerArgs = cfg.ServerArgs
		if !planner.supportsX {
			return plan, fmt.Errorf("X session launch is not supported on %s (support tier: %s)", planner.goos, planner.supportTier)
		}
		plan.ExistingX = cfg.LockTTY && planner.displays.IsDisplayActive(cfg.Display)
		if planner.deferUserResolution && plan.ExistingX {
			return plan, fmt.Errorf("direct login cannot hand off to an existing X11 session without verified ownership")
		}
		plan.Display = cfg.Display
		var err error
		if !plan.ExistingX {
			plan.Display, err = planner.displays.FindFreeDisplay()
			if err != nil {
				if !request.DryRun {
					return plan, fmt.Errorf("Failed to find free display: %w", err)
				}
				if _, outputErr := fmt.Fprintf(streams.Err, "Dry run warning: Failed to find free display: %v. Assuming :0.\n", err); outputErr != nil {
					return plan, fmt.Errorf("write planning warning: %w", outputErr)
				}
				plan.Display = 0
			}
		}
		if mode == ModeGettyLogin {
			var login loginVT
			login, err = planner.loginVT(streams)
			if err == nil {
				plan.VT = login.number
				plan.ServerArgs, err = planX11LoginVT(cfg.XTTY, login, cfg.ServerArgs)
			}
			if err != nil {
				return plan, fmt.Errorf("plan direct X11 terminal: %w", err)
			}
		} else {
			plan.VT, err = planner.displays.GetVT(cfg.XTTY, plan.Display)
		}

		if err != nil {
			if !request.DryRun {
				return plan, fmt.Errorf("Failed to get VT: %w", err)
			}
			if _, outputErr := fmt.Fprintf(streams.Err, "Dry run warning: Failed to get VT: %v. Assuming VT7.\n", err); outputErr != nil {
				return plan, fmt.Errorf("write planning warning: %w", outputErr)
			}
			plan.VT = "7"
		}
		if planner.deferUserResolution && !validVT(plan.VT) {
			return plan, fmt.Errorf("invalid X11 virtual terminal %q", plan.VT)
		}
		if !plan.ExistingX {
			plan.Args, err = ParseGraphicalExec(selected.Exec)
			if err != nil {
				return plan, fmt.Errorf("Invalid X session command: %w", err)
			}
		}
	default:
		return plan, fmt.Errorf("Unknown session type: %s", selected.Type)
	}
	return plan, nil
}

func describeSessionLaunch(output io.Writer, plan LaunchPlan) error {
	var err error
	switch plan.Kind {
	case session.Console:
		_, err = fmt.Fprintf(output, "Dry run: would execute console program: %s %v\n", plan.Args[0], plan.Args[1:])
		if err == nil && plan.LoginArg0 != "" {
			_, err = fmt.Fprintf(output, "Dry run: login shell argv[0]=%s\n", plan.LoginArg0)
		}
	case session.Wayland:
		_, err = fmt.Fprintf(output, "Dry run: would execute Wayland program: %s %v\n", plan.Args[0], plan.Args[1:])
	case session.X11:
		if plan.ExistingX {
			_, err = fmt.Fprintf(output, "Dry run: would switch to existing X session on display :%d VT%s\n", plan.Display, plan.VT)
		} else {
			_, err = fmt.Fprintf(output, "Dry run: would launch X session: %v on display :%d VT%s\n", plan.Args, plan.Display, plan.VT)
			if err == nil {
				_, err = fmt.Fprintf(output, "X server args: %v\n", plan.ServerArgs)
			}
		}
	}
	return err
}

type sessionEnvironment struct {
	base       []string
	pid        int
	pamEnvFile string
	directory  func(string, io.Writer) (string, error)
	currentVT  func() string
	notices    Streams
}

type sessionPersistence struct {
	save              func(string, config.State, int) error
	saveAuthenticated func(*config.AccountInfo, config.State) error
	uid               int
}

type programLauncher struct {
	exec      func(string, []string, []string) error
	supervise func(SupervisedSessionSpec) (int, error)
	launchX   func(x11.LaunchOptions) error
	lookPath  func(string) (string, error)
	switchVT  func(string) error
}

// The executor owns child execution and the TTY lease. Environment and state
// capabilities are scoped to their separate operations, never global setters.
type sessionExecutor struct {
	environment sessionEnvironment
	state       sessionPersistence
	programs    programLauncher
	prepareTTY  func(*config.AccountInfo) (TTYCleanup, string, error)
}

func newSessionExecutor() sessionExecutor {
	return sessionExecutor{
		environment: sessionEnvironment{base: os.Environ(), pid: os.Getpid(), pamEnvFile: "/etc/security/pam_env.conf", directory: resolveSessionCwd, currentVT: detectCurrentVT},
		state:       sessionPersistence{save: config.SafeSaveSelectionAt, saveAuthenticated: saveStateAsUser, uid: os.Geteuid()},
		programs:    programLauncher{exec: ExecProgram, supervise: runSupervisedSession, launchX: x11.LaunchXSessionWithOptions, lookPath: exec.LookPath, switchVT: x11.SwitchVT},
		prepareTTY:  prepareTTYForAccount,
	}
}

func launchSelectedSession(ctx context.Context, request Selection, mode OperatingMode, chosen SessionChoice, plan LaunchPlan, account *config.AccountInfo, transaction auth.LoginSession, streams Streams) (result error) {
	executor := newSessionExecutor()
	if mode != ModeGettyLogin {
		if os.Geteuid() == 0 && plan.Kind != session.Console && !plan.ExistingX {
			return fmt.Errorf("graphical sessions require an unprivileged account")
		}
		return executor.run(ctx, request, mode, chosen, plan, account, transaction, streams)
	}
	if account == nil || transaction == nil || os.Geteuid() != 0 {
		return fmt.Errorf("direct login launch requires an authenticated privileged supervisor")
	}
	return (gettySessionExecution{
		environment: executor.environment, terminal: readLoginVT, verifyGraphical: verifyGraphicalLogin,
		lease: prepareTTYForInput, supervise: superviseAuthenticatedSession,
	}).run(ctx, request, chosen, plan, account, transaction, streams)
}

type graphicalSessionState struct {
	registered       bool
	runtimeDirectory bool
}

type gettySessionExecution struct {
	environment     sessionEnvironment
	terminal        func(Streams) (loginVT, error)
	verifyGraphical func(context.Context, LaunchPlan, int, []string) (graphicalSessionState, error)
	lease           func(*config.AccountInfo, io.Reader) (TTYCleanup, string, error)
	supervise       func(context.Context, Selection, SessionChoice, LaunchPlan, *config.AccountInfo, Streams, []string) error
}

func (execution gettySessionExecution) run(ctx context.Context, request Selection, chosen SessionChoice, plan LaunchPlan, account *config.AccountInfo, transaction auth.LoginSession, streams Streams) (result error) {
	if plan.ExistingX {
		return fmt.Errorf("direct login cannot hand off to an existing X11 session without verified ownership")
	}
	if plan.Kind != session.Console && account.UID == 0 {
		return fmt.Errorf("direct graphical sessions require an unprivileged authenticated account")
	}
	if plan.VT != "" {
		terminal, err := execution.terminal(streams)
		if err != nil {
			return err
		}
		if terminal.number != plan.VT {
			return fmt.Errorf("login terminal changed before establishing the PAM session")
		}
		sessionTTY, ok := transaction.(interface{ SetTTY(string) error })
		if !ok {
			return fmt.Errorf("PAM transaction cannot bind the planned terminal")
		}
		if err := sessionTTY.SetTTY(terminal.tty()); err != nil {
			return fmt.Errorf("bind PAM session to %s: %w", terminal.tty(), err)
		}
	}
	// PAM supplies its own policy environment. Cwd and session program
	// resolution are deferred until the child runs under account credentials.
	execution.environment.pamEnvFile = ""
	execution.environment.currentVT = func() string { return plan.VT }
	execution.environment.directory = func(string, io.Writer) (string, error) { return "/", nil }
	environment, _, err := execution.environment.getty(chosen, plan, account, transaction, streams)
	if err != nil {
		request.health.record(diagSession, "session-registration", diagError, "PAM session setup or its execution environment failed. Inspect the login service journal.")
		return errors.Join(err, request.health.showStage(ctx, request, streams.Err, diagSession))
	}
	request.health.checkSessionAudit(account.UID)
	if plan.Kind != session.Console {
		state, err := execution.verifyGraphical(ctx, plan, account.UID, environment)
		if err != nil {
			request.health.record(diagSession, "session-registration", diagError, "The graphical session could not verify its registered identity, terminal metadata or runtime directory. Inspect the login service journal.")
			return errors.Join(err, request.health.showStage(ctx, request, streams.Err, diagSession))
		}
		if state.registered {
			request.health.record(diagSession, "session-registration", diagOK, "The process belongs to a logind session matching the authenticated account, type, seat and VT.")
		} else {
			request.health.record(diagSession, "session-registration", diagUnavailable, "No logind registration was verified for this context. Other session managers may supply access.")
		}
		if state.runtimeDirectory {
			request.health.record(diagSession, "runtime-directory", diagOK, "The session runtime directory exists and has private permissions and the authenticated owner.")
		}
	}
	if err := request.health.showStage(ctx, request, streams.Err, diagSession); err != nil {
		return err
	}
	if plan.VT != "" {
		terminal, err := execution.terminal(streams)
		if err != nil {
			return err
		}
		if terminal.number != plan.VT {
			return fmt.Errorf("login terminal changed before launch")
		}
	}
	restore, leasedVT, err := execution.lease(account, streams.In)
	if err != nil {
		return err
	}
	if restore != nil {
		defer func() { result = joinSessionCleanup(result, "restore TTY ownership", restore()) }()
	}
	if plan.VT != "" {
		if leasedVT != plan.VT {
			return fmt.Errorf("could not lease the planned login terminal tty%s", plan.VT)
		}
		request.health.record(diagSession, "terminal-access", diagOK, "The validated terminal was leased to the authenticated account.")
	}
	return execution.supervise(ctx, request, chosen, plan, account, streams, environment)
}

func (source sessionEnvironment) getty(chosen SessionChoice, plan LaunchPlan, account *config.AccountInfo, transaction auth.LoginSession, streams Streams) ([]string, string, error) {
	desktop, currentDesktop := ResolveDesktopMetadata(chosen.Session)
	vt := plan.VT
	if vt == "" {
		vt = source.currentVT()
	}
	if transaction != nil {
		if err := setPAMSessionMetadata(transaction, plan.Kind, desktop, currentDesktop, vt); err != nil {
			return nil, "", err
		}
		if err := transaction.OpenSession(); err != nil {
			return nil, "", fmt.Errorf("PAM open session failed: %w", err)
		}
		noticeOut, noticeErr := streams.Out, streams.Err
		if source.notices.Out != nil {
			noticeOut = source.notices.Out
		}
		if source.notices.Err != nil {
			noticeErr = source.notices.Err
		}
		if err := auth.FlushNotices(transaction.DrainNotices(), noticeOut, noticeErr); err != nil {
			return nil, "", err
		}
	}
	directory, err := source.directory(account.HomeDir, streams.Err)
	if err != nil {
		return nil, "", fmt.Errorf("Failed to set working directory: %w", err)
	}
	var pamEnvironment []string
	if transaction != nil {
		pamEnvironment, err = transaction.Env()
		if err != nil {
			return nil, "", err
		}
	}
	environment, err := config.BuildGettySessionEnv(config.GettyEnvOptions{
		LauncherEnv: source.base, Account: account, PamEnvFile: source.pamEnvFile,
		PamSessionEnv: pamEnvironment, SessionType: plan.Kind, SessionName: chosen.Session.Name,
		DesktopSession: desktop, CurrentDesktop: currentDesktop, WorkingDir: directory, SpawnPID: source.pid,
	})
	if err != nil {
		return nil, "", fmt.Errorf("failed to build secure session environment: %w", err)
	}
	if plan.ShellEnv != "" {
		environment = config.SetEnvValue(environment, "SHELL", plan.ShellEnv)
	}
	return environment, directory, nil
}

func (executor sessionExecutor) run(ctx context.Context, request Selection, mode OperatingMode, chosen SessionChoice, plan LaunchPlan, account *config.AccountInfo, transaction auth.LoginSession, streams Streams) (result error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if plan.ExistingX {
		return executor.programs.switchVT(plan.VT)
	}
	var environment []string
	var directory string
	if mode == ModeGettyLogin {
		var err error
		environment, directory, err = executor.environment.getty(chosen, plan, account, transaction, streams)
		if err != nil {
			return err
		}
		restoreTTY, _, err := executor.prepareTTY(account)
		if err != nil {
			return fmt.Errorf("Failed to prepare TTY for user: %w", err)
		}
		if restoreTTY != nil {
			defer func() { result = joinSessionCleanup(result, "restore TTY ownership", restoreTTY()) }()
		}
		if err := executor.state.saveAuthenticated(account, config.State{LastSession: chosen.Session.Name, LastSessionID: chosen.Session.Key()}); err != nil {
			if _, outputErr := fmt.Fprintf(streams.Err, "Warning: Failed to save state: %v\n", err); outputErr != nil {
				return fmt.Errorf("write state warning: %w", outputErr)
			}
		}
	} else {
		desktop, currentDesktop := ResolveDesktopMetadata(chosen.Session)
		var err error
		environment, err = config.BuildUserSessionEnv(config.UserEnvOptions{
			BaseEnv: executor.environment.base, SessionType: plan.Kind, SessionName: chosen.Session.Name,
			DesktopSession: desktop, CurrentDesktop: currentDesktop, SpawnPID: executor.environment.pid,
		})
		if err != nil {
			return err
		}
		if chosen.Home != "" {
			if err := executor.state.save(chosen.Home, config.State{LastSession: chosen.Session.Name, LastSessionID: chosen.Session.Key()}, executor.state.uid); err != nil {
				if _, outputErr := fmt.Fprintf(streams.Err, "Warning: Failed to save state: %v\n", err); outputErr != nil {
					return fmt.Errorf("write state warning: %w", outputErr)
				}
			}
		}
	}
	if request.DebugEnv {
		if err := writeSessionDiagnostics(streams.Out, mode, plan.Kind, account, environment); err != nil {
			return err
		}
	}
	if plan.Kind == session.X11 {
		cfg := chosen.Config
		consoleKit := resolveUseConsoleKit(cfg, environment, executor.programs.lookPath)
		options := x11.LaunchOptions{Context: ctx,
			Bin: plan.Args, Display: plan.Display, VT: plan.VT, ConsoleKit: consoleKit, CKTimeout: cfg.CKTimeout,
			AltStartX: cfg.AltStartX, StartXLog: cfg.StartXLog, ServerArgs: plan.ServerArgs, Env: environment, Dir: directory,
		}
		if mode == ModeGettyLogin {
			uid, gid := account.UID, account.GID
			options.UID, options.GID, options.Groups = &uid, &gid, account.Groups
			options.CurrentVT = plan.VT
			options.KeepTTY = true
		}
		result = executor.programs.launchX(options)
		if result != nil {
			return fmt.Errorf("Failed to launch X session: %w", result)
		}
		if mode == ModeGettyLogin {
			return &cmd.ErrExitCode{Code: 0}
		}
		return nil
	}
	if mode == ModeGettyLogin {
		code, err := executor.programs.supervise(SupervisedSessionSpec{Context: ctx,
			Binary: plan.Binary, Args: plan.Args, Env: environment, Dir: directory, Account: account,
			Stdin: streams.In, Stdout: streams.Out, Stderr: streams.Err,
		})
		if err != nil {
			return fmt.Errorf("Failed to run session: %w", err)
		}
		return &cmd.ErrExitCode{Code: code}
	}
	if err := executor.programs.exec(plan.Binary, plan.Args, environment); err != nil {
		return fmt.Errorf("Failed to exec: %w", err)
	}
	return nil
}
