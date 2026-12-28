package dialog

import (
	"context"
	"github.com/arran4/gocdm/internal/dashboard"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"time"
)

type DashboardResult struct{ Shown map[string]bool }

type DashboardOption struct {
	Result  *DashboardResult
	Mode    dashboard.Mode
	Enabled bool
	Panels  []dashboard.Panel
	Collect func(context.Context) []dashboard.Panel
}

func findDashboard(opts []any) DashboardOption {
	var d DashboardOption
	for _, opt := range opts {
		if a, ok := opt.(DashboardOption); ok {
			d = a
		}
	}
	return d
}

// dashboardFrame delegates focus, key handling and central drawing to the
// existing control. Modules occupy disjoint empty bands around that control.
type dashboardFrame struct {
	tview.Primitive
	control  tview.Primitive
	footer   int
	option   DashboardOption
	extra    func() []dashboard.Panel
	shown    map[string]bool
	overflow []dashboard.Panel
	ctx      context.Context
	results  chan []dashboard.Panel
	pending  bool
	last     time.Time
	ready    *tcell.EventKey
	cancel   context.CancelFunc
}

func newDashboardFrame(ctx context.Context, root, control tview.Primitive, footer int, opt DashboardOption) *dashboardFrame {
	child, cancel := context.WithCancel(ctx)
	return &dashboardFrame{Primitive: root, control: control, footer: footer, option: opt, ctx: child, cancel: cancel, results: make(chan []dashboard.Panel, 1), ready: tcell.NewEventKey(tcell.KeyCtrlL, 0, tcell.ModNone)}
}
func (f *dashboardFrame) refresh() dialogRefresh {
	return dialogRefresh{interval: 3 * time.Second, ready: f.ready, stop: f.cancel}
}
func (f *dashboardFrame) Draw(screen tcell.Screen) {
	f.Primitive.Draw(screen)
	f.shown = map[string]bool{}
	f.overflow = nil
	if f.control == nil {
		return
	}
	if f.option.Collect != nil {
		select {
		case panels := <-f.results:
			f.option.Panels = panels
			f.pending = false
		default:
		}
		if !f.pending && time.Since(f.last) >= 3*time.Second {
			f.pending = true
			f.last = time.Now()
			go func() {
				ctx, cancel := context.WithTimeout(f.ctx, 2*time.Second)
				defer cancel()
				panels := f.option.Collect(ctx)
				select {
				case <-f.ctx.Done():
					return
				case f.results <- panels:
				}
				_ = screen.PostEvent(f.ready)
			}()
		}
	}
	x, y, w, h := f.Primitive.GetRect()
	cx, cy, cw, ch := f.control.GetRect()
	bounds := dashboard.Rect{X: x, Y: y, W: w, H: max(0, h-f.footer)}
	control := dashboard.Rect{X: cx, Y: cy, W: cw, H: ch}
	if control.X < bounds.X || control.Y < bounds.Y || control.X+control.W > bounds.X+bounds.W || control.Y+control.H > bounds.Y+bounds.H {
		return
	}
	panels := append([]dashboard.Panel(nil), f.option.Panels...)
	if f.extra != nil {
		panels = append(f.extra(), panels...)
	}
	panels = measuredPanels(panels)
	placed, overflow := dashboard.Pack(bounds, control, panels, f.option.Mode)
	f.shown = make(map[string]bool, len(placed))
	f.overflow = overflow
	for _, p := range placed {
		tile := tview.NewTextView().SetText(p.Panel.Text()).SetWrap(false).SetScrollable(false)
		tile.SetBorder(true).SetTitle(tview.Escape(p.Panel.Title)).SetBorderColor(tcell.ColorGray)
		tile.SetTextColor(tcell.ColorSilver)
		tile.SetBorderPadding(0, 0, 1, 1)
		tile.SetRect(p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		tile.Draw(screen)
		f.shown[p.Panel.Key] = true
	}
}

// HostDashboardSource reuses the existing bounded network status reader.
func HostDashboardSource() dashboard.Source {
	source := dashboard.HostSource()
	source.Network = func(ctx context.Context, ssid bool) (string, string, error) {
		info, err := localNetworkStatus(ctx, ssid)
		return info.Link, info.SSID, err
	}
	return source
}

func measuredPanels(panels []dashboard.Panel) []dashboard.Panel {
	result := append([]dashboard.Panel(nil), panels...)
	for i := range result {
		for _, line := range result[i].Lines {
			result[i].Width = max(result[i].Width, tview.TaggedStringWidth(tview.Escape(line))+4)
		}
	}
	return result
}
