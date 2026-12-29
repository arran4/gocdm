package config

import (
	"context"
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/arran4/gocdm/internal/dashboard"
	"github.com/arran4/gocdm/internal/dashboard/builtins"
)

//go:embed testdata/config/stage-system.gocdmrc
var stageSystem string

//go:embed testdata/config/stage-user.gocdmrc
var stageUser string

func TestDashboardStageArguments(t *testing.T) {
	system, err := ReadConfig(strings.NewReader(stageSystem))
	if err != nil {
		t.Fatal(err)
	}
	assertArgs := func(cfg *Config, stage dashboard.Stage, name string, want ...string) dashboard.Resolved {
		t.Helper()
		mods, err := cfg.Dashboard.Resolve(stage, builtins.Registry())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range mods {
			if m.Name == name {
				if !slices.Equal(m.Args, want) {
					t.Fatalf("%s/%s args %v want %v", stage, name, m.Args, want)
				}
				return m
			}
		}
		t.Fatalf("%s/%s not found", stage, name)
		return dashboard.Resolved{}
	}
	assertArgs(system, dashboard.Login, "service.status.v1", "httpd.service")
	selection := assertArgs(system, dashboard.Selection, "service.status.v1", "cups.service")
	overflow := assertArgs(system, dashboard.Overflow, "service.status.v1", "sshd.service")
	if selection.PanelKey == overflow.PanelKey {
		t.Fatal("differently configured overflow would disappear")
	}
	assertArgs(system, dashboard.Login, "disk", "/home")
	assertArgs(system, dashboard.Selection, "disk")
	if assertArgs(system, dashboard.Selection, "disk").PanelKey == assertArgs(system, dashboard.Overflow, "disk", "/home").PanelKey {
		t.Fatal("different inherited arguments would hide overflow")
	}
	user, err := ReadConfigWithDashboard(strings.NewReader(stageUser), system.Dashboard)
	if err != nil {
		t.Fatal(err)
	}
	assertArgs(user, dashboard.Login, "service.status.v1", "httpd.service")
	a := assertArgs(user, dashboard.Selection, "service.status.v1", "user.service")
	b := assertArgs(user, dashboard.Overflow, "service.status.v1", "user.service")
	if a.PanelKey != b.PanelKey {
		t.Fatal("identical configured panel should deduplicate")
	}
	assertArgs(system, dashboard.Selection, "service.status.v1", "cups.service")
	// Stage overrides survive the same JSON round-trip used by the privileged
	// session supervisor to pass configuration to its authenticated helper.
	payload, err := json.Marshal(user.Dashboard)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip Config
	if err := json.Unmarshal(payload, &roundTrip.Dashboard); err != nil {
		t.Fatal(err)
	}
	assertArgs(&roundTrip, dashboard.Login, "service.status.v1", "httpd.service")
	assertArgs(&roundTrip, dashboard.Selection, "service.status.v1", "user.service")
	// An unused inherited override must not re-enable a removed module.
	disabled, err := ReadConfigWithDashboard(strings.NewReader(`dashboard.selection=none`), user.Dashboard)
	if err != nil {
		t.Fatal(err)
	}
	mods, err := disabled.Dashboard.Resolve(dashboard.Selection, builtins.Registry())
	if err != nil || len(mods) != 0 {
		t.Fatalf("disabled stage: %v %v", mods, err)
	}
	clone := system.Dashboard.Clone()
	clone.Stages[dashboard.Login].ModuleArgs["service.status.v1"][0] = "changed.service"
	assertArgs(system, dashboard.Login, "service.status.v1", "httpd.service")
	for _, tc := range []struct {
		stage dashboard.Stage
		want  string
	}{{dashboard.Login, "httpd.service"}, {dashboard.Selection, "cups.service"}, {dashboard.Overflow, "sshd.service"}} {
		mods, err := system.Dashboard.Resolve(tc.stage, builtins.Registry())
		if err != nil {
			t.Fatal(err)
		}
		var calls []string
		panels := dashboard.Collect(context.Background(), mods, dashboard.Source{Service: func(_ context.Context, unit string) (string, error) {
			calls = append(calls, unit)
			return "active", nil
		}})
		if !slices.Equal(calls, []string{tc.want}) {
			t.Fatalf("%s called %v", tc.stage, calls)
		}
		found := false
		for _, p := range panels {
			if p.Text() == tc.want+" active" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: %v", tc.stage, panels)
		}
	}
}

func TestInvalidDashboardStageArguments(t *testing.T) {
	for _, cfg := range []string{
		`dashboard.login.module.service.status.v1=""`,
		`dashboard.login.module.service.status.v1="--help"`,
		`dashboard.login.module.mail.local.v1=""`,
		`dashboard.login.module.unknown=""`,
		`dashboard.login.module.clock="unexpected"`,
		`dashboard.login.module.=x`,
		`dashboard.unknown.module.clock=""`,
		`dashboard.module.private="mail.local.v1"` + "\n" + `dashboard.login.module.private=""`,
		`dashboard.login="service.status.v1"`,
	} {
		t.Run(cfg, func(t *testing.T) {
			if _, err := ReadConfig(strings.NewReader(cfg)); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}
