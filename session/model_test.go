package session

import "testing"

func TestKindContract(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		raw  string
		kind Kind
		xdg  string
	}{
		{"c", Console, "tty"}, {"Console", Console, "tty"}, {"tty", Console, "tty"},
		{"w", Wayland, "wayland"}, {"Wayland", Wayland, "wayland"},
		{"X", X11, "x11"}, {" x11 ", X11, "x11"},
	} {
		kind, err := ParseKind(test.raw)
		if err != nil || kind != test.kind {
			t.Fatalf("parse %q: %q %v", test.raw, kind, err)
		}
		xdg, err := kind.XDGType()
		if err != nil || xdg != test.xdg {
			t.Fatalf("XDG type for %q: %q %v", kind, xdg, err)
		}
	}
	for _, raw := range []string{"", "unknown", "custom", "x-invalid", "wayward"} {
		if _, err := ParseKind(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	if _, err := Kind("invalid").XDGType(); err == nil {
		t.Fatal("invalid typed kind accepted")
	}
}

func TestConfiguredIdentityUsesKindAndArguments(t *testing.T) {
	t.Parallel()
	first, err := ConfiguredID(Console, `command "two words"`)
	if err != nil {
		t.Fatal(err)
	}
	quoted, err := ConfiguredID(Console, ` command 'two words' `)
	if err != nil {
		t.Fatal(err)
	}
	otherKind, err := ConfiguredID(Wayland, `command "two words"`)
	if err != nil {
		t.Fatal(err)
	}
	otherArgs, err := ConfiguredID(Console, `command two words`)
	if err != nil {
		t.Fatal(err)
	}
	if first != quoted || first == otherKind || first == otherArgs {
		t.Fatalf("identity collision or unstable quoting: %q %q %q %q", first, quoted, otherKind, otherArgs)
	}
	for _, command := range []string{"", `""`} {
		if _, err := ConfiguredID(Console, command); err == nil {
			t.Fatalf("empty executable accepted: %q", command)
		}
	}
	if _, err := ConfiguredID(Console, `command "unterminated`); err == nil {
		t.Fatal("invalid command accepted")
	}
}

func TestPreferredSessionSurvivesReorderAndRename(t *testing.T) {
	t.Parallel()
	first := Session{ID: DesktopID(X11, "one.desktop"), Name: "Shared label"}
	second := Session{ID: DesktopID(Wayland, "two.desktop"), Name: "Shared label"}
	for _, sessions := range [][]Session{{first, second}, {second, first}} {
		index := PreferredIndex(sessions, second.ID, "Shared label")
		if sessions[index].ID != second.ID {
			t.Fatalf("selected foreign identity: %+v", sessions[index])
		}
		if index := PreferredIndex(sessions, "", "Shared label"); index != 0 {
			t.Fatalf("ambiguous legacy name picked %d", index)
		}
	}
	second.Name = "Renamed desktop"
	sessions := []Session{first, second}
	if PreferredIndex(sessions, second.ID, "old label") != 1 {
		t.Fatal("rename lost identity")
	}
	if PreferredIndex(sessions, "", "Renamed desktop") != 1 {
		t.Fatal("unique legacy name not honored")
	}
	if PreferredIndex(sessions, "stale-identity", "Renamed desktop") != 0 {
		t.Fatal("stale identity fell back to label")
	}
}
