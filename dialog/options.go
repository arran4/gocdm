package dialog

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// ScreenOption supplies an invocation-owned screen, including simulation screens.
type ScreenOption struct{ Screen tcell.Screen }

// ThemeOption supplies an already parsed theme instead of opening a theme path.
// A nil theme explicitly selects the built-in appearance.
type ThemeOption struct{ Theme *DialogRC }

func newDialog(theme string, opts []any) (*tview.Application, *DialogRC, error) {
	var screen tcell.Screen
	var rc *DialogRC
	themeSupplied := false
	for _, raw := range opts {
		switch opt := raw.(type) {
		case ScreenOption:
			screen = opt.Screen
		case ThemeOption:
			rc, themeSupplied = opt.Theme, true
		default:
			return nil, nil, fmt.Errorf("unsupported dialog option %T", raw)
		}
	}
	if !themeSupplied && theme != "" {
		var err error
		rc, err = ParseDialogRC(theme)
		if err != nil {
			return nil, nil, fmt.Errorf("load dialog theme: %w", err)
		}
	}
	app := tview.NewApplication()
	if screen != nil {
		app.SetScreen(screen)
	}
	return app, rc, nil
}
