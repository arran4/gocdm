package dialog

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

type menuBriefingScreen struct {
	tcell.SimulationScreen
	width, height int
	frames        []string
	afterFrame    func(*menuBriefingScreen, int)
}

func (s *menuBriefingScreen) Init() error {
	if err := s.SimulationScreen.Init(); err != nil {
		return err
	}
	s.SetSize(s.width, s.height)
	return nil
}

func (s *menuBriefingScreen) Show() {
	s.SimulationScreen.Show()
	cells, width, height := s.GetContents()
	var frame strings.Builder
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if r := cells[y*width+x].Runes; len(r) != 0 {
				frame.WriteString(string(r))
			} else {
				frame.WriteByte(' ')
			}
		}
		frame.WriteByte('\n')
	}
	s.frames = append(s.frames, frame.String())
	s.afterFrame(s, len(s.frames))
}

func (s *menuBriefingScreen) key(key tcell.Key, r rune) {
	_ = s.PostEvent(tcell.NewEventKey(key, r, tcell.ModNone))
}

func TestMenuBriefingAdaptivePresentation(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		width, height          int
		resize, cancel, long   bool
		wantShown, wantDismiss bool
	}{
		{name: "wide", width: 120, height: 24, wantShown: true, wantDismiss: true},
		{name: "tall", width: 60, height: 28, wantShown: true, wantDismiss: true},
		{name: "small", width: 36, height: 12},
		{name: "resize smaller", width: 120, height: 24, resize: true},
		{name: "cancel", width: 120, height: 24, cancel: true},
		{name: "long text falls back", width: 120, height: 24, long: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			screen := &menuBriefingScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: tc.width, height: tc.height}
			names := []string{"Plasma", "Console"}
			result := MenuBriefingResult{}
			screen.afterFrame = func(s *menuBriefingScreen, n int) {
				switch n {
				case 1:
					s.key(tcell.KeyDown, 0)
				case 2:
					s.key(tcell.KeyRune, 'h')
				case 3:
					if tc.resize {
						s.SetSize(36, 12)
						_ = s.PostEvent(tcell.NewEventResize(36, 12))
					} else {
						s.key(tcell.KeyCtrlL, 0)
					}
				case 4:
					if tc.cancel {
						s.key(tcell.KeyEscape, 0)
					} else {
						s.key(tcell.KeyEnter, 0)
					}
				}
			}
			index, err := ShowMenu("Sessions", names, nil, 0, 0, "", "", ContextOption{Context: ctx}, ScreenOption{Screen: screen},
				MenuBriefingOption{CanDismissMOTD: true, Result: &result, Text: func(index int) string {
					text := "Signed in as fixture.\n\nSelected session: " + names[index] + "\n\nMessage of the day\nHello [blue] world."
					if tc.long {
						text += strings.Repeat("\nAdditional line.", 100)
					}
					return text
				}})
			if tc.cancel {
				if err == nil || index != -1 {
					t.Fatalf("cancel returned %d, %v", index, err)
				}
			} else if err != nil || index != 1 {
				t.Fatalf("selected %d, %v; want Console", index, err)
			}
			if result.Shown != tc.wantShown || result.DismissMOTD != tc.wantDismiss {
				t.Fatalf("result = %+v; expected shown=%v dismiss=%v", result, tc.wantShown, tc.wantDismiss)
			}
			if len(screen.frames) < 4 {
				t.Fatalf("only %d frames", len(screen.frames))
			}
			visible := strings.Contains(screen.frames[0], "Signed in as fixture.")
			if visible != (tc.width >= 40 && !tc.long) {
				t.Fatalf("unexpected first-frame visibility %v", visible)
			}
			if visible {
				if !strings.Contains(screen.frames[1], "Selected session: Console") || !strings.Contains(screen.frames[0], "Hello [blue] world.") {
					t.Fatal("welcome did not display literal text and follow selection")
				}
				if !strings.Contains(screen.frames[2], "[x] Hide MOTD") {
					t.Fatal("dismiss toggle not rendered")
				}
			}
			if tc.resize && strings.Contains(screen.frames[3], "Signed in as fixture.") {
				t.Fatal("welcome remained visible after small resize")
			}
		})
	}
}
