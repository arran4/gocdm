package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arran4/gocdm/cmd"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
	"github.com/arran4/gocdm/session"
	"github.com/arran4/gocdm/x11"
)

const internalUserOperation = "GOCDM_INTERNAL_USER_OPERATION"
const maxUserPayload = 4 << 20

type userSelectionRequest struct {
	Account           config.AccountInfo
	System            config.Config
	ExplicitConfig    bool
	BriefingStateHome *string
}

type userSelectionData struct {
	Config   config.Config
	Theme    *dialog.DialogRC
	State    config.State
	Sessions []session.Session
	MOTD     motdPreview
}

type userLaunchRequest struct {
	Account     config.AccountInfo
	Choice      SessionChoice
	Plan        LaunchPlan
	Environment []string
}

// InternalUserOperation serves private self-exec calls. The payload is data,
// never authority. The authenticated parent sets kernel credentials before exec;
// the child verifies them before it reads user paths or starts a session.
func InternalUserOperation() (int, bool) {
	operation := os.Getenv(internalUserOperation)
	if operation == "" {
		return 0, false
	}
	var err error
	switch operation {
	case "selection":
		var request userSelectionRequest
		if err = decodeUserPayload(os.Stdin, &request); err == nil {
			if err = verifyUserIdentity(request.Account); err == nil {
				var data userSelectionData
				data, err = collectUserSelection(request, os.Stderr)
				if err == nil {
					err = json.NewEncoder(os.Stdout).Encode(data)
				}
			}
		}
	case "launch":
		control := os.NewFile(3, "gocdm-request")
		if control == nil {
			err = errors.New("missing authenticated launch request descriptor")
			break
		}
		var request userLaunchRequest
		err = decodeUserPayload(control, &request)
		err = errors.Join(err, control.Close())
		if err == nil {
			err = verifyUserIdentity(request.Account)
		}
		if err == nil {
			err = launchAsCurrentUser(request)
		}
	default:
		err = errors.New("unknown internal user operation")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Session %s: %q\n", operation, err.Error())
		var child *exec.ExitError
		if errors.As(err, &child) && child.ExitCode() > 0 {
			return child.ExitCode(), true
		}
		return 1, true
	}
	return 0, true
}

func decodeUserPayload(input io.Reader, value any) error {
	data, err := io.ReadAll(io.LimitReader(input, maxUserPayload+1))
	if err != nil {
		return err
	}
	if len(data) > maxUserPayload {
		return errors.New("session data exceeds size limit")
	}
	return json.Unmarshal(data, value)
}

func verifyUserIdentity(account config.AccountInfo) error {
	if os.Getuid() != account.UID || os.Geteuid() != account.UID ||
		os.Getgid() != account.GID || os.Getegid() != account.GID {
		return errors.New("session helper credentials do not match the authenticated account")
	}
	groups, err := os.Getgroups()
	if err != nil {
		return fmt.Errorf("verify session groups: %w", err)
	}
	want := slices.Clone(account.Groups)
	if len(want) == 0 {
		want = []int{account.GID}
	}
	// Some Unix kernels include the effective GID in getgroups even when it
	// is not among the supplementary groups passed to setgroups.
	groups = slices.DeleteFunc(groups, func(gid int) bool { return gid == account.GID })
	want = slices.DeleteFunc(want, func(gid int) bool { return gid == account.GID })
	slices.Sort(groups)
	slices.Sort(want)
	if !slices.Equal(slices.Compact(groups), slices.Compact(want)) {
		return errors.New("session helper supplementary groups do not match the authenticated account")
	}
	return nil
}

func collectUserSelection(request userSelectionRequest, notices io.Writer) (userSelectionData, error) {
	account := request.Account
	cfg := &request.System
	home := account.HomeDir
	if config.ValidateHomeDir(home) != nil {
		home = ""
	}
	if !request.ExplicitConfig && home != "" {
		var err error
		cfg, err = userConfig(home, &request.System)
		if err != nil {
			return userSelectionData{}, fmt.Errorf("read authenticated user configuration: %w", err)
		}
	}
	var theme *dialog.DialogRC
	if cfg.DialogRC != "" {
		path := cfg.DialogRC
		if !filepath.IsAbs(path) && home != "" {
			path = filepath.Join(home, path)
		}
		var err error
		theme, err = readTheme(path, regularConfigFiles{})
		if err != nil {
			return userSelectionData{}, err
		}
	}
	var state config.State
	if home != "" {
		loaded, err := config.LoadStateForUser(home, account.UID)
		if err != nil {
			if _, err := fmt.Fprintf(notices, "Warning: cannot load session state: %q\n", err.Error()); err != nil {
				return userSelectionData{}, err
			}
		} else {
			state = *loaded
		}
	}
	discoverer := session.NewDiscoverer()
	discoverer.Notices = notices
	sessions, err := resolveSessions(cfg, home, discoverer.Discover)
	if err != nil {
		return userSelectionData{}, err
	}
	return userSelectionData{
		Config: *cfg, State: state, Sessions: sessions, Theme: theme,
		MOTD: previewLoginMOTD(account, cfg, request.BriefingStateHome),
	}, nil
}

func launchAsCurrentUser(request userLaunchRequest) error {
	account, chosen, plan := request.Account, request.Choice, request.Plan
	if account.UID == 0 && plan.Kind != session.Console {
		return fmt.Errorf("graphical sessions require an unprivileged authenticated account")
	}
	// This is the unprivileged launch helper, after verified kernel identity
	// and the supervisor's required PAM/session and terminal setup.
	if err := runLoginBriefing(request); err != nil {
		if errors.Is(err, dialog.ErrCancelled) {
			return nil
		}
		// The briefing itself is optional; a broken terminal UI must not
		// replace the result of authentication or block an otherwise valid login.
		fmt.Fprintf(os.Stderr, "Warning: cannot show login briefing: %q\n", err.Error())
	}
	dir, err := resolveSessionDirectory(account.HomeDir, os.Chdir, os.Stderr)
	if err != nil {
		return err
	}
	if err := config.SafeSaveSelectionAt(account.HomeDir, config.State{LastSession: chosen.Session.Name, LastSessionID: chosen.Session.Key()}, account.UID); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: cannot save session state: %q\n", err.Error())
	}
	env := config.EnvSliceToMap(request.Environment)
	env["PWD"] = dir
	inheritManagerDataDirs(account, plan.Kind, env)
	// All program resolution takes place after the credential transition
	// and chdir. The self-exec itself receives a clean environment.
	if err := os.Setenv("PATH", env["PATH"]); err != nil {
		return err
	}
	switch plan.Kind {
	case session.Console:
		console, err := BuildConsoleLaunchPlan(chosen.Session, ModeGettyLogin, exec.LookPath, session.ShellsFile)
		if err != nil {
			return err
		}
		// A selected registered login shell may replace the account default.
		// Resolve it here under the same credentials that will execute it.
		if console.ShellEnv != "" {
			env["SHELL"] = console.ShellEnv
		}
		return ExecProgram(console.Binary, console.Args, config.EnvMapToSlice(env))
	case session.Wayland:
		if len(plan.Args) == 0 {
			return errors.New("missing Wayland session command")
		}
		binary, err := exec.LookPath(plan.Args[0])
		if err != nil {
			return err
		}
		return ExecProgram(binary, plan.Args, config.EnvMapToSlice(env))
	case session.X11:
		cfg := chosen.Config
		if cfg == nil || !validVT(plan.VT) || plan.Display < 0 || plan.ExistingX {
			return errors.New("invalid authenticated X11 launch request")
		}
		environment := config.EnvMapToSlice(env)
		return x11.LaunchXSessionWithOptions(x11.LaunchOptions{
			Bin: plan.Args, Display: plan.Display, VT: plan.VT, CurrentVT: plan.VT, KeepTTY: true,
			ConsoleKit: ResolveUseConsoleKit(cfg, environment), CKTimeout: cfg.CKTimeout,
			AltStartX: cfg.AltStartX, StartXLog: cfg.StartXLog, ServerArgs: plan.ServerArgs, Env: environment,
		})
	default:
		return fmt.Errorf("unsupported session kind %q", plan.Kind)
	}
}

func validVT(vt string) bool {
	value, err := strconv.Atoi(vt)
	return err == nil && value >= 1 && value <= 63 && strconv.Itoa(value) == vt
}

func cleanUserOperationEnv(operation string, account *config.AccountInfo) []string {
	return []string{internalUserOperation + "=" + operation, "PATH=" + config.AccountPath(account.UID),
		"HOME=" + account.HomeDir, "USER=" + account.Username, "LOGNAME=" + account.Username}
}

func chooseAuthenticatedSession(ctx context.Context, request Selection, cfg *config.Config, account *config.AccountInfo, streams Streams) (SessionChoice, error) {
	if account == nil {
		return SessionChoice{}, errors.New("authenticated account is missing")
	}
	readCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	data, err := readAuthenticatedSelection(readCtx, userSelectionRequest{Account: *account, System: *cfg, ExplicitConfig: request.ConfigPath != "", BriefingStateHome: request.briefingStateHome}, streams.Err)
	cancel()
	if err != nil {
		return SessionChoice{}, err
	}
	// Treat even well-formed helper output as user controlled. Only the
	// configuration already loaded by the supervisor sets privileged VT policy.
	data.Config.Display, data.Config.XTTY, data.Config.LockTTY = cfg.Display, cfg.XTTY, cfg.LockTTY
	var receipt briefingReceipt
	choice, err := presentSession(ctx, request, &data.Config, &data.State, data.Sessions, account.HomeDir,
		func(ctx context.Context, title string, names, details []string, start, index int, _ string, version string) (int, error) {
			briefing, result := menuLoginBriefing(*account, &data.Config, data.Sessions, data.MOTD)
			selected, err := dialog.ShowMenu(title, names, details, start, index, "", version,
				dialog.ContextOption{Context: ctx}, dialog.ThemeOption{Theme: data.Theme}, request.health.dialogOption(), briefing)
			if err == nil && result.Shown {
				receipt = makeBriefingReceipt(&data.Config, data.MOTD, result.DismissMOTD)
			}
			return selected, err
		})
	choice.Briefing = receipt
	return choice, err
}

func superviseAuthenticatedSession(ctx context.Context, request Selection, chosen SessionChoice, plan LaunchPlan, account *config.AccountInfo, streams Streams, environment []string) error {

	if request.DebugEnv {
		if err := writeSessionDiagnostics(streams.Out, ModeGettyLogin, plan.Kind, account, environment); err != nil {
			return err
		}
	}
	code, err := runAuthenticatedProgram(ctx, userLaunchRequest{Account: *account, Choice: chosen, Plan: plan, Environment: environment}, streams)
	if err != nil {
		return fmt.Errorf("run authenticated session: %w", err)
	}
	if code != 0 && plan.Kind != session.Console {
		return &cmd.ErrExitCode{Code: code, Err: fmt.Errorf("%s session exited with status %d", plan.Kind, code)}
	}
	return &cmd.ErrExitCode{Code: code}
}

func safeMenuText(text string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r >= 127 && r <= 159 {
			return '�'
		}
		return r
	}, text)
}
