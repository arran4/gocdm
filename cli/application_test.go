package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/cmd"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
)

type ownedTransaction struct {
	events   *[]string
	closeErr error
	closes   int
}

func (s *ownedTransaction) Username() string            { return "canonical-user" }
func (s *ownedTransaction) SetEnv(string, string) error { return nil }
func (s *ownedTransaction) OpenSession() error          { return nil }
func (s *ownedTransaction) Env() ([]string, error)      { return nil, nil }
func (s *ownedTransaction) DrainNotices() []auth.Notice { return nil }
func (s *ownedTransaction) CloseSession() error {
	s.closes++
	*s.events = append(*s.events, "close")
	return s.closeErr
}

func TestApplicationOwnsTransactionAcrossOperations(t *testing.T) {
	for _, stage := range []string{"selection", "planning", "execution", "child-success", "child-failure", "cleanup-failure"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			var events []string
			var output bytes.Buffer
			failure := errors.New("operation failed")
			cleanupFailure := errors.New("cleanup failed")
			transaction := &ownedTransaction{events: &events}
			if stage == "cleanup-failure" {
				transaction.closeErr = cleanupFailure
			}
			account := &config.AccountInfo{Username: "canonical-user", UID: 1001, GID: 1002}
			err := RunSession(Selection{Mode: ModeSelectLogin}, SessionContext{Context: context.Background()}, Streams{In: bytes.NewReader(nil), Out: &output, Err: &output},
				ProcessContext{UID: 0, EUID: 0, SupportsLogin: true, IsTerminal: func(int) bool { return true }},
				ConfigurationOperation(func(Selection, OperatingMode) (*config.Config, error) { return config.DefaultConfig(), nil }),
				AuthenticationOperation(func(context.Context, Selection, *config.Config, Streams) (*config.AccountInfo, auth.LoginSession, error) {
					events = append(events, "authenticate")
					return account, transaction, nil
				}),
				SelectionOperation(func(context.Context, Selection, OperatingMode, *config.Config, *config.AccountInfo, Streams) (SessionChoice, error) {
					events = append(events, "select")
					if stage == "selection" {
						return SessionChoice{}, failure
					}
					return SessionChoice{Session: session.Session{Name: "Selected", Type: "C", Exec: "unused"}}, nil
				}),
				PlanningOperation(func(Selection, OperatingMode, SessionChoice, Streams) (LaunchPlan, error) {
					events = append(events, "plan")
					if stage == "planning" {
						return LaunchPlan{}, failure
					}
					return LaunchPlan{Kind: "C", Binary: "unused", Args: []string{"unused"}}, nil
				}),
				ExecutionOperation(func(_ context.Context, _ Selection, _ OperatingMode, _ SessionChoice, _ LaunchPlan, got *config.AccountInfo, tx auth.LoginSession, _ Streams) error {
					events = append(events, "execute")
					if got != account || tx != transaction {
						t.Fatal("authenticated ownership was lost")
					}
					if stage == "execution" {
						return failure
					}
					if stage == "child-failure" {
						return &cmd.ErrExitCode{Code: 17}
					}
					return &cmd.ErrExitCode{Code: 0}
				}),
			)
			wantEvents := []string{"authenticate", "select"}
			if stage != "selection" {
				wantEvents = append(wantEvents, "plan")
			}
			if stage != "selection" && stage != "planning" {
				wantEvents = append(wantEvents, "execute")
			}
			wantEvents = append(wantEvents, "close")
			if !reflect.DeepEqual(events, wantEvents) || transaction.closes != 1 {
				t.Fatalf("events=%v closes=%d", events, transaction.closes)
			}
			switch stage {
			case "selection", "planning", "execution":
				if !errors.Is(err, failure) {
					t.Fatalf("lost operation error: %v", err)
				}
			case "cleanup-failure":
				var exit *cmd.ErrExitCode
				if !errors.Is(err, cleanupFailure) || !errors.As(err, &exit) || exit.Code != 1 || exit.Err == nil {
					t.Fatalf("cleanup was suppressed by successful child: %v", err)
				}
			default:
				var exit *cmd.ErrExitCode
				code := 0
				if stage == "child-failure" {
					code = 17
				}
				if !errors.As(err, &exit) || exit.Code != code {
					t.Fatalf("child result=%v; want status %d", err, code)
				}
			}
			if output.Len() != 0 {
				t.Fatalf("application rendered its returned error: %q", output.String())
			}
		})
	}
}

func TestApplicationUserModeNeverAuthenticates(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	err := RunSession(Selection{Mode: ModeSelectUser, DryRun: true}, SessionContext{Context: context.Background()}, Streams{Out: &output},
		ConfigurationOperation(func(Selection, OperatingMode) (*config.Config, error) { return config.DefaultConfig(), nil }),
		AuthenticationOperation(func(context.Context, Selection, *config.Config, Streams) (*config.AccountInfo, auth.LoginSession, error) {
			t.Fatal("ordinary selector authenticated")
			return nil, nil, nil
		}),
		SelectionOperation(func(context.Context, Selection, OperatingMode, *config.Config, *config.AccountInfo, Streams) (SessionChoice, error) {
			return SessionChoice{}, nil
		}),
		PlanningOperation(func(Selection, OperatingMode, SessionChoice, Streams) (LaunchPlan, error) {
			return LaunchPlan{Kind: "C", Args: []string{"console", "argument"}}, nil
		}),
		ExecutionOperation(func(context.Context, Selection, OperatingMode, SessionChoice, LaunchPlan, *config.AccountInfo, auth.LoginSession, Streams) error {
			t.Fatal("dry-run executed")
			return nil
		}),
	)
	if err != nil || output.String() != "Dry run: would execute console program: console [argument]\n" {
		t.Fatalf("output=%q error=%v", output.String(), err)
	}
}

func TestCleanupPreservesChildFailureAndErrorIdentity(t *testing.T) {
	cleanup := errors.New("restore failed")
	err := joinSessionCleanup(&cmd.ErrExitCode{Code: 42}, "restore TTY", cleanup)
	var exit *cmd.ErrExitCode
	if !errors.As(err, &exit) || exit.Code != 42 || !errors.Is(exit.Err, cleanup) {
		t.Fatalf("result=%v", err)
	}
	operation := errors.New("launch failed")
	err = joinSessionCleanup(operation, "close PAM", cleanup)
	if !errors.Is(err, operation) || !errors.Is(err, cleanup) {
		t.Fatalf("errors were lost: %v", err)
	}
}

type failingOutput struct{ err error }

func (w failingOutput) Write([]byte) (int, error) { return 0, w.err }

func TestDryRunReturnsOutputFailure(t *testing.T) {
	failure := fmt.Errorf("output unavailable: %w", io.ErrClosedPipe)
	err := describeSessionLaunch(failingOutput{failure}, LaunchPlan{Kind: "C", Args: []string{"program"}})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("error=%v", err)
	}
}
