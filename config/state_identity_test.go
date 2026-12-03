package config

import (
	"embed"
	"os"
	"strings"
	"testing"

	"github.com/arran4/gocdm/session"
)

//go:embed testdata/state/*.json
var stateFixtures embed.FS

func TestSavedStateMigration(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		id      session.ID
		version int
		invalid bool
	}{
		{"legacy.json", "", 0, false},
		{"stable.json", "desktop:v1:W:plasma.desktop", 1, false},
		{"future.json", "", 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			data, err := stateFixtures.ReadFile("testdata/state/" + test.name)
			if err != nil {
				t.Fatal(err)
			}
			state, err := decodeState(data)
			if test.invalid {
				if err == nil || !strings.Contains(err.Error(), "version") {
					t.Fatalf("future state accepted: %+v %v", state, err)
				}
				return
			}
			if err != nil || state.Version != test.version || state.LastSessionID != test.id || state.LastSession == "" {
				t.Fatalf("migration: %+v %v", state, err)
			}
		})
	}
}

func TestStableStateRoundTrip(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	want := State{Version: 1, LastSession: "Same display label", LastSessionID: session.DesktopID(session.Wayland, "plasma.desktop")}
	if err := SafeSaveSelectionAt(home, want, os.Geteuid()); err != nil {
		t.Fatal(err)
	}
	got, err := LoadStateForUser(home, os.Geteuid())
	if err != nil || *got != want {
		t.Fatalf("saved=%+v err=%v want=%+v", got, err, want)
	}
}

func TestConfigurationKindValidation(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"C", "console", "W", "wayland", "X", "x11"} {
		cfg := DefaultConfig()
		cfg.BinList = []string{"command"}
		cfg.FlagList = []string{raw}
		if err := validateSessionLists(cfg); err != nil {
			t.Fatalf("legacy kind %q rejected: %v", raw, err)
		}
	}
	cfg := DefaultConfig()
	cfg.BinList = []string{"command"}
	cfg.FlagList = []string{"wayward"}
	if err := validateSessionLists(cfg); err == nil {
		t.Fatal("unknown kind accepted")
	}
}
