//go:build linux

package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
)

func TestGraphicalManagerDataDirs(t *testing.T) {
	var cases []struct {
		Name, Manager, Initial, Expected, Kind string
		UID                                    int
		IdentityOK, QueryOK, Runtime, Called   bool
	}
	if err := json.Unmarshal([]byte(scenarioFixture(t, "manager-data-dirs.json")), &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			env := map[string]string{"HOME": "/home/test", "USER": "test", "XDG_SESSION_TYPE": tc.Kind}
			if tc.Initial != "" {
				env[dataDirsKey] = tc.Initial
			}
			if tc.Runtime {
				env["XDG_RUNTIME_DIR"] = "/run/user/1234"
			}
			called := false
			kind := session.Wayland
			switch tc.Kind {
			case "console":
				kind = session.Console
			case "x11":
				kind = session.X11
			}
			inheritManagerDataDirsWith(config.AccountInfo{UID: tc.UID}, kind, env,
				func(config.AccountInfo) error {
					if !tc.IdentityOK {
						return errors.New("identity mismatch")
					}
					return nil
				}, func(uid int, runtimeDir string) (string, error) {
					called = true
					if uid != tc.UID || runtimeDir != "/run/user/1234" {
						t.Fatal("query did not use authenticated UID and runtime directory")
					}
					if !tc.QueryOK {
						return "", errors.New("manager unavailable")
					}
					return tc.Manager, nil
				})
			if called != tc.Called {
				t.Fatalf("manager query called = %v, want %v", called, tc.Called)
			}
			want := "HOME=/home/test\nUSER=test\n"
			if tc.Expected != "" {
				want += "XDG_DATA_DIRS=" + tc.Expected + "\n"
			}
			if tc.Runtime {
				want += "XDG_RUNTIME_DIR=/run/user/1234\n"
			}
			want += "XDG_SESSION_TYPE=" + tc.Kind
			if got := strings.Join(config.EnvMapToSlice(env), "\n"); got != want {
				t.Fatalf("environment mismatch\nwant %q\n got %q", want, got)
			}
		})
	}
}

func TestManagerDataDirsResponse(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
	}{
		{"array", `{"type":"as","data":["HOME=/other","XDG_DATA_DIRS=/home/test/share:/usr/share","TOKEN=synthetic"]}`, "/home/test/share:/usr/share"},
		{"wrapped", `{"type":"as","data":[["XDG_DATA_DIRS=/a:/b"]]}`, "/a:/b"},
		{"duplicate", `{"type":"as","data":["XDG_DATA_DIRS=/a","XDG_DATA_DIRS=/b"]}`, ""},
		{"wrong type", `{"type":"s","data":"XDG_DATA_DIRS=/a"}`, ""},
		{"missing", `{"type":"as","data":["TOKEN=synthetic"]}`, ""},
		{"malformed", `{"type":"as","data":[true]}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := managerDataDirsFromJSON([]byte(tc.input))
			if tc.want == "" {
				if err == nil {
					t.Fatal("invalid response accepted")
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("data paths = %q, want %q, error %v", got, tc.want, err)
			}
		})
	}
}

func TestQueryManagerDataDirsRejectsUnverifiedRuntime(t *testing.T) {
	if _, err := queryManagerDataDirs(0, "/run/user/0"); err == nil {
		t.Fatal("queried root manager")
	}
	if _, err := queryManagerDataDirs(1234, "relative"); err == nil {
		t.Fatal("queried unverified runtime directory")
	}
}
