package dialog

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

type briefingScreen struct {
	tcell.SimulationScreen
	keys    []tcell.Key
	started bool
	syncs   int
}

func (s *briefingScreen) Sync() { s.syncs++; s.SimulationScreen.Sync() }
func (s *briefingScreen) Show() {
	s.SimulationScreen.Show()
	if s.started {
		return
	}
	s.started = true
	for _, key := range s.keys {
		r := rune(0)
		if key == tcell.KeyRune {
			r = ' '
		}
		_ = s.PostEvent(tcell.NewEventKey(key, r, tcell.ModNone))
	}
}

func TestBriefingDismissSurvivesRedraw(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, scenario := range []struct {
		name                    string
		keys                    []tcell.Key
		wantDismiss, wantCancel bool
	}{
		{"continue", []tcell.Key{tcell.KeyEnter}, false, false},
		{"dismiss, scroll, redraw, continue", []tcell.Key{tcell.KeyBacktab, tcell.KeyRune, tcell.KeyPgDn, tcell.KeyCtrlL, tcell.KeyTab, tcell.KeyEnter}, true, false},
		{"cancel", []tcell.Key{tcell.KeyEscape}, false, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			screen := &briefingScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), keys: scenario.keys}
			dismiss, err := ShowLoginBriefing([]string{"Optional notice"}, true,
				ContextOption{Context: ctx}, ScreenFactoryOption(func() (tcell.Screen, error) { return screen, nil }))
			if dismiss != scenario.wantDismiss || errors.Is(err, ErrCancelled) != scenario.wantCancel || (err != nil && !scenario.wantCancel) {
				t.Fatalf("dismiss=%t, err=%v", dismiss, err)
			}
			if scenario.wantDismiss && screen.syncs == 0 {
				t.Fatal("Ctrl+L did not sync the screen")
			}
		})
	}
}
