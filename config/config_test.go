package config

import (
	"embed"
	"os"
	"path/filepath"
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
	path := filepath.Join(t.TempDir(), "config with space")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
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
