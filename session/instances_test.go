package session

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverersHaveIndependentInputs(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"first-shell", "second-shell"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			discoverer := NewDiscoverer()
			discoverer.X11Dir = filepath.Join(root, "absent-x11")
			discoverer.XSessionsDir = filepath.Join(root, "absent-desktops")
			discoverer.WaylandDir = filepath.Join(root, "absent-wayland")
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
