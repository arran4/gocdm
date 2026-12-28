package dialog

import (
	"context"
	"errors"
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// ScreenOption supplies an invocation-owned screen, including simulation screens.
type ScreenOption struct{ Screen tcell.Screen }

// ThemeOption supplies an already parsed theme instead of opening a theme path.
// A nil theme explicitly selects the built-in appearance.
type ThemeOption struct{ Theme *DialogRC }

type ContextOption struct{ Context context.Context }
type ScreenFactoryOption func() (tcell.Screen, error)

type initializedScreen struct{ tcell.Screen }

func (initializedScreen) Init() error { return nil }

func newDialog(theme string, opts []any) (*tview.Application, *DialogRC, context.Context, error) {
	var screen tcell.Screen
	var factory ScreenFactoryOption
	ctx := context.Background()
	var rc *DialogRC
	themeSupplied := false
	for _, raw := range opts {
		switch opt := raw.(type) {
		case ScreenOption:
			screen = opt.Screen
			factory = nil
		case ScreenFactoryOption:
			if opt == nil {
				return nil, nil, nil, fmt.Errorf("nil screen factory")
			}
			factory = opt
		case ContextOption:
			if opt.Context == nil {
				return nil, nil, nil, fmt.Errorf("nil dialog context")
			}
			ctx = opt.Context
		case DiagnosticsOption, LoginStatusOption, NetworkStatusOption, MenuBriefingOption, DashboardOption:
			// Consumed by the dialog that presents the report.
		case ThemeOption:
			rc, themeSupplied = opt.Theme, true
		default:
			return nil, nil, nil, fmt.Errorf("unsupported dialog option %T", raw)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, errors.Join(ErrCancelled, err)
	}
	if !themeSupplied && theme != "" {
		var err error
		rc, err = ParseDialogRC(theme)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("load dialog theme: %w", err)
		}
	}
	app := tview.NewApplication()
	var err error
	if factory != nil {
		screen, err = factory()
		if err != nil {
			return nil, nil, nil, err
		}
		if screen == nil {
			return nil, nil, nil, fmt.Errorf("screen factory returned no screen")
		}
	}
	if screen == nil {
		screen, err = tcell.NewScreen()
		if err != nil {
			return nil, nil, nil, err
		}
	}
	// tview.SetScreen ignores Init errors. Acquire explicitly, and let tview own
	// finalization only after successful initialization.
	if err := screen.Init(); err != nil {
		screen.Fini()
		return nil, nil, nil, fmt.Errorf("initialize dialog screen: %w", err)
	}
	app.SetScreen(initializedScreen{screen})
	if err := ctx.Err(); err != nil {
		app.Stop()
		return nil, nil, nil, errors.Join(ErrCancelled, err)
	}
	return app, rc, ctx, nil
}
