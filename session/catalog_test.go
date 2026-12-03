package session

import (
	"bytes"
	"embed"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/arran4/gocdm/internal/commandline"
)

//go:embed testdata/catalog
var catalogFiles embed.FS

func catalogDiscoverer(t *testing.T) (*Discoverer, string) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	user := filepath.Join(home, ".local", "share", "xsessions")
	system := filepath.Join(root, "system")
	for _, source := range []struct{ fixture, target string }{{"user", user}, {"system", system}} {
		if err := os.MkdirAll(source.target, 0700); err != nil {
			t.Fatal(err)
		}
		entries, err := catalogFiles.ReadDir("testdata/catalog/" + source.fixture)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			data, err := catalogFiles.ReadFile("testdata/catalog/" + source.fixture + "/" + entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source.target, entry.Name()), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	discoverer := NewDiscoverer()
	discoverer.X11Dir, discoverer.XSessionsDir, discoverer.WaylandDir, discoverer.ShellsFile = "", system, "", ""
	discoverer.ExecLookPath = func(path string) (string, error) { return path, nil }
	return discoverer, home
}

func TestDiscoveryPrecedenceAndRepeatableTies(t *testing.T) {
	t.Parallel()
	discoverer, home := catalogDiscoverer(t)
	var notices bytes.Buffer
	discoverer.Notices = &notices
	var previous []Session
	for attempt := 0; attempt < 10; attempt++ {
		sessions, err := discoverer.Discover(home)
		if err != nil {
			t.Fatal(err)
		}
		if len(sessions) != 3 || sessions[0].ID != DesktopID(X11, "a.desktop") || sessions[1].ID != DesktopID(X11, "b.desktop") || sessions[2].Name != "User override" {
			t.Fatalf("precedence/order: %+v", sessions)
		}
		if previous != nil && !reflect.DeepEqual(previous, sessions) {
			t.Fatalf("discovery changed between invocations: %+v vs %+v", previous, sessions)
		}
		previous = sessions
	}
	if strings.Count(notices.String(), "Skipping session") != 10 || strings.Contains(notices.String(), "Hidden user entry") {
		t.Fatalf("unexpected notices: %q", notices.String())
	}
}

type discoveryFailureWriter struct{ failure error }

func (writer discoveryFailureWriter) Write([]byte) (int, error) { return 0, writer.failure }

type discoveryFailureReader struct{ failure error }

func (reader discoveryFailureReader) Read([]byte) (int, error) { return 0, reader.failure }

func TestDiscoveryFailuresRemainActionable(t *testing.T) {
	t.Parallel()
	discoverer, home := catalogDiscoverer(t)
	failure := errors.New("notice unavailable")
	discoverer.Notices = discoveryFailureWriter{failure}
	if _, err := discoverer.Discover(home); !errors.Is(err, failure) {
		t.Fatalf("writer failure lost: %v", err)
	}
	discoverer.Notices = io.Discard
	discoverer.XSessionsDir = filepath.Join(discoverer.XSessionsDir, "a.desktop")
	if _, err := discoverer.Discover(""); err == nil || !strings.Contains(err.Error(), "session source") {
		t.Fatalf("non-directory source suppressed: %v", err)
	}
	discoverer.XSessionsDir = ""
	discoverer.ShellsFile = "synthetic-shells"
	discoverer.OpenShells = func(string) (io.ReadCloser, error) { return io.NopCloser(discoveryFailureReader{fs.ErrNotExist}), nil }
	if _, err := discoverer.Discover(""); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "discover shells") {
		t.Fatalf("read failure mistaken for optional absence: %v", err)
	}
	_, err := discoverer.parseDesktopReader(discoveryFailureReader{fs.ErrPermission}, "synthetic.desktop", X11)
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("reader failure lost: %v", err)
	}
}

func TestDesktopReaderPreservesQuotedWhitespace(t *testing.T) {
	t.Parallel()
	file, err := catalogFiles.Open("testdata/catalog/quoted.desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	discoverer := newMockDiscoverer()
	candidate, err := discoverer.parseDesktopReader(file, "quoted.desktop", Wayland)
	if err != nil {
		t.Fatal(err)
	}
	arguments, err := commandline.Split(candidate.Exec)
	if err != nil || !reflect.DeepEqual(arguments, []string{"run-command", "two  spaces"}) {
		t.Fatalf("quoted argv=%q err=%v", arguments, err)
	}
}
