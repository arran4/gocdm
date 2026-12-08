package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
	"golang.org/x/sys/unix"
)

type logindProbe struct {
	query    func(context.Context, ...string) (string, error)
	seatFile func() bool
}

func systemLogind() logindProbe {
	return logindProbe{
		query: func(ctx context.Context, args ...string) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			// Resolve the distribution tool from system paths only.
			for _, path := range []string{"/usr/bin/loginctl", "/bin/loginctl"} {
				if _, err := os.Stat(path); err == nil {
					command := exec.CommandContext(ctx, path, args...)
					command.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
					output, err := command.Output()
					return string(output), err
				}
			}
			return "", exec.ErrNotFound
		},
		seatFile: func() bool {
			_, err := os.Stat("/run/systemd/seats/seat0")
			return err == nil
		},
	}
}

func (probe logindProbe) seatAvailable(ctx context.Context) bool {
	if probe.seatFile() {
		return true
	}
	seat, err := probe.query(ctx, "show-seat", "seat0", "--property=Id", "--value")
	return err == nil && strings.TrimSpace(seat) == "seat0"
}

func (probe logindProbe) verifySession(ctx context.Context, plan LaunchPlan, uid int, environment map[string]string) (bool, error) {
	// The spawned query belongs to this process's scope. The self alias does
	// not depend on the XDG_SESSION_ID received from a PAM module.
	out, err := probe.query(ctx, "show-session", "self", "--property=Id", "--property=User", "--property=Type", "--property=Seat", "--property=VTNr", "--property=Remote")
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if probe.seatAvailable(ctx) {
			return false, fmt.Errorf("PAM session did not establish verifiable logind registration for tty%s; inspect the login service journal", plan.VT)
		}
		return false, nil // Another session/seat manager may be in use.
	}
	values := config.EnvSliceToMap(strings.Split(out, "\n"))
	kind, err := plan.Kind.XDGType()
	if err != nil {
		return false, err
	}
	if values["Id"] == "" || values["User"] != strconv.Itoa(uid) || values["VTNr"] != plan.VT ||
		values["Seat"] != "seat0" || values["Type"] != kind || values["Remote"] != "no" {
		return false, fmt.Errorf("logind session does not match the authenticated owner, %s session type, and seat0 tty%s", kind, plan.VT)
	}
	if id := environment["XDG_SESSION_ID"]; id != "" && id != values["Id"] {
		return false, fmt.Errorf("PAM session identifier disagrees with logind registration for tty%s", plan.VT)
	}
	return true, nil
}

func verifyGraphicalLogin(ctx context.Context, plan LaunchPlan, uid int, environment []string) (graphicalSessionState, error) {
	env := config.EnvSliceToMap(environment)
	var state graphicalSessionState
	if plan.VT != "" {
		if vt, seat := env["XDG_VTNR"], env["XDG_SEAT"]; (vt != "" && vt != plan.VT) || (seat != "" && seat != "seat0") {
			return state, fmt.Errorf("PAM environment disagrees with the planned tty%s and seat0", plan.VT)
		}
		registered, err := systemLogind().verifySession(ctx, plan, uid, env)
		if err != nil {
			return state, err
		}
		state.registered = registered
	}
	if err := verifyRuntimeDirectory(plan.Kind, uid, env["XDG_RUNTIME_DIR"]); err != nil {
		return state, err
	}
	state.runtimeDirectory = env["XDG_RUNTIME_DIR"] != ""
	return state, nil
}

func verifyRuntimeDirectory(kind session.Kind, uid int, path string) error {
	if path == "" {
		if kind == session.Wayland {
			return fmt.Errorf("local Wayland login requires a user runtime directory from the session manager")
		}
		return nil
	}
	var info unix.Stat_t
	if !filepath.IsAbs(path) || unix.Lstat(path, &info) != nil ||
		info.Mode&unix.S_IFMT != unix.S_IFDIR || info.Mode&0o777 != 0o700 || info.Uid != uint32(uid) {
		return fmt.Errorf("session runtime directory must be a private directory owned by the authenticated account")
	}
	return nil
}
