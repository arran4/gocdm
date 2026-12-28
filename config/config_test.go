package config

import (
	"embed"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

//go:embed testdata/config/*
var configFixtures embed.FS

func TestReadConfig(t *testing.T) {
	t.Parallel()
	file, err := configFixtures.Open("testdata/config/complete.cdmrc")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	cfg, err := ReadConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	expected := &Config{
		DialogRC:           "/tmp/dialogrc",
		CountFrom:          1,
		Display:            1,
		XTTY:               "8",
		LockTTY:            true,
		ConsoleKit:         false,
		ConsoleKitExplicit: true,
		CKTimeout:          60,
		AltStartX:          true,
		StartXLog:          "/tmp/log",
		BinList:            []string{"a", "b"},
		NameList:           []string{"A", "B"},
		FlagList:           []string{"X", "C"},
		ServerArgs:         []string{"-a", "-b"},
	}

	if !reflect.DeepEqual(cfg, expected) {
		t.Errorf("Expected %+v, got %+v", expected, cfg)
	}
}

func TestLoadConfigWithSpace(t *testing.T) {
	t.Parallel()
	data, err := configFixtures.ReadFile("testdata/config/count.cdmrc")
	if err != nil {
		t.Fatal(err)
	}
	const path = "config with space"
	loader := NewLoader(ConfigPaths{}, fstest.MapFS{path: {Data: data}})
	cfg, err := loader.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CountFrom != 1 || cfg.ConsoleKitExplicit {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadConfigInvalid(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, want string }{{"malformed", "malformed array"}, {"mismatch", "namelist length"}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			loader := NewLoader(ConfigPaths{}, configFixtures)
			_, err := loader.Load("testdata/config/" + tt.name + ".cdmrc")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("wanted %q, got %v", tt.want, err)
			}
		})
	}
}

func TestLoadConfigDefaultDiscoveryOrder(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		paths ConfigPaths
		files fstest.MapFS
		want  int
	}{
		{"home first", ConfigPaths{Home: "home", XDGConfigHome: "xdg", System: "system"}, fstest.MapFS{"home/.cdmrc": {Data: []byte("countfrom=3")}, "xdg/cdm/cdmrc": {Data: []byte("countfrom=2")}, "system": {Data: []byte("countfrom=1")}}, 3},
		{"xdg fallback", ConfigPaths{Home: "home", XDGConfigHome: "xdg", System: "system"}, fstest.MapFS{"xdg/cdm/cdmrc": {Data: []byte("countfrom=2")}, "system": {Data: []byte("countfrom=1")}}, 2},
		{"system fallback", ConfigPaths{Home: "home", System: "system"}, fstest.MapFS{"system": {Data: []byte("countfrom=1")}}, 1},
		{"absent sources", ConfigPaths{Home: "home", System: "system"}, fstest.MapFS{}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := NewLoader(tt.paths, tt.files).Load("")
			if err != nil {
				t.Fatal(err)
			}
			if cfg.CountFrom != tt.want {
				t.Fatalf("countfrom=%d, want %d", cfg.CountFrom, tt.want)
			}
		})
	}
}

func TestLoginStatusConfiguration(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		input, want string
		invalid     bool
	}{
		{`loginstatus="os clock"`, "os clock", false},
		{`loginstatus="clock os uptime battery"`, "clock os uptime battery", false},
		{`loginstatus="network clock ssid"`, "network clock ssid", false},
		{"loginstatus=none", "none", false},
		{"loginstatus=mail", "", true},
		{`loginstatus="none battery"`, "", true},
	} {
		cfg := DefaultConfig()
		err := parseConfigReader(strings.NewReader(c.input), cfg)
		if (err != nil) != c.invalid || cfg.LoginStatus != c.want {
			t.Errorf("%s: value=%q err=%v", c.input, cfg.LoginStatus, err)
		}
	}
}

func TestParseLoginBriefing(t *testing.T) {
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{"greeting session motd", true},
		{"none", true},
		{"none motd", false},
		{"motd motd", false},
		{"mail", false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			cfg, err := ReadConfig(strings.NewReader("loginbriefing=\"" + tc.value + "\"\n"))
			if (err == nil) != tc.valid {
				t.Fatalf("config error = %v", err)
			}
			if tc.valid && cfg.LoginBriefing != tc.value {
				t.Fatalf("got %q; want %q", cfg.LoginBriefing, tc.value)
			}
		})
	}
}

func TestCanonicalConfigAndLegacyFallback(t *testing.T) {
	paths := ConfigPaths{Home: "home", XDGConfigHome: "xdg", System: "etc/gocdmrc", LegacySystem: "etc/cdmrc"}
	for _, tc := range []struct {
		name     string
		files    fstest.MapFS
		explicit string
		system   bool
		want     int
		bad      bool
	}{
		{"canonical dotfile wins", fstest.MapFS{"home/.gocdmrc": {Data: []byte("countfrom=4")}, "home/.cdmrc": {Data: []byte("countfrom=9")}}, "", false, 4, false},
		{"canonical XDG wins before old dotfile", fstest.MapFS{"xdg/gocdm/gocdmrc": {Data: []byte("countfrom=4")}, "home/.cdmrc": {Data: []byte("countfrom=9")}}, "", false, 4, false},
		{"legacy user wins before system", fstest.MapFS{"home/.cdmrc": {Data: []byte("countfrom=9")}, "etc/gocdmrc": {Data: []byte("countfrom=2")}}, "", false, 9, false},
		{"system mode ignores user and prefers canonical", fstest.MapFS{"home/.gocdmrc": {Data: []byte("countfrom=4")}, "etc/gocdmrc": {Data: []byte("countfrom=2")}, "etc/cdmrc": {Data: []byte("countfrom=1")}}, "", true, 2, false},
		{"system mode falls back if missing", fstest.MapFS{"etc/cdmrc": {Data: []byte("countfrom=1")}}, "", true, 1, false},
		{"malformed canonical never falls back", fstest.MapFS{"etc/gocdmrc": {Data: []byte("loginstatus=mail")}, "etc/cdmrc": {Data: []byte("countfrom=1")}}, "", true, 0, true},
		{"explicit overrides both", fstest.MapFS{"explicit": {Data: []byte("countfrom=7")}, "etc/gocdmrc": {Data: []byte("countfrom=2")}}, "explicit", true, 7, false},
		{"missing explicit never falls back", fstest.MapFS{"etc/gocdmrc": {Data: []byte("countfrom=2")}}, "absent", true, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loader := NewLoader(paths, tc.files)
			load := loader.Load
			if tc.system {
				load = loader.LoadSystem
			}
			cfg, err := load(tc.explicit)
			if (err != nil) != tc.bad {
				t.Fatalf("error = %v; want error %t", err, tc.bad)
			}
			if !tc.bad && cfg.CountFrom != tc.want {
				t.Fatalf("countfrom = %d; want %d", cfg.CountFrom, tc.want)
			}
		})
	}
}

func TestDashboardConfigInheritedWithoutChangingLegacyDefaults(t *testing.T) {
	system, err := ReadConfig(strings.NewReader("dashboard.module.heat=\"temperature.numeric.v1 coretemp\"\ndashboard.login=\"clock heat\"\ndashboard.selection=\"motd session mail\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	user, err := ReadConfigWithDashboard(strings.NewReader("dashboard.selection=\"session last-login\"\ndashboard.selection.layout=compact\n"), system.Dashboard)
	if err != nil {
		t.Fatal(err)
	}
	if len(user.Dashboard.Stages["login"].Modules) != 2 || len(user.Dashboard.Stages["selection"].Modules) != 2 || len(system.Dashboard.Stages["selection"].Modules) != 3 {
		t.Fatal("incorrect scoped inheritance")
	}
	if _, err := ReadConfig(strings.NewReader("dashboard.login=\"last-login\"\n")); err == nil {
		t.Fatal("account module accepted before login")
	}
}
