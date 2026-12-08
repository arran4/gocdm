package cli

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
)

type twoDisplaysOccupied struct{ systemXDisplays }

func (twoDisplaysOccupied) FindFreeDisplay() (int, error) { return 2, nil }

func TestDirectX11PlanKeepsLoginVT(t *testing.T) {
	t.Parallel()
	occupied := errors.New("foreground occupied")
	for _, tc := range []struct {
		name, xtty string
		terminal   func(Streams) (loginVT, error)
		want       string
	}{
		{name: "default"},
		{name: "same VT", xtty: "3"},
		{name: "keep", xtty: "keep"},
		{name: "different VT", xtty: "7", want: "separate VT handoff"},
		{name: "occupied", terminal: func(Streams) (loginVT, error) { return loginVT{}, occupied }, want: occupied.Error()},
		{name: "no VT", terminal: func(Streams) (loginVT, error) { return loginVT{}, nil }, want: "controlling Linux virtual terminal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			planner := newLaunchPlanner()
			planner.displays = twoDisplaysOccupied{}
			planner.supportsX = true
			planner.loginVT = func(Streams) (loginVT, error) { return loginVT{"3"}, nil }
			if tc.terminal != nil {
				planner.loginVT = tc.terminal
			}
			cfg := config.DefaultConfig()
			cfg.XTTY = tc.xtty
			chosen := SessionChoice{Config: cfg, Session: session.Session{Type: session.X11, Exec: "/usr/bin/desktop"}}
			plan, err := planner.plan(Selection{}, ModeGettyLogin, chosen, Streams{})
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("wanted %q, got %v", tc.want, err)
				}
				return
			}
			if err != nil || plan.Display != 2 || plan.VT != "3" || !slices.Contains(plan.ServerArgs, "-keeptty") {
				t.Fatalf("X display :2 must use tty3: %+v, %v", plan, err)
			}
		})
	}
	if _, err := planX11LoginVT("keep", loginVT{"3"}, []string{"vt9"}); err == nil {
		t.Fatal("serverargs could override the planned VT")
	}
}

type ttyLoginSession struct{ spyLoginSession }

func (s *ttyLoginSession) SetTTY(tty string) error {
	*s.events = append(*s.events, "PAM_TTY="+tty)
	return nil
}

func TestGettyGraphicalExecutionOrder(t *testing.T) {
	t.Parallel()
	registrationFailure := errors.New("registration mismatch")
	startFailure := errors.New("startx failed")
	for _, tc := range []struct {
		name          string
		verify, start error
	}{
		{name: "registration prevents lease and start", verify: registrationFailure},
		{name: "launch failure restores lease", start: startFailure},
		{name: "logout restores lease"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var events []string
			transaction := &ttyLoginSession{spyLoginSession{events: &events}}
			account := &config.AccountInfo{UID: 1001, Username: "alice", HomeDir: "/home/alice"}
			plan := LaunchPlan{Kind: session.X11, VT: "3", Display: 2}
			execution := gettySessionExecution{
				environment: newSessionExecutor().environment,
				terminal: func(Streams) (loginVT, error) {
					events = append(events, "verify_tty")
					return loginVT{"3"}, nil
				},
				verifyGraphical: func(_ context.Context, actual LaunchPlan, uid int, _ []string) (graphicalSessionState, error) {
					if actual.VT != "3" || actual.Display != 2 || uid != account.UID {
						t.Fatalf("registration checked against incorrect identity: %+v UID %d", actual, uid)
					}
					events = append(events, "verify_registration")
					return graphicalSessionState{}, tc.verify
				},
				lease: func(*config.AccountInfo, io.Reader) (TTYCleanup, string, error) {
					events = append(events, "lease")
					return func() error { events = append(events, "restore"); return nil }, "3", nil
				},
				supervise: func(context.Context, Selection, SessionChoice, LaunchPlan, *config.AccountInfo, Streams, []string) error {
					events = append(events, "start")
					return tc.start
				},
			}
			choice := SessionChoice{Config: config.DefaultConfig(), Session: session.Session{Type: session.X11, Name: "Desktop"}}
			err := execution.run(context.Background(), Selection{}, choice, plan, account, transaction, Streams{Out: io.Discard, Err: io.Discard})
			want := []string{"verify_tty", "PAM_TTY=tty3", "set_env:XDG_SESSION_TYPE", "set_env:XDG_SESSION_CLASS", "set_env:XDG_SESSION_DESKTOP", "set_env:XDG_CURRENT_DESKTOP", "set_env:XDG_VTNR", "set_env:XDG_SEAT", "open_session", "drain_notices", "verify_registration"}
			if tc.verify == nil {
				want = append(want, "verify_tty", "lease", "start", "restore")
			}
			if wantErr := tc.verify; wantErr != nil && !errors.Is(err, wantErr) || wantErr == nil && !errors.Is(err, tc.start) {
				t.Fatalf("execution returned %v", err)
			}
			if !reflect.DeepEqual(events, want) || transaction.pamPutEnv["XDG_VTNR"] != "3" || transaction.pamPutEnv["XDG_SEAT"] != "seat0" {
				t.Fatalf("execution order or PAM metadata: %v, %+v", events, transaction.pamPutEnv)
			}
		})
	}
}
