package dialog

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/internal/dashboard"
	"github.com/gdamore/tcell/v2"
)

func TestDashboardSessionKeepsCentralControlAndNoAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		visible       bool
	}{
		{"large", 130, 36, true}, {"small", 38, 12, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			screen := &menuBriefingScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: tc.width, height: tc.height}
			screen.afterFrame = func(s *menuBriefingScreen, n int) {
				if n == 1 {
					s.key(tcell.KeyEnter, 0)
				}
			}
			result := MenuBriefingResult{}
			layout := DashboardResult{}
			index, err := ShowMenu("Sessions", []string{"Plasma", "Console"}, nil, 0, 0, "", "", ContextOption{Context: ctx}, ScreenOption{Screen: screen},
				DashboardOption{Enabled: true, Mode: dashboard.BestFit, Panels: []dashboard.Panel{{Key: "cpu", Title: "CPU", Lines: []string{"20%"}, Width: 16, Height: 3}}, Result: &layout},
				MenuBriefingOption{CanDismissMOTD: true, Result: &result, Panels: func(index int) []dashboard.Panel {
					return []dashboard.Panel{{Key: "@motd", Title: "MOTD", Lines: []string{"Fixture notice"}, Width: 24, Height: 3}}
				}})
			if err != nil || index != 0 {
				t.Fatalf("selection %d %v", index, err)
			}
			if result.Shown != tc.visible || result.DismissMOTD || layout.Shown["@motd"] != tc.visible {
				t.Fatalf("receipt %+v shown %+v", result, layout.Shown)
			}
			if strings.Contains(screen.frames[0], "Fixture notice") != tc.visible || strings.Contains(screen.frames[0], "Hide MOTD") {
				t.Fatalf("unexpected dashboard view")
			}
			if !strings.Contains(screen.frames[0], "Plasma") {
				t.Fatal("primary menu lost")
			}
		})
	}
}
func TestDashboardLoginAndOverflow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	panels := []dashboard.Panel{{Key: "a", Title: "System load", Lines: []string{"1.2 1.3 1.4"}, Width: 22, Height: 3}}
	screen := &menuBriefingScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 120, height: 32}
	screen.afterFrame = func(s *menuBriefingScreen, n int) {
		if n == 1 {
			s.key(tcell.KeyEnter, 0)
		}
	}
	c := NewConversation("Login", "", "", ContextOption{Context: ctx}, ScreenOption{Screen: screen}, DashboardOption{Enabled: true, Panels: panels})
	if _, err := c.Prompt(auth.Prompt{Style: auth.PromptVisible, Text: "username"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(screen.frames[0], "username") || !strings.Contains(screen.frames[0], "1.2 1.3 1.4") {
		t.Fatal("login control/module absent")
	}
	// On a small screen, the overflow dashboard retains unfitted modules as
	// scrollable text beside the normal Continue/Cancel workflow.
	small := &menuBriefingScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 38, height: 12}
	small.afterFrame = func(s *menuBriefingScreen, n int) {
		if n == 1 {
			s.key(tcell.KeyEnter, 0)
		}
	}
	if _, err := ShowLoginBriefing(nil, false, ContextOption{Context: ctx}, ScreenOption{Screen: small}, DashboardOption{Enabled: true, Panels: panels}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(small.frames[0], "1.2 1.3 1.4") {
		t.Fatal("overflow module lost")
	}
}
