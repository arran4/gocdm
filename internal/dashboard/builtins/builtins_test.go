package builtins

import (
	"context"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arran4/gocdm/internal/dashboard"
)

func TestConfigInheritanceAndPrivacy(t *testing.T) {
	var cfg dashboard.Config
	for k, v := range map[string]string{"dashboard.module.thermal": "temperature.numeric.v1 coretemp.temp1", "dashboard.login": "clock thermal cpu.chart.v1", "dashboard.selection": "mail last-login last-logins motd", "dashboard.selection.layout": "compact", "dashboard.overflow": "mail"} {
		if err := cfg.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := cfg.Validate(Registry()); err != nil {
		t.Fatal(err)
	}
	if cfg.Stage(dashboard.Login).Mode != dashboard.BestFit || cfg.Stage(dashboard.Selection).Mode != dashboard.Compact {
		t.Fatal("layout defaults")
	}
	child := cfg.Clone()
	if err := child.Set("dashboard.selection", "none"); err != nil {
		t.Fatal(err)
	}
	if len(child.Stage(dashboard.Selection).Modules) != 0 || len(cfg.Stage(dashboard.Selection).Modules) != 4 {
		t.Fatal("inheritance mutated parent")
	}
	if err := child.Set("dashboard.login", "mail"); err != nil {
		t.Fatal(err)
	}
	if err := child.Validate(Registry()); err == nil {
		t.Fatal("private module accepted on login")
	}
}
func TestRegistryProviders(t *testing.T) {
	fs := fstest.MapFS{"proc/stat": {Data: []byte("cpu 10 10 10 70 0 0 0 0\n")}, "proc/loadavg": {Data: []byte("1.00 2.00 3.00 1/100 42")}, "sys/class/hwmon/hwmon0/name": {Data: []byte("coretemp")}, "sys/class/hwmon/hwmon0/temp1_input": {Data: []byte("42000")}, "sys/class/hwmon/hwmon0/temp1_label": {Data: []byte("CPU")}, "home/fixture/Maildir/new/message": {Data: []byte("not read")}}
	source := dashboard.Source{Files: fs, Now: func() time.Time { return time.Unix(0, 0) }, Wait: func(context.Context) bool {
		fs["proc/stat"] = &fstest.MapFile{Data: []byte("cpu 20 20 20 140 0 0 0 0\n")}
		return true
	}, Disk: func(p string) (uint64, uint64, error) { return 100, 25, nil }, Service: func(context.Context, string) (string, error) { return "active", nil }}
	var cfg dashboard.Config
	_ = cfg.Set("dashboard.module.service", "service.status.v1 cups.service")
	_ = cfg.Set("dashboard.module.sensor", "temperature.numeric.v1 coretemp")
	_ = cfg.Set("dashboard.login", "cpu.chart.v1 load sensor disk service")
	mods, e := cfg.Resolve(dashboard.Login, Registry())
	if e != nil {
		t.Fatal(e)
	}
	panels := dashboard.Collect(context.Background(), mods, source)
	if len(panels) != 5 || panels[0].Lines[0] != "30%" || panels[2].Lines[0] != "coretemp CPU 42.0°C" || panels[3].Lines[0] != "/ 75% used" {
		t.Fatalf("unexpected panels %+v", panels)
	}
	_ = cfg.Set("dashboard.selection", "mail last-login")
	mods, e = cfg.Resolve(dashboard.Selection, Registry())
	if e != nil {
		t.Fatal(e)
	}
	if got := dashboard.Collect(context.Background(), mods, source); len(got) > 0 {
		t.Fatalf("private collection outside account: %v", got)
	}
	source.Account, source.Home = "fixture", "/home/fixture"
	source.History = func(_ context.Context, account string, n int) []string {
		if account != "fixture" || n != 1 {
			t.Fatal("wrong history scope")
		}
		return []string{"fixture yesterday"}
	}
	got := dashboard.Collect(context.Background(), mods, source)
	if len(got) != 2 || got[0].Lines[0] != "1 new (Maildir)" {
		t.Fatalf("private panels %+v", got)
	}
}

// This is the existing config-facing catalog, including every short alias and
// variant. It detects forgotten imports and accidentally renamed definitions.
func TestBuiltinCatalog(t *testing.T) {
	type module struct {
		id, alias, presentation string
		private                 bool
		args                    []string
	}
	expected := []module{
		{id: "clock.v1", alias: "clock"},
		{id: "os.v1", alias: "os"},
		{id: "uptime.v1", alias: "uptime"},
		{id: "load.numeric.v1", alias: "load"},
		{id: "cpu.numeric.v1", alias: "cpu"},
		{id: "cpu.chart.v1"},
		{id: "temperature.numeric.v1", alias: "temperature"},
		{id: "disk.numeric.v1", alias: "disk"},
		{id: "service.status.v1", alias: "services", args: []string{"cups.service"}},
		{id: "mail.local.v1", alias: "mail", private: true},
		{id: "last-login.v1", alias: "last-login", private: true},
		{id: "last-logins.v1", alias: "last-logins", private: true},
		{id: "journal.kernel.v1", alias: "journal", private: true},
		{id: "journal.system.v1", alias: "system-log", private: true},
		{id: "greeting.v1", alias: "greeting", private: true, presentation: "greeting"},
		{id: "session.v1", alias: "session", private: true, presentation: "session"},
		{id: "motd.v1", alias: "motd", private: true, presentation: "motd"},
		{id: "battery.v1", alias: "battery"},
		{id: "network.link.v1", alias: "network"},
		{id: "network.ssid.v1", alias: "ssid"},
	}
	r := Registry()
	count := 0
	for _, m := range expected {
		names := []string{m.id}
		if m.alias != "" {
			names = append(names, m.alias)
		}
		def, ok := r[m.id]
		if !ok {
			t.Fatalf("missing registered provider %s", m.id)
		}
		for _, name := range names {
			t.Run(name, func(t *testing.T) {
				d, ok := r[name]
				if !ok || d.Title != def.Title || d.AccountOnly != m.private || d.Presentation != m.presentation || d.Validate == nil || (d.Read == nil) != (m.presentation != "") {
					t.Fatalf("incorrect registration for %s: %+v", name, d)
				}
				// Resolve selection even for private providers, but reject any
				// private provider in login before invoking its collector.
				cfg := dashboard.Config{
					Stages: map[dashboard.Stage]dashboard.StageConfig{
						dashboard.Login:     {Modules: []string{"fixture"}},
						dashboard.Selection: {Modules: []string{"fixture"}},
					},
					Instances: map[string]dashboard.Instance{
						"fixture": {Provider: name, Args: m.args},
					},
				}
				mods, err := cfg.Resolve(dashboard.Selection, r)
				if err != nil || len(mods) != 1 {
					t.Fatalf("selection resolve: %v", err)
				}
				if _, err := cfg.Resolve(dashboard.Login, r); (err != nil) != m.private {
					t.Fatalf("login visibility: %v", err)
				}
				if m.private && len(dashboard.Collect(context.Background(), mods, dashboard.Source{
					History: func(context.Context, string, int) []string { t.Fatal("private history requested"); return nil },
					Journal: func(context.Context, bool) []string { t.Fatal("private journal requested"); return nil },
				})) != 0 {
					t.Fatal("private collector produced output without an account")
				}
			})
			count++
		}
	}
	if len(r) != count {
		t.Fatalf("unexpected catalog size %d, want %d", len(r), count)
	}
	delete(r, "clock")
	if _, ok := Registry()["clock"]; !ok {
		t.Fatal("registry snapshot modified shared catalog")
	}
}
