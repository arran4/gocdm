package dialog

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/arran4/gocdm/auth"
	"github.com/gdamore/tcell/v2"
)

// Input advances with actual draws, so echo assertions observe an entered value
// before submitting it. Simulation screens never touch a real terminal.
type promptScreen struct {
	tcell.SimulationScreen
	stage, finishes      int
	syncs, beforeRefresh int
	refresh              bool
	input                string
	visible              bool
	cancel               bool
	onDraw               func()
	initFailure, error   error
	frame                string
}

func (screen *promptScreen) Init() error {
	if screen.initFailure != nil {
		return screen.initFailure
	}
	return screen.SimulationScreen.Init()
}
func (screen *promptScreen) Sync() { screen.syncs++; screen.SimulationScreen.Sync() }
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
		if screen.refresh {
			screen.beforeRefresh = screen.syncs
			queue(tcell.KeyCtrlL, 0)
		} else {
			queue(tcell.KeyEnter, 0)
		}
		return
	}
	if screen.stage == 2 && screen.refresh {
		screen.stage++
		if screen.syncs <= screen.beforeRefresh {
			screen.error = errors.New("Ctrl+L did not request a full terminal sync")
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

//go:embed testdata/pam-prompt.txt
var longPAMPrompt string

//go:embed testdata/pam-notice.txt
var longPAMNotice string

type conversationScreen struct {
	tcell.SimulationScreen
	width, height int
	actions       []func([]string, *conversationScreen)
}

func (screen *conversationScreen) Init() error {
	if err := screen.SimulationScreen.Init(); err != nil {
		return err
	}
	screen.SetSize(screen.width, screen.height)
	return nil
}

func (screen *conversationScreen) Show() {
	screen.SimulationScreen.Show()
	if len(screen.actions) == 0 {
		return
	}
	action := screen.actions[0]
	screen.actions = screen.actions[1:]
	cells, width, height := screen.GetContents()
	rows := make([]string, height)
	for y := range rows {
		var row strings.Builder
		for _, cell := range cells[y*width : (y+1)*width] {
			row.WriteString(string(cell.Runes))
		}
		rows[y] = row.String()
	}
	action(rows, screen)
}

func (screen *conversationScreen) key(t *testing.T, key tcell.Key, r rune) {
	t.Helper()
	if err := screen.PostEvent(tcell.NewEventKey(key, r, tcell.ModNone)); err != nil {
		t.Error(err)
	}
}

func findConversationRow(rows []string, text string) int {
	for row, line := range rows {
		if strings.Contains(line, text) {
			return row
		}
	}
	return -1
}

func TestConversationRenderedLayout(t *testing.T) {
	for _, size := range []struct{ width, height int }{{20, 8}, {80, 24}, {480, 135}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			t.Parallel()
			screen := &conversationScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: size.width, height: size.height}
			screen.actions = []func([]string, *conversationScreen){
				func(rows []string, screen *conversationScreen) {
					prompt := findConversationRow(rows, "Token [OTP]:")
					notice := findConversationRow(rows, "Try again")
					cancel := findConversationRow(rows, "Cancel")
					x, y, focused := screen.GetCursor()
					button := "Continue"
					if size.width < 25 {
						button = "OK"
					}
					if prompt < 0 || notice != prompt-1 || !focused || y != prompt+1 ||
						cancel <= y || cancel > y+2 || findConversationRow(rows, button) != cancel {
						t.Errorf("prompt=%d notice=%d cursor=(%d,%d,%t) buttons=%d", prompt, notice, x, y, focused, cancel)
					}
					if delta := prompt - size.height/2; delta < -3 || delta > 1 || x < (size.width-conversationWidth(size.width))/2 || x > size.width/2 {
						t.Errorf("prompt and field are not centered: prompt=%d cursor=(%d,%d)", prompt, x, y)
					}
					screen.key(t, tcell.KeyRune, '!')
				},
				func(rows []string, screen *conversationScreen) {
					_, field, _ := screen.GetCursor()
					if strings.Contains(rows[field], "!") || !strings.Contains(rows[field], "*") {
						t.Error("hidden response was not masked")
					}
					screen.key(t, tcell.KeyEnter, 0)
				},
			}
			conversation := NewConversation("Login", "", "dev", ScreenOption{Screen: screen})
			response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptHidden, Text: "Token [OTP]:",
				Notices: []auth.Notice{{Style: auth.NoticeError, Text: "Try again"}}})
			if err != nil || response != "!" {
				t.Fatalf("focused input did not receive the response: %v", err)
			}
		})
	}
}

func TestConversationWrapsAndPreservesResponseOnResize(t *testing.T) {
	t.Parallel()
	screen := &conversationScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 80, height: 24}
	screen.actions = []func([]string, *conversationScreen){
		func(rows []string, screen *conversationScreen) {
			first := findConversationRow(rows, "Qualifying students")
			second := findConversationRow(rows, "Campus défi")
			last := findConversationRow(rows, "Verification code:")
			if first < 0 || second <= first+1 || last != second+1 {
				t.Errorf("multiline Unicode prompt did not wrap: first=%d second=%d last=%d", first, second, last)
			}
			screen.key(t, tcell.KeyRune, 'Ω')
		},
		func(_ []string, screen *conversationScreen) {
			screen.SetSize(24, 10)
			if err := screen.PostEvent(tcell.NewEventResize(24, 10)); err != nil {
				t.Error(err)
			}
		},
		func(rows []string, screen *conversationScreen) {
			last := findConversationRow(rows, "Verification code:")
			_, field, focused := screen.GetCursor()
			if last < 0 || !focused || field != last+1 || !strings.Contains(rows[field], "Ω") || findConversationRow(rows, "Cancel") <= field {
				t.Errorf("resized prompt lost focus, text or controls: prompt=%d field=%d focused=%t", last, field, focused)
			}
			screen.key(t, tcell.KeyEnter, 0)
		},
	}
	conversation := NewConversation("Login", "", "", ScreenOption{Screen: screen})
	response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptVisible, Text: strings.TrimSpace(longPAMPrompt)})
	if err != nil || response != "Ω" {
		t.Fatalf("resize interrupted response: %v", err)
	}
}

func TestConversationNoticeAcknowledgementCanScroll(t *testing.T) {
	t.Parallel()
	screen := &conversationScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 80, height: 14}
	screen.actions = []func([]string, *conversationScreen){
		func(rows []string, screen *conversationScreen) {
			if title, button := findConversationRow(rows, "PgUp/PgDn"), findConversationRow(rows, "Continue"); title < 0 || button-title > 13 || findConversationRow(rows, "First notice") < 0 {
				t.Errorf("notice is not compact and scrollable: title=%d button=%d", title, button)
			}
			screen.key(t, tcell.KeyPgDn, 0)
		},
		func(rows []string, screen *conversationScreen) {
			if findConversationRow(rows, "Last notice") < 0 {
				t.Error("Page Down did not reveal the end of the notice")
			}
			screen.key(t, tcell.KeyTab, 0)
		},
		func(_ []string, screen *conversationScreen) { screen.key(t, tcell.KeyEnter, 0) },
	}
	conversation := NewConversation("Login", "", "", ScreenOption{Screen: screen})
	err := conversation.Messages([]auth.Notice{{Style: auth.NoticeInfo, Text: longPAMNotice}})
	if !errors.Is(err, auth.ErrConversationCancelled) {
		t.Fatalf("Cancel did not dismiss acknowledgement: %v", err)
	}
}

func TestConversationDiagnosticsAcknowledgementAndF2(t *testing.T) {
	t.Parallel()
	diagnostics := &Diagnostics{
		Summary:      "[!] 1 warning · F2: Diagnostics",
		Report:       "Verified terminal and advisory finding",
		ShortSummary: "[!] 1 · F2",
		Acknowledge:  true,
	}
	first := &conversationScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 80, height: 24}
	second := &conversationScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 22, height: 12}
	first.actions = []func([]string, *conversationScreen){
		func(rows []string, screen *conversationScreen) {
			if findConversationRow(rows, "advisory finding") < 0 || findConversationRow(rows, "First challenge:") >= 0 {
				t.Error("the initial warning did not get its own acknowledgement")
			}
			screen.key(t, tcell.KeyEnter, 0)
		},
		func(rows []string, screen *conversationScreen) {
			if findConversationRow(rows, "First challenge:") < 0 || findConversationRow(rows, "[!] 1 warning") < 0 {
				t.Error("the initial prompt or persistent indicator was missing")
			}
			screen.key(t, tcell.KeyRune, '!')
		},
		func(_ []string, screen *conversationScreen) { screen.key(t, tcell.KeyRune, '?') },
		func(rows []string, screen *conversationScreen) {
			_, line, focused := screen.GetCursor()
			if !focused || !strings.Contains(rows[line], "**") || strings.ContainsAny(rows[line], "!?") {
				t.Error("printable punctuation did not enter the masked field")
			}
			screen.key(t, tcell.KeyF2, 0)
		},
		func(rows []string, screen *conversationScreen) {
			if findConversationRow(rows, "advisory finding") < 0 || findConversationRow(rows, "**") >= 0 {
				t.Error("diagnostics failed to cover the active response")
			}
			screen.key(t, tcell.KeyEscape, 0)
		},
		func(rows []string, screen *conversationScreen) {
			_, line, focused := screen.GetCursor()
			if !focused || findConversationRow(rows, "First challenge:") != line-1 || !strings.Contains(rows[line], "**") {
				t.Error("returning from diagnostics lost focus, masking or entered text")
			}
			screen.key(t, tcell.KeyEnter, 0)
		},
	}
	second.actions = []func([]string, *conversationScreen){
		func(rows []string, screen *conversationScreen) {
			if findConversationRow(rows, "Second challenge:") < 0 || findConversationRow(rows, "advisory finding") >= 0 ||
				findConversationRow(rows, "[!] 1 · F2") < 0 {
				t.Error("a subsequent PAM prompt requested the same acknowledgement")
			}
			screen.key(t, tcell.KeyRune, 'x')
		},
		func(_ []string, screen *conversationScreen) { screen.key(t, tcell.KeyEnter, 0) },
	}
	screens := []tcell.Screen{first, second}
	factory := ScreenFactoryOption(func() (tcell.Screen, error) {
		if len(screens) == 0 {
			return nil, errors.New("extra conversation screen")
		}
		screen := screens[0]
		screens = screens[1:]
		return screen, nil
	})
	conversation := NewConversation("Login", "", "", factory, DiagnosticsOption{Diagnostics: diagnostics})
	if response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptHidden, Text: "First challenge:"}); err != nil || response != "!?" {
		t.Fatalf("first response was not preserved: %v", err)
	}
	if response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptHidden, Text: "Second challenge:"}); err != nil || response != "x" {
		t.Fatalf("second response was not independent: %v", err)
	}
}

func TestSessionMenuDiagnosticsFromDetails(t *testing.T) {
	t.Parallel()
	screen := &conversationScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 30, height: 14}
	steps := []struct {
		visible string
		key     tcell.Key
		rune    rune
	}{
		{"IceWM", tcell.KeyRune, '?'},
		{"Selected", tcell.KeyF2, 0},
		{"Verified terminal", tcell.KeyF2, 0},
		{"Selected", tcell.KeyEnter, 0},
		{"IceWM", tcell.KeyEnter, 0},
	}
	for _, step := range steps {
		screen.actions = append(screen.actions, func(rows []string, screen *conversationScreen) {
			if findConversationRow(rows, step.visible) < 0 {
				t.Errorf("expected %q on the active screen: %q", step.visible, rows)
			}
			screen.key(t, step.key, step.rune)
		})
	}
	idx, err := ShowMenu("Session", []string{"IceWM"}, []string{"Selected X11 session"}, 1, 0, "", "",
		ScreenOption{Screen: screen},
		DiagnosticsOption{Diagnostics: &Diagnostics{Report: "Verified terminal", Summary: "F2: Diagnostics"}},
	)
	if err != nil || idx != 0 {
		t.Fatalf("menu selection after closing reports: index=%d error=%v", idx, err)
	}
}

func TestCtrlLRefreshKeepsMaskedPromptResponse(t *testing.T) {
	screen := &promptScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), input: "Ω", refresh: true}
	conversation := NewConversation("Login", "", "dev", ScreenOption{Screen: screen}, LoginStatusOption{Fields: "none"})
	response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptHidden, Text: "Password:"})
	if err != nil || response != "Ω" || screen.error != nil || screen.syncs <= screen.beforeRefresh {
		t.Fatalf("redraw lost state: accepted=%t syncs=%d error=%v screen=%v", response == "Ω", screen.syncs, err, screen.error)
	}
}

func TestNoticeOnlyWelcomeUsesSpaceWithoutHidingButtons(t *testing.T) {
	screen := &conversationScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 80, height: 25}
	screen.actions = []func([]string, *conversationScreen){func(rows []string, screen *conversationScreen) {
		message, buttons := findConversationRow(rows, "Previous login"), findConversationRow(rows, "Continue")
		if message < 0 || buttons-message < 6 || findConversationRow(rows, "Cancel") != buttons {
			t.Errorf("welcome panel too small or missing controls: notice=%d buttons=%d", message, buttons)
		}
		screen.key(t, tcell.KeyEnter, 0)
	}}
	if err := NewConversation("Login", "", "dev", ScreenOption{Screen: screen}, LoginStatusOption{Fields: "none"}).Messages([]auth.Notice{{Style: auth.NoticeInfo, Text: "Previous login"}}); err != nil {
		t.Fatal(err)
	}
}
