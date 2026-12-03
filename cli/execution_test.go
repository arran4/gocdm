package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/cmd"
	"github.com/arran4/gocdm/config"
)

func TestExecutorRestoresTTYBeforeTransactionClose(t *testing.T) {
	for _, scenario := range []string{"success", "child-failure", "start-failure", "restore-failure", "diagnostic-failure", "state-warning-failure"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			var events []string
			failure := errors.New("boundary failed")
			transaction := &ownedTransaction{events: &events}
			account := &config.AccountInfo{Username: "canonical-user", HomeDir: "/home/target", UID: 1001, GID: 1002, Shell: "/bin/test-shell"}
			executor := sessionExecutor{
				environment: sessionEnvironment{pid: 99, directory: func(home string, _ io.Writer) (string, error) { return home, nil }, currentVT: func() string { return "2" }},
				state: sessionPersistence{saveAuthenticated: func(*config.AccountInfo, config.State) error {
					events = append(events, "save")
					if scenario == "state-warning-failure" {
						return failure
					}
					return nil
				}},
				prepareTTY: func(*config.AccountInfo) (TTYCleanup, string, error) {
					events = append(events, "prepare-tty")
					return func() error {
						events = append(events, "restore-tty")
						if scenario == "restore-failure" {
							return failure
						}
						return nil
					}, "2", nil
				},
				programs: programLauncher{supervise: func(spec SupervisedSessionSpec) (int, error) {
					events = append(events, "child")
					if spec.Account != account || spec.Dir != "/home/target" || spec.Binary != "unused" {
						t.Fatalf("launch context=%+v", spec)
					}
					if scenario == "start-failure" {
						return 1, failure
					}
					if scenario == "child-failure" {
						return 23, nil
					}
					return 0, nil
				}},
			}
			var output bytes.Buffer
			streams := Streams{In: bytes.NewReader(nil), Out: &output, Err: &output}
			if scenario == "state-warning-failure" {
				streams.Err = failingOutput{io.ErrClosedPipe}
			}
			if scenario == "diagnostic-failure" {
				streams.Out = failingOutput{io.ErrClosedPipe}
			}
			err := RunSession(Selection{Mode: ModeSelectLogin, DebugEnv: scenario == "diagnostic-failure"}, SessionContext{Context: context.Background()}, streams,
				ProcessContext{UID: 0, EUID: 0, SupportsLogin: true, IsTerminal: func(int) bool { return true }},
				ConfigurationOperation(func(Selection, OperatingMode) (*config.Config, error) { return config.DefaultConfig(), nil }),
				AuthenticationOperation(func(context.Context, Selection, *config.Config, Streams) (*config.AccountInfo, auth.LoginSession, error) {
					return account, transaction, nil
				}),
				SelectionOperation(func(context.Context, Selection, OperatingMode, *config.Config, *config.AccountInfo, Streams) (SessionChoice, error) {
					return SessionChoice{}, nil
				}),
				PlanningOperation(func(Selection, OperatingMode, SessionChoice, Streams) (LaunchPlan, error) {
					return LaunchPlan{Kind: "C", Binary: "unused", Args: []string{"unused"}}, nil
				}),
				ExecutionOperation(executor.run),
			)
			want := []string{"prepare-tty", "save", "child", "restore-tty", "close"}
			if scenario == "diagnostic-failure" || scenario == "state-warning-failure" {
				want = []string{"prepare-tty", "save", "restore-tty", "close"}
			}
			if !reflect.DeepEqual(events, want) || transaction.closes != 1 {
				t.Fatalf("events=%v closes=%d", events, transaction.closes)
			}
			if (scenario == "restore-failure" || scenario == "start-failure") && !errors.Is(err, failure) {
				t.Fatalf("boundary failure lost: %v", err)
			}
			if (scenario == "diagnostic-failure" || scenario == "state-warning-failure") && !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("diagnostic writer failure lost: %v", err)
			}
			if scenario == "child-failure" {
				var exit *cmd.ErrExitCode
				if !errors.As(err, &exit) || exit.Code != 23 {
					t.Fatalf("child status=%v", err)
				}
			}
		})
	}
}
