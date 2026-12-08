package dialog

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Diagnostics belongs to one login flow. The report can be updated between
// prompts while any acknowledgement remains in effect.
type Diagnostics struct {
	Summary      string
	ShortSummary string
	Report       string
	Acknowledge  bool
	acknowledged bool
}

// DiagnosticsOption attaches an invocation-local report to a PAM prompt or menu.
type DiagnosticsOption struct{ Diagnostics *Diagnostics }

func findDiagnostics(options []any) *Diagnostics {
	var diagnostics *Diagnostics
	for _, option := range options {
		if value, ok := option.(DiagnosticsOption); ok {
			diagnostics = value.Diagnostics
		}
	}
	return diagnostics
}

func (diagnostics *Diagnostics) indicator() *tview.TextView {
	if diagnostics == nil {
		return nil
	}
	return tview.NewTextView().SetText(diagnostics.Summary).SetTextAlign(tview.AlignCenter)
}

func (diagnostics *Diagnostics) resizeIndicator(indicator *tview.TextView, width int) {
	if indicator == nil {
		return
	}
	text := diagnostics.Summary
	if diagnostics.ShortSummary != "" && width < tview.TaggedStringWidth(tview.Escape(text)) {
		text = diagnostics.ShortSummary
	}
	indicator.SetText(text)
}

// ShowDiagnostics presents findings for a completed validation stage.
func ShowDiagnostics(text string, opts ...any) error {
	app, theme, ctx, err := newDialog("", opts)
	if err != nil {
		return err
	}
	view, _ := diagnosticView(text, theme)
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEnter, tcell.KeyEscape, tcell.KeyF2, tcell.KeyCtrlC:
			app.Stop()
			return nil
		}
		return event
	})
	return runDialog(app, view, ctx)
}

func diagnosticView(text string, theme *DialogRC) (*tview.Flex, *tview.TextView) {
	report := tview.NewTextView().
		SetText(tview.Escape(text)).
		SetDynamicColors(true).
		SetWordWrap(true)
	report.SetBorder(true).SetTitle(" Diagnostics · Up/Down or PgUp/PgDn ")
	if theme != nil {
		if color, ok := theme.Attributes["item_color"]; ok {
			report.SetTextColor(MapColor(color.Foreground))
		}
		if color, ok := theme.Attributes["dialog_color"]; ok {
			report.SetBackgroundColor(MapColor(color.Background))
		}
	}
	back := tview.NewTextView().SetText("Enter / Esc / F2: return").SetTextAlign(tview.AlignCenter)
	view := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(report, 0, 1, true).
		AddItem(back, 1, 0, false)

	return view, report
}

func (diagnostics *Diagnostics) bind(app *tview.Application, root tview.Primitive, theme *DialogRC) tview.Primitive {
	if diagnostics == nil {
		return root
	}
	view, report := diagnosticView(diagnostics.Report, theme)

	const loginPage, reportPage = "login", "diagnostics"
	pages := tview.NewPages().AddPage(loginPage, root, true, true).AddPage(reportPage, view, true, false)
	var previousFocus tview.Primitive
	open := func() {
		previousFocus = app.GetFocus()
		report.ScrollToBeginning()
		pages.SwitchToPage(reportPage)
		app.SetFocus(report)
	}
	closeReport := func() {
		diagnostics.acknowledged = true
		pages.SwitchToPage(loginPage)
		if previousFocus != nil {
			app.SetFocus(previousFocus)
		} else {
			app.SetFocus(root)
		}
	}
	previousCapture := app.GetInputCapture()
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		page, _ := pages.GetFrontPage()
		if page == reportPage {
			switch event.Key() {
			case tcell.KeyEnter, tcell.KeyEscape, tcell.KeyF2:
				closeReport()
				return nil
			case tcell.KeyCtrlC:
				if previousCapture != nil {
					return previousCapture(event)
				}
				app.Stop()
				return nil
			}
			return event
		}
		if event.Key() == tcell.KeyF2 {
			open()
			return nil
		}
		if previousCapture != nil {
			return previousCapture(event)
		}
		return event
	})
	if diagnostics.Acknowledge && !diagnostics.acknowledged {
		open()
	}
	return pages
}
