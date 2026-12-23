package session

import (
	"fmt"
	"testing"
	"testing/fstest"
)

func BenchmarkDiscoverSessions(b *testing.B) {
	files := fstest.MapFS{}
	for i := 0; i < 100; i++ {
		content := fmt.Sprintf(scenarioFixture(b, "benchmark-discovery.desktop.tmpl"), i)
		files[fmt.Sprintf("sessions/bench%d.desktop", i)] = &fstest.MapFile{Data: []byte(content)}
	}
	d := newMockDiscoverer()
	d.Files = files
	d.XSessionsDir, d.X11Dir, d.WaylandDir, d.ShellsFile = "sessions", "", "", ""
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sessions, err := d.Discover("")
		if err != nil || len(sessions) != 100 {
			b.Fatalf("expected 100 sessions: got %d, %v", len(sessions), err)
		}
	}
}
