package dialog

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestLoginStatusUsesOnlyMachineData(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{
		"etc/os-release":                       {Data: []byte("PRETTY_NAME=\"Example Linux\"\n")},
		"sys/class/power_supply/AC/type":       {Data: []byte("Mains")},
		"sys/class/power_supply/BAT0/type":     {Data: []byte("Battery")},
		"sys/class/power_supply/BAT0/capacity": {Data: []byte("73")},
		"home/alice/Maildir/new/message":       {Data: []byte("Private")},
	}
	now := time.Date(2026, 12, 22, 11, 34, 0, 0, time.UTC)
	want := "Tue 22 Dec 11:34 UTC  |  Example Linux  |  Battery 73%"
	fields := loginStatusFields(nil)
	if got := loginStatusText(fields, 80, now, files, NetworkStatus{}); got != want {
		t.Errorf("status = %q", got)
	}
	if got := loginStatusText(fields, 28, now, files, NetworkStatus{}); got != "Tue 22 Dec 11:34 UTC" {
		t.Errorf("compact status = %q", got)
	}
	if got := loginStatusText(loginStatusFields([]any{LoginStatusOption{Fields: "none"}}), 80, now, files, NetworkStatus{}); got != "" {
		t.Errorf("opt-out = %q", got)
	}
	delete(files, "sys/class/power_supply/BAT0/capacity")
	if got := loginStatusText(fields, 80, now, files, NetworkStatus{}); strings.Contains(got, "Battery") || strings.Contains(got, "Private") {
		t.Errorf("unexpected value = %q", got)
	}
}

func TestDetectReturnToLocalVT(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		local, previous, current string
		want                     bool
	}{
		{"tty5", "tty2", "tty5", true},
		{"tty5", "tty5", "tty5", false},
		{"tty5", "tty5", "tty2", false},
		{"tty5", "", "tty5", false},
		{"", "tty2", "tty5", false},
	} {
		if got := returnedToVT(c.local, c.previous, c.current); got != c.want {
			t.Errorf("local=%q previous=%q current=%q: got %t", c.local, c.previous, c.current, got)
		}
	}
}

func TestUptimeStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, input, want string }{
		{"under minute", "59.99 0.0\n", "Up <1m"},
		{"hour minute", "3720.38 2.00\n", "Up 1h 2m"},
		{"day only", "86400.01 2.00\n", "Up 1d"},
		{"day hour minute", "183845.23 2.00\n", "Up 2d 3h 4m"},
		{"negative", "-10.00 1.0\n", ""},
		{"malformed", "1.2.3 2.0\n", ""},
		{"missing field", "123.4\n", ""},
		{"numeric overflow", strings.Repeat("9", 22) + " 0.0\n", ""},
		{"oversized input", "1.00 0.0" + strings.Repeat(" ", 128), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := fstest.MapFS{"proc/uptime": {Data: []byte(tc.input)}}
			if got := uptimeLabel(files); got != tc.want {
				t.Errorf("uptime = %q; want %q", got, tc.want)
			}
		})
	}
	now := time.Date(2026, 12, 22, 11, 34, 0, 0, time.UTC)
	files := fstest.MapFS{"proc/uptime": {Data: []byte("3720.38 2.00\n")}}
	fields := loginStatusFields([]any{LoginStatusOption{Fields: "clock uptime"}})
	if got := loginStatusText(fields, 80, now, files, NetworkStatus{}); got != "Tue 22 Dec 11:34 UTC  |  Up 1h 2m" {
		t.Errorf("wide status = %q", got)
	}
	if got := loginStatusText(fields, 26, now, files, NetworkStatus{}); got != "Tue 22 Dec 11:34 UTC" {
		t.Errorf("compact status = %q", got)
	}
	if got := loginStatusText(fields, 80, now, fstest.MapFS{}, NetworkStatus{}); got != "Tue 22 Dec 11:34 UTC" {
		t.Errorf("missing uptime status = %q", got)
	}
}
