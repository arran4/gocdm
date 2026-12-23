package session

import (
	"io"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDiscoverersHaveIndependentInputs(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"first-shell", "second-shell"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			discoverer := NewDiscoverer()
			discoverer.Files = fstest.MapFS{}
			discoverer.X11Dir = "absent-x11"
			discoverer.XSessionsDir = "absent-desktops"
			discoverer.WaylandDir = "absent-wayland"
			discoverer.ShellsFile = name
			discoverer.OpenShells = func(path string) (io.ReadCloser, error) {
				if path != name {
					t.Fatalf("foreign shells path %q", path)
				}
				return io.NopCloser(strings.NewReader(name)), nil
			}
			discoverer.ExecLookPath = func(path string) (string, error) {
				if path != name {
					t.Fatalf("foreign executable %q", path)
				}
				return path, nil
			}
			sessions, err := discoverer.Discover("")
			if err != nil || len(sessions) != 1 || sessions[0].Name != name || !sessions[0].IsShell {
				t.Fatalf("sessions=%+v err=%v", sessions, err)
			}
		})
	}
}
