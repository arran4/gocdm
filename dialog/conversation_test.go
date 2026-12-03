package dialog

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/arran4/gocdm/auth"
	"github.com/gdamore/tcell/v2"
)

// Input advances with actual draws, so echo assertions observe an entered value
// before submitting it. Simulation screens never touch a real terminal.
type promptScreen struct {
	tcell.SimulationScreen
	stage, finishes    int
	input              string
	visible            bool
	cancel             bool
	onDraw             func()
	initFailure, error error
	frame              string
}

func (screen *promptScreen) Init() error {
	if screen.initFailure != nil {
		return screen.initFailure
	}
	return screen.SimulationScreen.Init()
}
func (screen *promptScreen) Fini() { screen.finishes++; screen.SimulationScreen.Fini() }
func (screen *promptScreen) Show() {
	screen.SimulationScreen.Show()
	if screen.onDraw != nil {
		callback := screen.onDraw
		screen.onDraw = nil
		callback()
	}
	queue := func(key tcell.Key, r rune) {
		if err := screen.PostEvent(tcell.NewEventKey(key, r, tcell.ModNone)); err != nil {
			screen.error = err
		}
	}
	if screen.stage == 0 {
		screen.stage++
		if screen.cancel {
			queue(tcell.KeyEscape, 0)
			return
		}
		if screen.input == "" {
			queue(tcell.KeyEnter, 0)
			return
		}
		for _, r := range screen.input {
			queue(tcell.KeyRune, r)
		}
		return
	}
	if screen.stage == 1 {
		screen.stage++
		cells, _, _ := screen.GetContents()
		var contents strings.Builder
		for _, cell := range cells {
			contents.WriteString(string(cell.Runes))
		}
		screen.frame = contents.String()
		if screen.visible && !strings.Contains(screen.frame, "Ω") {
			screen.error = errors.New("visible response was hidden")
		}
		if !screen.visible && (strings.Contains(screen.frame, "Ω") || !strings.Contains(screen.frame, "*")) {
			screen.error = errors.New("hidden response was not masked")
		}
		queue(tcell.KeyEnter, 0)
	}
}

func TestIndependentTUIConversationPrompts(t *testing.T) {
	for _, style := range []auth.PromptStyle{auth.PromptVisible, auth.PromptHidden} {
		t.Run(map[auth.PromptStyle]string{auth.PromptVisible: "visible", auth.PromptHidden: "hidden"}[style], func(t *testing.T) {
			t.Parallel()
			screen := &promptScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), input: "Ω", visible: style == auth.PromptVisible}
			conversation := NewConversation("Authentication", "", "dev", ScreenOption{Screen: screen})
			response, err := conversation.Prompt(auth.Prompt{Style: style, Text: "Actual PAM label: ", Notices: []auth.Notice{{Style: auth.NoticeInfo, Text: "Before challenge"}}})
			if err != nil || response != "Ω" || screen.error != nil || screen.finishes != 1 {
				t.Fatalf("response/style/lifecycle: err=%v screen=%v finishes=%d", err, screen.error, screen.finishes)
			}
			if !strings.Contains(screen.frame, "Actual PAM label") || !strings.Contains(screen.frame, "Before challenge") {
				t.Fatal("PAM prompt or preceding notice missing")
			}
		})
	}
}

func TestTUIConversationCancellationAndScreenErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []string{"escape", "context on first draw", "initialization"} {
		t.Run(test, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			screen := &promptScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8")}
			failure := errors.New("simulation initialization failed")
			switch test {
			case "escape":
				screen.cancel = true
			case "context on first draw":
				screen.onDraw = cancel
			case "initialization":
				screen.initFailure = failure
			}
			conversation := NewConversation("Authentication", "", "", ScreenOption{Screen: screen}, ContextOption{Context: ctx})
			response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptHidden, Text: "Challenge: "})
			if response != "" {
				t.Fatal("cancellation returned a response")
			}
			if test == "initialization" {
				if !errors.Is(err, failure) {
					t.Fatalf("init cause lost: %v", err)
				}
			} else if !errors.Is(err, auth.ErrConversationCancelled) {
				t.Fatalf("cancellation lost: %v", err)
			}
			if screen.finishes != 1 {
				t.Fatalf("screen finalized %d times", screen.finishes)
			}
		})
	}
}

func TestTUIMessagesAndPrecancelledContext(t *testing.T) {
	t.Parallel()
	screen := &promptScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8")}
	conversation := NewConversation("Authentication", "", "", ScreenFactoryOption(func() (tcell.Screen, error) { return screen, nil }))
	if err := conversation.Messages([]auth.Notice{{Style: auth.NoticeInfo, Text: "PAM stage notice"}}); err != nil || screen.finishes != 1 {
		t.Fatalf("message lifecycle err=%v finishes=%d", err, screen.finishes)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	conversation = NewConversation("Authentication", "", "", ContextOption{Context: ctx}, ScreenFactoryOption(func() (tcell.Screen, error) { t.Fatal("cancelled conversation acquired a screen"); return nil, nil }))
	if _, err := conversation.Prompt(auth.Prompt{Style: auth.PromptHidden}); !errors.Is(err, auth.ErrConversationCancelled) {
		t.Fatalf("pre-cancelled context: %v", err)
	}
}
