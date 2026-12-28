package dialog

import (
	"github.com/arran4/gocdm/internal/dashboard"
	"strings"

	"github.com/rivo/tview"
)

// MenuBriefingOption adds optional authenticated briefing text to a menu.
// A receipt is emitted only when the combined view is visible at selection.
type MenuBriefingOption struct {
	Text           func(index int) string
	Panels         func(index int) []dashboard.Panel
	CanDismissMOTD bool
	Result         *MenuBriefingResult
}

type MenuBriefingResult struct {
	Shown       bool
	Displayed   map[string]bool
	DismissMOTD bool
}

func findMenuBriefing(opts []any) MenuBriefingOption {
	var result MenuBriefingOption
	for _, opt := range opts {
		if value, ok := opt.(MenuBriefingOption); ok {
			result = value
		}
	}
	if result.Result != nil {
		*result.Result = MenuBriefingResult{}
	}
	return result
}

func (b MenuBriefingOption) text(index int, dismiss bool) string {
	if b.Text == nil {
		return ""
	}
	text := b.Text(index)
	if text != "" && b.CanDismissMOTD {
		mark := " "
		if dismiss {
			mark = "x"
		}
		text += "\n\n[" + mark + "] Hide MOTD until it changes (H)"
	}
	return text
}

type menuLayout struct {
	width, height, menuWidth, welcomeHeight int
	beside                                  bool
}

func preferredMenuLayout(width, available, menuHeight int, text string) menuLayout {
	layout := menuLayout{width: min(60, width), height: min(menuHeight, available)}
	if text == "" || width < 40 {
		return layout
	}
	// Measure each line, including deliberate paragraph spacing. Never claim
	// an inline acknowledgement for text which cannot fit on screen.
	rows := func(w int) int {
		total := 2 // border
		for _, line := range strings.Split(strings.ReplaceAll(text, "\t", strings.Repeat(" ", tview.TabSize)), "\n") {
			total += max(1, len(tview.WordWrap(tview.Escape(line), max(1, w-4))))
		}
		return total
	}
	if width >= 100 {
		combined := min(width-2, 120)
		left := min(60, combined/2)
		welcome := rows(combined - left - 1)
		if max(menuHeight, welcome) <= available {
			return menuLayout{width: combined, height: max(menuHeight, welcome), menuWidth: left, welcomeHeight: welcome, beside: true}
		}
	}
	welcome := rows(layout.width)
	if menuHeight+welcome <= available {
		layout.height = menuHeight + welcome
		layout.welcomeHeight = welcome
	}
	return layout
}
