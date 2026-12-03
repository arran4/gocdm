package dialog

import (
	_ "embed"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestMapColor(t *testing.T) {
	tests := []struct {
		input    string
		expected tcell.Color
	}{
		{"BLACK", tcell.ColorBlack},
		{"RED", tcell.ColorRed},
		{"GREEN", tcell.ColorGreen},
		{"YELLOW", tcell.ColorYellow},
		{"BLUE", tcell.ColorBlue},
		{"MAGENTA", tcell.ColorPurple},
		{"CYAN", tcell.ColorTeal},
		{"WHITE", tcell.ColorWhite},
		{"unknown", tcell.ColorDefault},
		{"   blue  ", tcell.ColorBlue},
		{"red", tcell.ColorRed},
	}

	for _, tt := range tests {
		actual := MapColor(tt.input)
		if actual != tt.expected {
			t.Errorf("MapColor(%q): expected %v, got %v", tt.input, tt.expected, actual)
		}
	}
}

// scriptedScreen queues input after tview initializes this invocation's screen.
// No process stream replacement, real terminal, or scheduling delay is needed.
type scriptedScreen struct {
	tcell.SimulationScreen
	events []*tcell.EventKey
}

func (s *scriptedScreen) Init() error {
	if err := s.SimulationScreen.Init(); err != nil {
		return err
	}
	for _, event := range s.events {
		if err := s.PostEvent(event); err != nil {
			return err
		}
	}
	return nil
}

//go:embed testdata/menu.dialogrc
var menuTheme string

func TestIndependentMenus(t *testing.T) {
	for _, tc := range []struct {
		name         string
		defaultIndex int
		keys         []tcell.Key
		details      bool
		theme        bool
		want         int
		cancelled    bool
	}{
		{name: "first selection", keys: []tcell.Key{tcell.KeyEnter}},
		{name: "remembered selection", defaultIndex: 1, keys: []tcell.Key{tcell.KeyEnter}, want: 1},
		{name: "cancel", keys: []tcell.Key{tcell.KeyEscape}, want: -1, cancelled: true},
		{name: "theme", keys: []tcell.Key{tcell.KeyEnter}, theme: true},
		{name: "details then selection", keys: []tcell.Key{tcell.KeyRune, tcell.KeyEnter, tcell.KeyEnter}, details: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			screen := &scriptedScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8")}
			for _, key := range tc.keys {
				var runeKey rune
				if key == tcell.KeyRune {
					runeKey = '?'
				}
				screen.events = append(screen.events, tcell.NewEventKey(key, runeKey, tcell.ModNone))
			}
			opts := []any{ScreenOption{Screen: screen}}
			if tc.theme {
				theme, err := ParseDialogRCReader(strings.NewReader(menuTheme))
				if err != nil {
					t.Fatal(err)
				}
				opts = append(opts, ThemeOption{Theme: theme})
			}
			var details []string
			if tc.details {
				details = []string{"Detail A", "Detail B"}
			}
			got, err := ShowMenu("Test Menu", []string{"Option A", "Option B"}, details, 0, tc.defaultIndex, "", "dev", opts...)
			if got != tc.want || (err != nil) != tc.cancelled {
				t.Fatalf("selection=%d error=%v; want index=%d cancelled=%v", got, err, tc.want, tc.cancelled)
			}
		})
	}
}

func TestDialogOptionsAndThemeFailures(t *testing.T) {
	first := &DialogRC{Strings: map[string]string{"title": "first"}}
	last := &DialogRC{Strings: map[string]string{"title": "last"}}
	app, theme, _, err := newDialog("unopened-theme", []any{ThemeOption{Theme: first}, ThemeOption{Theme: last}, ScreenOption{Screen: tcell.NewSimulationScreen("UTF-8")}})
	if app != nil {
		defer app.Stop()
	}
	if err != nil || theme != last {
		t.Fatalf("theme=%v error=%v", theme, err)
	}
	if _, _, _, err := newDialog("", []any{true}); err == nil {
		t.Fatal("expected unsupported option error")
	}
	if _, err := ShowMenu("", nil, nil, 0, 0, "missing-theme", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("theme error=%v", err)
	}
}

func TestLastScreenOptionWins(t *testing.T) {
	unused := tcell.NewSimulationScreen("UTF-8")
	last := &scriptedScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), events: []*tcell.EventKey{tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)}}
	got, err := ShowMenu("", []string{"Selected"}, nil, 0, 0, "unopened-theme", "", ScreenOption{Screen: unused}, ScreenOption{Screen: last}, ThemeOption{})
	if err != nil || got != 0 {
		t.Fatalf("selection=%d error=%v", got, err)
	}
}
