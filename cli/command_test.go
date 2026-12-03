package cli

import (
	"errors"
	"testing"
)

func TestIndependentCommandOperations(t *testing.T) {
	for _, mode := range []ModeSelection{ModeSelectUser, ModeSelectLogin} {
		t.Run(string(mode), func(t *testing.T) {
			t.Parallel()
			calls := 0
			failure := errors.New("invocation failure")
			action := SessionAction(func(request Selection) error {
				calls++
				if request.Mode != mode || request.ConfigPath != "example" || !request.ConsoleLogin || !request.DryRun || !request.ForceMenu || !request.DebugEnv || request.PAMService != "test-service" {
					t.Fatalf("unexpected application request: %+v", request)
				}
				return failure
			})
			err := Select(action, "example", "", string(mode), false, false, "test-service", true, true, true, map[string]bool{"mode": true})
			if !errors.Is(err, failure) || calls != 1 {
				t.Fatalf("calls=%d error=%v", calls, err)
			}
		})
	}
}

func TestInvalidCommandDoesNotAcquireApplication(t *testing.T) {
	action := SessionAction(func(Selection) error {
		t.Fatal("application called for invalid command inputs")
		return nil
	})
	if err := Select(action, "first", "second", "user", false, true, "login", false, false, false, nil); err == nil {
		t.Fatal("mixed configuration sources accepted")
	}
	if err := Select(action, "", "", "login", false, true, "login", false, false, false, map[string]bool{"mode": true, "login": true}); err == nil {
		t.Fatal("conflicting explicit false accepted")
	}
}
