package dialog

import (
	"errors"
	"fmt"
	"strings"

	"github.com/arran4/gocdm/auth"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Conversation creates one synchronous dialog for each PAM prompt or message
// batch. PAM runs outside tview's event loop; no authentication worker or response
// queue can remain blocked after a screen closes. Options are those of ShowMenu;
// use ScreenFactoryOption to provide a fresh simulation screen per request.
type Conversation struct {
	title, theme, version string
	options               []any
}

func NewConversation(title, theme, version string, opts ...any) *Conversation {
	return &Conversation{title: title, theme: theme, version: version, options: append([]any(nil), opts...)}
}

func (conversation *Conversation) Prompt(prompt auth.Prompt) (string, error) {
	return conversation.show(&prompt, prompt.Notices)
}

func (conversation *Conversation) Messages(notices []auth.Notice) error {
	if len(notices) == 0 {
		return nil
	}
	_, err := conversation.show(nil, notices)
	return err
}

func (conversation *Conversation) show(prompt *auth.Prompt, notices []auth.Notice) (string, error) {
	app, theme, ctx, err := newDialog(conversation.theme, conversation.options)
	if err != nil {
		if errors.Is(err, ErrCancelled) {
			return "", errors.Join(auth.ErrConversationCancelled, err)
		}
		return "", err
	}
	defer app.Stop()
	var response string
	result := auth.ErrConversationCancelled
	messageText := conversationText(prompt, notices)
	message := tview.NewTextView().SetText(messageText).SetDynamicColors(true).SetWordWrap(true)
	form := tview.NewForm().SetItemPadding(0).SetButtonsAlign(tview.AlignCenter)
	form.SetBorderPadding(0, 0, 0, 0)
	var field *tview.InputField
	if prompt != nil {
		if prompt.Style != auth.PromptHidden && prompt.Style != auth.PromptVisible {
			return "", fmt.Errorf("unsupported PAM prompt style %d", prompt.Style)
		}
		field = tview.NewInputField().SetFieldWidth(0)
		if prompt.Style == auth.PromptHidden {
			field.SetMaskCharacter('*')
		}
		form.AddFormItem(field)
	}
	finish := func() {
		if field != nil {
			response = field.GetText()
			field.SetText("")
		}
		result = nil
		app.Stop()
	}
	cancel := func() {
		if field != nil {
			field.SetText("")
		}
		response = ""
		result = auth.ErrConversationCancelled
		app.Stop()
	}
	form.AddButton("Continue", finish).AddButton("Cancel", cancel)
	if field != nil {
		field.SetDoneFunc(func(key tcell.Key) {
			if key == tcell.KeyEnter {
				finish()
			}
		})
	}
	scrollMessage := message.InputHandler()
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyCtrlC {
			cancel()
			return nil
		}
		switch event.Key() {
		case tcell.KeyPgUp, tcell.KeyPgDn:
			scrollMessage(event, nil)
			return nil
		}
		return event
	})
	diagnostics := findDiagnostics(conversation.options)
	var control tview.Primitive
	root := conversationLayout(app, theme, conversation.title, conversation.version, message, form, messageText, prompt != nil, diagnostics, func(p tview.Primitive) { control = p })
	var surface tview.Primitive = root
	var refresh dialogRefresh
	if opt := findDashboard(conversation.options); opt.Enabled {
		frame := newDashboardFrame(ctx, root, control, 1, opt)
		surface, refresh = frame, frame.refresh()
	} else {
		refresh = addLoginStatus(ctx, app, root, conversation.options)
	}
	if err := runDialog(app, diagnostics.bind(app, surface, theme), ctx, refresh); err != nil {
		if field != nil {
			field.SetText("")
		}
		if errors.Is(err, ErrCancelled) {
			return "", errors.Join(auth.ErrConversationCancelled, err)
		}
		return "", err
	}
	return response, result
}

// Keep notices in PAM order and style errors independently of the prompt.
// Escape PAM text before enabling colors so bracketed text stays literal.
func conversationText(prompt *auth.Prompt, notices []auth.Notice) string {
	var lines []string
	for _, notice := range notices {
		if text := strings.TrimRight(notice.Text, "\r\n"); strings.TrimSpace(text) != "" {
			text = tview.Escape(text)
			if notice.Style == auth.NoticeError {
				text = "[red::b]" + text + "[-::-]"
			}
			lines = append(lines, text)
		}
	}
	if prompt != nil {
		lines = append(lines, tview.Escape(prompt.Text))
	}
	return strings.Join(lines, "\n")
}

func conversationLayout(app *tview.Application, theme *DialogRC, title, version string, message *tview.TextView, form *tview.Form, text string, hasPrompt bool, diagnostics *Diagnostics, observe ...func(tview.Primitive)) *tview.Flex {
	panel := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(message, 1, 0, false).
		AddItem(form, 1, 0, true)
	panel.Box = tview.NewBox()
	indicator := diagnostics.indicator()
	if indicator != nil {
		panel.AddItem(indicator, 1, 0, false)
	}
	panel.SetBorder(true).SetTitle(" " + tview.Escape(title) + " ")
	if len(observe) > 0 {
		observe[0](panel)
	}
	center := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).AddItem(panel, 1, 0, true).AddItem(nil, 0, 1, false)
	row := tview.NewFlex().
		AddItem(nil, 0, 1, false).AddItem(center, 1, 0, true).AddItem(nil, 0, 1, false)
	versionView := tview.NewTextView().SetText(version).SetTextAlign(tview.AlignRight).SetTextColor(tcell.ColorDarkGray)
	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(row, 0, 1, true).AddItem(versionView, 1, 0, false)
	applyLoginTheme(app, form, root, message, versionView, theme)
	panel.SetBorderColor(form.GetBorderColor())
	if theme != nil {
		if attribute, ok := theme.Attributes["title_color"]; ok {
			panel.SetTitleColor(MapColor(attribute.Foreground))
		}
	}
	panel.SetBackgroundColor(form.GetBackgroundColor())
	message.SetBackgroundColor(form.GetBackgroundColor())
	versionView.SetBackgroundColor(root.GetBackgroundColor())
	if indicator != nil {
		indicator.SetBackgroundColor(form.GetBackgroundColor())
	}

	if hasPrompt {
		// The end of the conversation contains the question; earlier notices
		// remain available via Page Up without taking focus from the field.
		message.ScrollToEnd()
	}
	paint := app.GetBeforeDrawFunc()
	lastWidth, lastHeight := 0, 0
	app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		if paint != nil {
			paint(screen)
		}
		width, height := screen.Size()
		if width == lastWidth && height == lastHeight {
			return false
		}
		lastWidth, lastHeight = width, height
		panelWidth := conversationWidth(width)
		padding := 1
		if panelWidth < 25 {
			padding = 0
		}
		panel.SetBorderPadding(0, 0, padding, padding)
		contentWidth := max(1, panelWidth-2-2*padding)
		diagnostics.resizeIndicator(indicator, contentWidth)
		continueLabel := "Continue"
		if contentWidth < 23 {
			continueLabel = "OK"
		}
		form.GetButton(0).SetLabel(continueLabel)
		controls := 2 // space above the buttons and the button row
		if hasPrompt {
			controls++
		}
		if contentWidth <= tview.TaggedStringWidth(continueLabel)+4+1+tview.TaggedStringWidth("Cancel")+4 {
			controls-- // tview omits the spacer when the buttons fill the row.
		}
		lines := len(tview.WordWrap(text, contentWidth))
		if text == "" {
			lines = 0
		}
		indicatorHeight := 0
		if indicator != nil {
			indicatorHeight = 1
		}
		statusRows := 0
		if height >= 20 && width >= 28 {
			statusRows = 1 // reserve room for the optional machine-status line
		}
		available := max(0, height-3-statusRows-controls-indicatorHeight)
		messageHeight := min(lines, 12, available)
		if !hasPrompt {
			messageHeight = max(messageHeight, min(7, available))
		}
		if messageHeight < lines {
			panel.SetTitle(" PgUp/PgDn ")
		} else {
			panel.SetTitle(" " + tview.Escape(title) + " ")
		}
		row.ResizeItem(center, panelWidth, 0)
		center.ResizeItem(panel, messageHeight+controls+indicatorHeight+2, 0)
		panel.ResizeItem(message, messageHeight, 0)
		panel.ResizeItem(form, controls, 0)
		return false
	})
	return root
}

func conversationWidth(terminalWidth int) int {
	return min(terminalWidth, min(78, max(56, terminalWidth*3/4)))
}
