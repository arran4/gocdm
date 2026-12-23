package session

import (
	"embed"
	"strings"
	"testing"
)

//go:embed testdata/edgecases/*.desktop
var edgecaseDesktopFiles embed.FS

func newMockDiscoverer() *Discoverer {
	d := NewDiscoverer()
	d.ExecLookPath = func(file string) (string, error) {
		return file, nil
	}
	return d
}

func TestParseDesktopFileWhitespaceAroundEquals(t *testing.T) {
	d := newMockDiscoverer()
	d.Files = edgecaseDesktopFiles
	path := "testdata/edgecases/whitespace.desktop"
	s, err := d.parseDesktopFile(path, "X")
	if err != nil {
		t.Fatalf("parseDesktopFile failed: %v", err)
	}
	if s.Name != "Whitespace Session" {
		t.Fatalf("expected parsed name, got %q", s.Name)
	}
	if s.Exec != "edge-session --flag" {
		t.Fatalf("expected Exec freedesktop token stripped, got %q", s.Exec)
	}
}

func TestParseDesktopFileLocalizedNameFallback(t *testing.T) {
	d := newMockDiscoverer()
	d.Files = edgecaseDesktopFiles
	path := "testdata/edgecases/localized_name_only.desktop"
	s, err := d.parseDesktopFile(path, "W")
	if err != nil {
		t.Fatalf("parseDesktopFile failed: %v", err)
	}
	if s.Name != "Localized Session" {
		t.Fatalf("expected localized fallback name, got %q", s.Name)
	}
	if s.Type != "W" {
		t.Fatalf("expected type W, got %q", s.Type)
	}
}

func TestParseDesktopFileQuotedExecPreserved(t *testing.T) {
	d := newMockDiscoverer()
	d.Files = edgecaseDesktopFiles
	path := "testdata/edgecases/quoted_exec.desktop"
	s, err := d.parseDesktopFile(path, "X")
	if err != nil {
		t.Fatalf("parseDesktopFile failed: %v", err)
	}
	if !strings.Contains(s.Exec, "-lc \"printf") {
		t.Fatalf("expected quoted shell fragment preserved, got %q", s.Exec)
	}
	if strings.Contains(s.Exec, "%u") {
		t.Fatalf("expected freedesktop token stripped from Exec, got %q", s.Exec)
	}
}
