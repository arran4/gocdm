package dialog

import (
	"github.com/arran4/gocdm/internal/dashboard"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// ShowLoginBriefing is a post-authentication dialog, not a PAM conversation.
// Dismissal only applies to this optional MOTD and is committed by the caller
// after Continue. Cancel must not start the selected session.
func ShowLoginBriefing(lines []string, canDismiss bool, opts ...any) (bool, error) {
	opt := findDashboard(opts)
	if len(lines) == 0 && (!opt.Enabled || len(opt.Panels) == 0) {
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
	var surface tview.Primitive = root
	var refresh dialogRefresh
	if opt.Enabled {
		column := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(nil, 0, 1, false).AddItem(panel, 8, 0, true).AddItem(nil, 0, 1, false)
		root = tview.NewFlex().AddItem(nil, 0, 1, false).AddItem(column, 60, 0, true).AddItem(nil, 0, 1, false)
		root.SetBackgroundColor(form.GetBackgroundColor())
		frame := newDashboardFrame(ctx, root, panel, 0, opt)
		surface, refresh = frame, frame.refresh()
		paint := app.GetBeforeDrawFunc()
		app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
			if paint != nil && paint(screen) {
				return true
			}
			w, h := screen.Size()
			pw, ph := min(60, w), min(h, max(8, controls+5))
			root.ResizeItem(column, pw, 0)
			column.ResizeItem(panel, ph, 0)
			central := dashboard.Rect{X: (w - pw) / 2, Y: (h - ph) / 2, W: pw, H: ph}
			_, unused := dashboard.Pack(dashboard.Rect{W: w, H: h}, central, measuredPanels(opt.Panels), opt.Mode)
			content := append([]string(nil), lines...)
			for _, p := range unused {
				content = append(content, p.Title+"\n"+p.Text())
			}
			if len(content) == 0 {
				content = append(content, "Remaining dashboard modules")
			}
			if text := strings.Join(content, "\n\n"); text != body.GetText(false) {
				body.SetText(text)
			}
			return false
		})
	}
	if err := runDialog(app, surface, ctx, refresh); err != nil {
		return false, err
	}
	if !continued {
		return false, ErrCancelled
	}
	return dismiss != nil && dismiss.IsChecked(), nil
}
