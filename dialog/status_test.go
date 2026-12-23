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
	if got := loginStatusText(fields, 80, now, files); got != want {
		t.Errorf("status = %q", got)
	}
	if got := loginStatusText(fields, 28, now, files); got != "Tue 22 Dec 11:34 UTC" {
		t.Errorf("compact status = %q", got)
	}
	if got := loginStatusText(loginStatusFields([]any{LoginStatusOption{Fields: "none"}}), 80, now, files); got != "" {
		t.Errorf("opt-out = %q", got)
	}
	delete(files, "sys/class/power_supply/BAT0/capacity")
	if got := loginStatusText(fields, 80, now, files); strings.Contains(got, "Battery") || strings.Contains(got, "Private") {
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
