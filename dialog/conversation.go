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
	var text strings.Builder
	for _, notice := range notices {
		if strings.TrimSpace(notice.Text) != "" {
			text.WriteString(notice.Text)
			if !strings.HasSuffix(notice.Text, "\n") {
				text.WriteByte('\n')
			}
		}
	}
	if prompt != nil {
		text.WriteString(prompt.Text)
	}
	message := tview.NewTextView().SetText(text.String()).SetDynamicColors(false).SetWrap(true)
	message.SetBorder(true).SetTitle(" " + tview.Escape(conversation.title) + " ")
	form := tview.NewForm()
	var field *tview.InputField
	if prompt != nil {
		if prompt.Style != auth.PromptHidden && prompt.Style != auth.PromptVisible {
			return "", fmt.Errorf("unsupported PAM prompt style %d", prompt.Style)
		}
		field = tview.NewInputField().SetLabel("Response: ").SetFieldWidth(0)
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
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyCtrlC {
			cancel()
			return nil
		}
		return event
	})
	version := tview.NewTextView().SetText(conversation.version).SetTextAlign(tview.AlignRight).SetTextColor(tcell.ColorDarkGray)
	root := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(message, 0, 1, false).AddItem(form, 5, 0, true).AddItem(version, 1, 0, false)
	applyScreenTheme(app, root, theme)
	if theme != nil {
		if attribute, ok := theme.Attributes["item_color"]; ok {
			form.SetFieldTextColor(MapColor(attribute.Foreground))
			form.SetLabelColor(MapColor(attribute.Foreground))
		}
	}
	if err := runDialog(app, root, ctx); err != nil {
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
