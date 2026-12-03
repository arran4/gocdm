package session

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkDiscoverSessions(b *testing.B) {
	tmpDir, err := os.MkdirTemp("", "cdm-bench")
	if err != nil {
		b.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	xsessionsDir := filepath.Join(tmpDir, "usr", "share", "xsessions")
	if err := os.MkdirAll(xsessionsDir, 0755); err != nil {
		b.Fatal(err)
	}

	// Create 100 dummy desktop files
	for i := 0; i < 100; i++ {
		content := fmt.Sprintf(scenarioFixture(b, "benchmark-discovery.desktop.tmpl"), i)
		_ = os.WriteFile(filepath.Join(xsessionsDir, fmt.Sprintf("bench%d.desktop", i)), []byte(content), 0644)
	}

	d := NewDiscoverer()
	d.XSessionsDir = xsessionsDir
	d.X11Dir = filepath.Join(tmpDir, "absent-x11")
	d.WaylandDir = filepath.Join(tmpDir, "absent-wayland")
	d.OpenShells = func(string) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("")), nil }
	d.ExecLookPath = func(path string) (string, error) { return path, nil }
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = d.Discover(filepath.Join(tmpDir, "absent-home"))
	}
}
