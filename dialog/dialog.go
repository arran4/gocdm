package dialog

import (
	"fmt"
	"github.com/arran4/gocdm/internal/dashboard"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// MapColor maps a string color name to its tcell.Color equivalent.
func MapColor(colorName string) tcell.Color {
	switch strings.ToUpper(strings.TrimSpace(colorName)) {
	case "BLACK":
		return tcell.ColorBlack
	case "RED":
		return tcell.ColorRed
	case "GREEN":
		return tcell.ColorGreen
	case "YELLOW":
		return tcell.ColorYellow
	case "BLUE":
		return tcell.ColorBlue
	case "MAGENTA":
		return tcell.ColorPurple // or tcell.ColorFuchsia
	case "CYAN":
		return tcell.ColorTeal // or tcell.ColorAqua
	case "WHITE":
		return tcell.ColorWhite
	default:
		return tcell.ColorDefault
	}
}

// ShowMenu displays a menu using tview.
// options is a slice of option names.
// details is a slice of detail strings corresponding to options (optional, can be nil).
// startIdx is the index to start numbering options.
// defaultIdx is the index of the option to pre-select.
// theme is the path to the dialogrc file.
// Returns the index of the selected option (0-based relative to options), or error.
// Options are ScreenOption and ThemeOption; later options of the same type win.
func ShowMenu(title string, options []string, details []string, startIdx int, defaultIdx int, theme string, version string, opts ...any) (int, error) {
	app, rc, ctx, err := newDialog(theme, opts)
	if err != nil {
		return -1, err
	}

	list := tview.NewList()
	list.ShowSecondaryText(false).
		SetSelectedBackgroundColor(tcell.ColorDarkBlue).
		SetSelectedTextColor(tcell.ColorWhite)
	list.SetTitle(fmt.Sprintf(" %s ", title)).
		SetTitleAlign(tview.AlignCenter)

	list.SetBorder(true)

	applyListTheme(list, rc)

	for i, opt := range options {
		// Prepend index to match dialog look
		itemText := fmt.Sprintf("%d %s", i+startIdx, tview.Escape(opt))
		list.AddItem(itemText, "", 0, nil)
	}

	if defaultIdx >= 0 && defaultIdx < len(options) {
		list.SetCurrentItem(defaultIdx)
	}

	height := min(len(options)+4, 20)
	briefing := findMenuBriefing(opts)
	dashboardOpt := findDashboard(opts)
	var frame *dashboardFrame
	content := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(list, 0, 1, true)
	welcome := tview.NewTextView().SetWordWrap(true).SetScrollable(false)
	welcome.SetBorder(true).SetTitle(" Welcome ").SetBorderPadding(0, 0, 1, 1)
	welcome.SetBackgroundColor(list.GetBackgroundColor())
	welcome.SetBorderColor(list.GetBorderColor())
	if rc != nil {
		if attr, ok := rc.Attributes["title_color"]; ok {
			welcome.SetTitleColor(MapColor(attr.Foreground))
		}
		if attr, ok := rc.Attributes["item_color"]; ok {
			welcome.SetTextColor(MapColor(attr.Foreground))
		}
	}
	visible, dismiss := false, false
	menuColumn := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).AddItem(content, height, 0, true).AddItem(nil, 0, 1, false)
	flex := tview.NewFlex().
		AddItem(nil, 0, 1, false).AddItem(menuColumn, 60, 0, true).AddItem(nil, 0, 1, false)

	applyScreenTheme(app, flex, rc)
	content.SetBackgroundColor(flex.GetBackgroundColor())

	versionView := tview.NewTextView().
		SetText(version).
		SetTextAlign(tview.AlignRight).
		SetTextColor(tcell.ColorDarkGray)
	if rc != nil {
		if attr, ok := rc.Attributes["title_color"]; ok {
			versionView.SetTextColor(MapColor(attr.Foreground))
		}
		if attr, ok := rc.Attributes["screen_color"]; ok {
			versionView.SetBackgroundColor(MapColor(attr.Background))
		}
	}

	rootFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(flex, 0, 1, true).
		AddItem(versionView, 1, 1, false)

	diagnostics := findDiagnostics(opts)
	indicator := diagnostics.indicator()
	footerRows := 1
	if indicator != nil {
		indicator.SetBackgroundColor(flex.GetBackgroundColor())
		rootFlex.AddItem(indicator, 1, 0, false)
		footerRows++
	}
	paint := app.GetBeforeDrawFunc()
	lastWidth, lastHeight := 0, 0
	lastText := ""
	app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		if paint != nil {
			paint(screen)
		}
		width, heightLimit := screen.Size()
		text := briefing.text(list.GetCurrentItem(), dismiss)
		if dashboardOpt.Enabled {
			text = ""
		}
		if width != lastWidth || heightLimit != lastHeight || text != lastText {
			lastWidth, lastHeight, lastText = width, heightLimit, text
			layout := preferredMenuLayout(width, max(0, heightLimit-footerRows), height, text)
			visible = layout.welcomeHeight > 0
			flex.ResizeItem(menuColumn, layout.width, 0)
			menuColumn.ResizeItem(content, layout.height, 0)
			content.Clear().SetDirection(tview.FlexRow)
			if visible {
				welcome.SetText(text)
				if layout.beside {
					content.SetDirection(tview.FlexColumn).
						AddItem(list, layout.menuWidth, 0, true).
						AddItem(nil, 1, 0, false).
						AddItem(welcome, 0, 1, false)
				} else {
					content.AddItem(welcome, layout.welcomeHeight, 0, false).
						AddItem(list, 0, 1, true)
				}
			} else {
				content.AddItem(list, 0, 1, true)
			}
			diagnostics.resizeIndicator(indicator, width)
		}
		return false
	})

	var surface tview.Primitive = rootFlex
	var refresh dialogRefresh
	if dashboardOpt.Enabled {
		frame = newDashboardFrame(ctx, rootFlex, list, footerRows, dashboardOpt)
		frame.extra = func() []dashboard.Panel {
			if briefing.Panels != nil {
				return briefing.Panels(list.GetCurrentItem())
			}
			if briefing.Text == nil {
				return nil
			}
			text := briefing.Text(list.GetCurrentItem())
			if text == "" {
				return nil
			}
			lines := strings.Split(text, "\n")
			w := 20
			for _, line := range lines {
				w = max(w, tview.TaggedStringWidth(tview.Escape(line))+4)
			}
			return []dashboard.Panel{{Key: "@welcome", Title: "Welcome", Lines: lines, Width: w, Height: len(lines) + 2}}
		}
		surface, refresh = frame, frame.refresh()
	}
	menuPages := tview.NewPages().AddPage("menu", surface, true, true)

	var selectedIdx = -1
	var selectionError error

	list.SetSelectedFunc(func(index int, mainText string, secondaryText string, shortcut rune) {
		selectedIdx = index
		if frame != nil {
			if dashboardOpt.Result != nil {
				dashboardOpt.Result.Shown = frame.shown
			}
			if briefing.Result != nil {
				fields := map[string]bool{}
				for _, field := range []string{"greeting", "session", "motd"} {
					if frame.shown["@"+field] {
						fields[field] = true
					}
				}
				if len(fields) > 0 || frame.shown["@welcome"] {
					*briefing.Result = MenuBriefingResult{Shown: true, Displayed: fields}
				}
			}
		} else if briefing.Result != nil && visible {
			*briefing.Result = MenuBriefingResult{Shown: true, DismissMOTD: dismiss}
		}
		app.Stop()
	})

	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			selectionError = fmt.Errorf("cancelled")
			app.Stop()
			return nil
		}
		if visible && briefing.CanDismissMOTD && (event.Rune() == 'h' || event.Rune() == 'H') {
			dismiss = !dismiss
			return nil
		}
		if event.Rune() == '?' {
			idx := list.GetCurrentItem()
			if details != nil && idx >= 0 && idx < len(details) {
				detailText := details[idx]
				modal := tview.NewModal().
					SetText(tview.Escape(detailText)).
					AddButtons([]string{"OK"}).
					SetDoneFunc(func(buttonIndex int, buttonLabel string) {
						menuPages.RemovePage("details")
						app.SetFocus(list)
					})
				menuPages.AddPage("details", modal, true, true)
				app.SetFocus(modal)
				return nil
			}
		}
		return event
	})

	err = runDialog(app, diagnostics.bind(app, menuPages, rc), ctx, refresh)

	if err != nil {
		return -1, err
	}

	if selectionError != nil {
		return -1, selectionError
	}

	if selectedIdx == -1 {
		return -1, fmt.Errorf("cancelled")
	}

	return selectedIdx, nil
}

func applyListTheme(list *tview.List, rc *DialogRC) {
	if rc == nil {
		return
	}
	if attr, ok := rc.Attributes["item_selected_color"]; ok {
		list.SetSelectedBackgroundColor(MapColor(attr.Background))
		list.SetSelectedTextColor(MapColor(attr.Foreground))
	}
	if attr, ok := rc.Attributes["item_color"]; ok {
		list.SetMainTextColor(MapColor(attr.Foreground))
	}
	if attr, ok := rc.Attributes["title_color"]; ok {
		list.SetTitleColor(MapColor(attr.Foreground))
	}
	if attr, ok := rc.Attributes["menubox_border_color"]; ok {
		list.SetBorderColor(MapColor(attr.Foreground))
	} else if attr, ok := rc.Attributes["border_color"]; ok {
		list.SetBorderColor(MapColor(attr.Foreground))
	}
	if attr, ok := rc.Attributes["menubox_color"]; ok {
		list.SetBackgroundColor(MapColor(attr.Background))
	} else if attr, ok := rc.Attributes["dialog_color"]; ok {
		list.SetBackgroundColor(MapColor(attr.Background))
	}
}

func applyScreenTheme(app *tview.Application, flex *tview.Flex, rc *DialogRC) {
	if rc == nil {
		return
	}
	if attr, ok := rc.Attributes["screen_color"]; ok {
		flex.SetBackgroundColor(MapColor(attr.Background))
		app.SetBeforeDrawFunc(func(s tcell.Screen) bool {
			s.Fill(' ', tcell.StyleDefault.Background(MapColor(attr.Background)))
			return false
		})
	}
}
