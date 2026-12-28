package dashboard

import (
	"context"
	"fmt"
	"testing"
	"testing/fstest"
	"time"
)

func TestPackNoOverlapAndOverflow(t *testing.T) {
	for _, mode := range []Mode{BestFit, Compact} {
		for w := 20; w <= 160; w += 7 {
			for h := 10; h <= 50; h += 4 {
				bounds := Rect{W: w, H: h}
				cw, ch := min(w, 60), min(h, 10)
				control := Rect{X: (w - cw) / 2, Y: (h - ch) / 2, W: cw, H: ch}
				var panels []Panel
				for i := 0; i < 14; i++ {
					panels = append(panels, Panel{Key: fmt.Sprint(i), Title: "Metric", Lines: []string{"one"}, Width: 12 + i%3*5, Height: 3 + i%4})
				}
				placed, overflow := Pack(bounds, control, panels, mode)
				if len(placed)+len(overflow) != len(panels) {
					t.Fatal("lost panel")
				}
				seen := map[string]bool{}
				for i, p := range placed {
					r := p.Rect
					if seen[p.Panel.Key] || r.Overlaps(control) || r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
						t.Fatalf("invalid %s %dx%d: %+v", mode, w, h, p)
					}
					seen[p.Panel.Key] = true
					for _, other := range placed[:i] {
						if r.Overlaps(other.Rect) {
							t.Fatalf("overlap %v %v", p, other)
						}
					}
				}
			}
		}
	}
}
func TestBestFitUsesOppositeSides(t *testing.T) {
	p := []Panel{{Key: "a", Title: "A", Lines: []string{"a"}, Width: 20, Height: 4}, {Key: "b", Title: "B", Lines: []string{"b"}, Width: 20, Height: 4}, {Key: "c", Title: "C", Lines: []string{"c"}, Width: 20, Height: 4}, {Key: "d", Title: "D", Lines: []string{"d"}, Width: 20, Height: 4}}
	placed, overflow := Pack(Rect{W: 120, H: 40}, Rect{X: 30, Y: 15, W: 60, H: 10}, p, BestFit)
	if len(overflow) != 0 || len(placed) != 4 {
		t.Fatal("unexpected overflow")
	}
	if placed[0].Rect.Y >= 15 || placed[1].Rect.Y < 25 || placed[2].Rect.X >= 30 || placed[3].Rect.X < 90 {
		t.Fatalf("not spread over four bands: %+v", placed)
	}
}
func TestConfigInheritanceAndPrivacy(t *testing.T) {
	var cfg Config
	for k, v := range map[string]string{"dashboard.module.thermal": "temperature.numeric.v1 coretemp.temp1", "dashboard.login": "clock thermal cpu.chart.v1", "dashboard.selection": "mail last-login last-logins motd", "dashboard.selection.layout": "compact", "dashboard.overflow": "mail"} {
		if err := cfg.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := cfg.Validate(Builtins()); err != nil {
		t.Fatal(err)
	}
	if cfg.Stage(Login).Mode != BestFit || cfg.Stage(Selection).Mode != Compact {
		t.Fatal("layout defaults")
	}
	child := cfg.Clone()
	if err := child.Set("dashboard.selection", "none"); err != nil {
		t.Fatal(err)
	}
	if len(child.Stage(Selection).Modules) != 0 || len(cfg.Stage(Selection).Modules) != 4 {
		t.Fatal("inheritance mutated parent")
	}
	if err := child.Set("dashboard.login", "mail"); err != nil {
		t.Fatal(err)
	}
	if err := child.Validate(Builtins()); err == nil {
		t.Fatal("private module accepted on login")
	}
}
func TestRegistryProviders(t *testing.T) {
	fs := fstest.MapFS{"proc/stat": {Data: []byte("cpu 10 10 10 70 0 0 0 0\n")}, "proc/loadavg": {Data: []byte("1.00 2.00 3.00 1/100 42")}, "sys/class/hwmon/hwmon0/name": {Data: []byte("coretemp")}, "sys/class/hwmon/hwmon0/temp1_input": {Data: []byte("42000")}, "sys/class/hwmon/hwmon0/temp1_label": {Data: []byte("CPU")}, "home/fixture/Maildir/new/message": {Data: []byte("not read")}}
	source := Source{Files: fs, Now: func() time.Time { return time.Unix(0, 0) }, Wait: func(context.Context) bool {
		fs["proc/stat"] = &fstest.MapFile{Data: []byte("cpu 20 20 20 140 0 0 0 0\n")}
		return true
	}, Disk: func(p string) (uint64, uint64, error) { return 100, 25, nil }, Service: func(context.Context, string) (string, error) { return "active", nil }}
	var cfg Config
	_ = cfg.Set("dashboard.module.service", "service.status.v1 cups.service")
	_ = cfg.Set("dashboard.module.sensor", "temperature.numeric.v1 coretemp")
	_ = cfg.Set("dashboard.login", "cpu.chart.v1 load sensor disk service")
	mods, e := cfg.Resolve(Login, Builtins())
	if e != nil {
		t.Fatal(e)
	}
	panels := Collect(context.Background(), mods, source)
	if len(panels) != 5 || panels[0].Lines[0] != "30%" || panels[2].Lines[0] != "coretemp CPU 42.0°C" || panels[3].Lines[0] != "/ 75% used" {
		t.Fatalf("unexpected panels %+v", panels)
	}
	_ = cfg.Set("dashboard.selection", "mail last-login")
	mods, e = cfg.Resolve(Selection, Builtins())
	if e != nil {
		t.Fatal(e)
	}
	if got := Collect(context.Background(), mods, source); len(got) > 0 {
		t.Fatalf("private collection outside account: %v", got)
	}
	source.Account, source.Home = "fixture", "/home/fixture"
	source.History = func(_ context.Context, account string, n int) []string {
		if account != "fixture" || n != 1 {
			t.Fatal("wrong history scope")
		}
		return []string{"fixture yesterday"}
	}
	got := Collect(context.Background(), mods, source)
	if len(got) != 2 || got[0].Lines[0] != "1 new (Maildir)" {
		t.Fatalf("private panels %+v", got)
	}
}
