package session

import (
	"fmt"
	"testing"
	"testing/fstest"
)

func BenchmarkDiscoverCustomSessions(b *testing.B) {
	files := fstest.MapFS{}
	for i := 0; i < 50; i++ {
		content := fmt.Sprintf(scenarioFixture(b, "benchmark.desktop.tmpl"), i)
		files[fmt.Sprintf("sessions/session%d.desktop", i)] = &fstest.MapFile{Data: []byte(content)}
	}
	d := newMockDiscoverer()
	d.Files = files

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sessions, err := d.discoverCustomSessions("sessions", X11)
		if err != nil {
			b.Fatal(err)
		}
		if len(sessions) != 50 {
			b.Fatalf("expected 50 sessions, got %d", len(sessions))
		}
	}
}
