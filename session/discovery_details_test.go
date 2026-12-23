package session

import (
	"testing"
	"testing/fstest"
)

func TestDiscoveryDetails(t *testing.T) {
	const legacyPath = "x11/legacy_x11"
	const standardPath = "xsessions/standard.desktop"
	d := newMockDiscoverer()
	d.X11Dir, d.XSessionsDir, d.WaylandDir, d.ShellsFile = "x11", "xsessions", "", ""
	d.Files = fstest.MapFS{
		legacyPath:   {Data: []byte(scenarioFixture(t, "executable.sh")), Mode: 0755},
		standardPath: {Data: []byte(scenarioFixture(t, "standard.desktop"))},
	}
	sessions, err := d.Discover("")
	if err != nil {
		t.Fatalf("DiscoverSessions failed: %v", err)
	}

	// Verify Path field
	foundLegacy := false
	foundStandard := false

	for _, s := range sessions {
		if s.Name == "legacy_x11" {
			foundLegacy = true
			if s.Path != legacyPath {
				t.Errorf("legacy_x11 path mismatch: expected %s, got %s", legacyPath, s.Path)
			}
		}
		if s.Name == "Standard X Session" {
			foundStandard = true
			if s.Path != standardPath {
				t.Errorf("Standard X Session path mismatch: expected %s, got %s", standardPath, s.Path)
			}
		}
	}

	if !foundLegacy {
		t.Error("legacy_x11 session not found")
	}
	if !foundStandard {
		t.Error("Standard X Session session not found")
	}
}
