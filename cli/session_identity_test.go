package cli

import (
	"context"
	"io"
	"reflect"
	"testing"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
)

func TestConfiguredSessionsRetainKeysAcrossReorder(t *testing.T) {
	t.Parallel()
	first := config.DefaultConfig()
	first.BinList = []string{`first "two words"`, "second", `first 'two words'`}
	first.NameList = []string{"Shared", "Shared", "Duplicate command"}
	first.FlagList = []string{"C", "W", "C"}
	sessions, err := resolveSessions(first, "", nil)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("configured deduplication: %+v %v", sessions, err)
	}
	second := config.DefaultConfig()
	second.BinList = []string{"second", `first 'two words'`}
	second.NameList = []string{"Renamed second", "Renamed first"}
	second.FlagList = []string{"W", "C"}
	reordered, err := resolveSessions(second, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual([]session.ID{sessions[0].ID, sessions[1].ID}, []session.ID{reordered[1].ID, reordered[0].ID}) {
		t.Fatalf("keys depend on labels/order: %+v %+v", sessions, reordered)
	}
}

func TestSelectorUsesSavedIdentityWithDuplicateLabels(t *testing.T) {
	t.Parallel()
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "stable", true: "legacy ambiguous"}[legacy], func(t *testing.T) {
			t.Parallel()
			candidates := []session.Session{{ID: session.DesktopID(session.X11, "one.desktop"), Name: "Shared", Type: session.X11}, {ID: session.DesktopID(session.Wayland, "two.desktop"), Name: "Shared", Type: session.Wayland}}
			state := &config.State{LastSession: "Shared"}
			want := 1
			if legacy {
				want = 0
			} else {
				state.LastSessionID = candidates[1].ID
			}
			selector := sessionSelector{
				files:    selectionFiles{home: func() (string, error) { return "/synthetic/home", nil }, loadState: func(string, int) (*config.State, error) { return state, nil }},
				discover: func(string) ([]session.Session, error) { return candidates, nil },
				menu: func(_ context.Context, _ string, _ []string, _ []string, _ int, index int, _ string, _ string) (int, error) {
					if index != want {
						t.Fatalf("menu default %d want %d", index, want)
					}
					return index, nil
				},
			}
			choice, err := selector.choose(context.Background(), Selection{}, ModeUserSession, config.DefaultConfig(), nil, Streams{Out: io.Discard, Err: io.Discard})
			if err != nil || choice.Session.ID != candidates[want].ID {
				t.Fatalf("choice=%+v err=%v", choice, err)
			}
		})
	}
}
