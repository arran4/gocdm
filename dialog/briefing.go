package dialog

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// ShowLoginBriefing is a post-authentication dialog, not a PAM conversation.
// Dismissal only applies to this optional MOTD and is committed by the caller
// after Continue. Cancel must not start the selected session.
func ShowLoginBriefing(lines []string, canDismiss bool, opts ...any) (bool, error) {
	if len(lines) == 0 {
		return false, nil
	}
	app, theme, ctx, err := newDialog("", opts)
	if err != nil {
		return false, err
	}
	body := tview.NewTextView().SetText(strings.Join(lines, "\n\n")).SetWordWrap(true).SetScrollable(true)
	form := tview.NewForm().SetItemPadding(0).SetButtonsAlign(tview.AlignCenter)
	continued := false
	var dismiss *tview.Checkbox
	if canDismiss {
		dismiss = tview.NewCheckbox().SetLabel("Hide MOTD until it changes")
		form.AddFormItem(dismiss)
	}
	form.AddButton("Continue", func() { continued = true; app.Stop() })
	form.AddButton("Cancel", app.Stop)
	// Start on Continue, not on the optional acknowledgement selector.
	if canDismiss {
		form.SetFocus(1)
	}
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEscape, tcell.KeyCtrlC:
			app.Stop()
			return nil
		case tcell.KeyPgUp, tcell.KeyPgDn:
			body.InputHandler()(event, nil)
			return nil
		}
		return event
	})
	controls := 2
	if canDismiss {
		controls++
	}
	panel := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(body, 0, 1, false).AddItem(form, controls, 0, true)
	panel.SetBorder(true).SetTitle(" Welcome · PgUp/PgDn to scroll ").SetBorderPadding(1, 0, 1, 1)
	root := tview.NewFlex().AddItem(nil, 1, 0, false).AddItem(panel, 0, 1, true).AddItem(nil, 1, 0, false)
	version := tview.NewTextView()
	applyLoginTheme(app, form, root, body, version, theme)
	panel.SetBackgroundColor(form.GetBackgroundColor())
	body.SetBackgroundColor(form.GetBackgroundColor())
	if err := runDialog(app, root, ctx); err != nil {
		return false, err
	}
	if !continued {
		return false, ErrCancelled
	}
	return dismiss != nil && dismiss.IsChecked(), nil
}
