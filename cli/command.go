package cli

import (
	"fmt"
	"os"

	"github.com/arran4/gocdm/cmd"
)

// Select is a subcommand `gocdm` -- Select a console, X11 or Wayland session.
// CLI-Parser: go-flag
//
// Flags:
//
//	configPath: --config Path to configuration file.
//	rcfile: @1 (optional) Legacy configuration file path.
//	mode: --mode (default: "auto") Operating mode: auto, login (getty), or user (autostart).
//	login: --login Authenticate using PAM in direct getty mode.
//	tuiLogin: --tui-login (default: true) Use the terminal UI for authentication.
//	pamService: --pam-service (default: "login") PAM service for direct getty mode.
//	dryRun: --dry-run Print the selected command without executing it.
//	forceMenu: --menu Show the menu even when only one session is found.
//	debugEnv: --debug-env Print redacted session diagnostics before execution.
//	seen: (flag presence) Explicit command inputs.
func Select(configPath, rcfile, mode string, login, tuiLogin bool, pamService string, dryRun, forceMenu, debugEnv bool, seen map[string]bool) error {
	selection, err := ResolveModeSelection(seen["mode"], mode, seen["login"], login)
	if err != nil {
		return &cmd.ErrExitCode{Code: 2, Err: err}
	}
	if configPath != "" && rcfile != "" {
		return &cmd.ErrExitCode{Code: 2, Err: fmt.Errorf("cannot use both positional config path and -config; use one source")}
	}
	if configPath == "" {
		configPath = rcfile
	}
	var result error
	RunSession(Selection{
		ConfigPath: configPath, Mode: selection, DryRun: dryRun,
		ForceMenu: forceMenu, ConsoleLogin: !tuiLogin, PAMService: pamService, DebugEnv: debugEnv,
	}, func(code int) { result = &cmd.ErrExitCode{Code: code} })
	return result
}

// InternalSaveState dispatches the restricted self-exec helper before the CLI.
func InternalSaveState() (code int, handled bool) {
	if os.Getenv("GOCDM_INTERNAL_SAVE_STATE") != "1" {
		return 0, false
	}
	runInternalSaveState(func(status int) { code = status })
	return code, true
}
