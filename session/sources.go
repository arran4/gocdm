package session

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const (
	X11SessionsDir     = "/etc/X11/Sessions"
	XSessionsDir       = "/usr/share/xsessions"
	WaylandSessionsDir = "/usr/share/wayland-sessions"
	ShellsFile         = "/etc/shells"
)

type Session struct {
	ID              ID
	Name, Exec      string
	Type            Kind
	Path, DesktopID string
	DesktopNames    []string
	IsShell         bool
}

// Discoverer owns one discovery operation's sources and command capabilities.
// Notices receives escaped diagnostics for invalid optional entries; missing
// optional sources are silent. Filesystem/read failures return errors.
type Discoverer struct {
	X11Dir, XSessionsDir, WaylandDir string
	WaylandWrappers                  []string
	RewriteExec                      func(string, *Discoverer) string
	ExecLookPath                     func(string) (string, error)
	ShellsFile                       string
	OpenShells                       func(string) (io.ReadCloser, error)
	Notices                          io.Writer
	Files                            fs.FS // optional ordinary session filesystem; nil uses the host
}

func NewDiscoverer() *Discoverer {
	return &Discoverer{X11Dir: X11SessionsDir, XSessionsDir: XSessionsDir, WaylandDir: WaylandSessionsDir,
		WaylandWrappers: defaultWaylandWrappers(), RewriteExec: rewriteDesktopCommand,
		ExecLookPath: exec.LookPath, ShellsFile: ShellsFile,
		OpenShells: func(path string) (io.ReadCloser, error) { return os.Open(path) }, Notices: io.Discard}
}

func DiscoverSessions(home string) ([]Session, error) { return NewDiscoverer().Discover(home) }

func (discoverer *Discoverer) readDir(path string) ([]fs.DirEntry, error) {
	if discoverer.Files != nil {
		return fs.ReadDir(discoverer.Files, filepath.ToSlash(path))
	}
	return os.ReadDir(path)
}

func (discoverer *Discoverer) stat(path string) (fs.FileInfo, error) {
	if discoverer.Files != nil {
		return fs.Stat(discoverer.Files, filepath.ToSlash(path))
	}
	return os.Stat(path)
}

func (discoverer *Discoverer) Discover(home string) ([]Session, error) {
	return discoverer.discover(home, os.Geteuid() == 0)
}

func (discoverer *Discoverer) discover(home string, rejectUserSymlinks bool) ([]Session, error) {
	var sessions []Session
	seen := make(map[ID]bool)
	add := func(found []Session) {
		for _, candidate := range found {
			key := candidate.Key()
			if !seen[key] {
				seen[key] = true
				sessions = append(sessions, candidate)
			}
		}
	}
	if home != "" {
		reject := rejectUserSymlinks
		found, err := discoverer.discoverUserSessions(home, reject)
		if err != nil {
			return nil, err
		}
		add(found)
	}
	// A desktop filename and kind identify one logical entry. Higher-priority
	// user sources mask lower sources even when hidden or invalid.
	desktopSeen := make(map[ID]bool)
	type source struct {
		directory string
		kind      Kind
		user      bool
	}
	var sources []source
	if home != "" {
		sources = append(sources, source{filepath.Join(home, ".local", "share", "xsessions"), X11, true}, source{filepath.Join(home, ".config", "wayland-sessions"), Wayland, true})
	}
	sources = append(sources, source{discoverer.XSessionsDir, X11, false}, source{discoverer.WaylandDir, Wayland, false})
	for _, source := range sources {
		reject := source.user && rejectUserSymlinks
		if reject {
			relative, err := filepath.Rel(home, source.directory)
			if err != nil {
				return nil, err
			}
			linked, err := hasSymlinkComponent(home, strings.Split(relative, string(filepath.Separator))...)
			if err != nil {
				return nil, err
			}
			if linked {
				continue
			}
		}
		found, err := discoverer.discoverDesktopSource(source.directory, source.kind, reject, desktopSeen)
		if err != nil {
			return nil, err
		}
		add(found)
	}
	legacy, err := discoverer.discoverX11Sessions()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("discover legacy X11 sessions: %w", err)
	}
	add(legacy)
	shells, err := discoverer.discoverShellSessions()
	if err != nil {
		return nil, fmt.Errorf("discover shells: %w", err)
	}
	add(shells)
	sort.Slice(sessions, func(i, j int) bool {
		if sessions[i].Name != sessions[j].Name {
			return sessions[i].Name < sessions[j].Name
		}
		return sessions[i].Key() < sessions[j].Key()
	})
	return sessions, nil
}

func hasSymlinkComponent(base string, parts ...string) (bool, error) {
	current := base
	for _, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
	}
	return false, nil
}

func (discoverer *Discoverer) discoverUserSessions(home string, reject bool) ([]Session, error) {
	var sessions []Session
	for _, entry := range []struct{ file, name string }{{".xinitrc", "Custom X Session (.xinitrc)"}, {".xsession", "Custom X Session (.xsession)"}} {
		path := filepath.Join(home, entry.file)
		var info os.FileInfo
		var err error
		if reject {
			info, err = os.Lstat(path)
		} else {
			info, err = discoverer.stat(path)
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("inspect user session: %w", err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		sessions = append(sessions, Session{ID: ID("user-script:v1:X:" + entry.file), Name: entry.name, Exec: path, Path: path, Type: X11})
	}
	return sessions, nil
}

func (discoverer *Discoverer) discoverCustomSessions(dir string, kind Kind) ([]Session, error) {
	return discoverer.discoverCustomSessionsWithPolicy(dir, kind, false)
}
func (discoverer *Discoverer) discoverCustomSessionsWithPolicy(dir string, kind Kind, reject bool) ([]Session, error) {
	return discoverer.discoverDesktopSource(dir, kind, reject, make(map[ID]bool))
}

func (discoverer *Discoverer) discoverDesktopSource(dir string, kind Kind, reject bool, seen map[ID]bool) ([]Session, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := discoverer.readDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read session source %q: %w", dir, err)
	}
	var sessions []Session
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".desktop") {
			continue
		}
		key := DesktopID(kind, entry.Name())
		if seen[key] {
			continue
		}
		seen[key] = true
		path := filepath.Join(dir, entry.Name())
		if reject {
			info, err := os.Lstat(path)
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				continue
			}
		}
		candidate, err := discoverer.parseDesktopFile(path, kind)
		if invalid, ok := err.(*unusableDesktop); ok {
			if !invalid.hidden && discoverer.Notices != nil {
				if _, err := fmt.Fprintf(discoverer.Notices, "Skipping session %q: %q\n", path, invalid.Error()); err != nil {
					return nil, fmt.Errorf("write discovery notice: %w", err)
				}
			}
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read session %q: %w", path, err)
		}
		sessions = append(sessions, candidate)
	}
	return sessions, nil
}

func (discoverer *Discoverer) discoverX11Sessions() ([]Session, error) {
	if discoverer.X11Dir == "" {
		return nil, nil
	}
	entries, err := discoverer.readDir(discoverer.X11Dir)
	if err != nil {
		return nil, err
	}
	var sessions []Session
	for _, entry := range entries {
		if !entry.IsDir() {
			path := filepath.Join(discoverer.X11Dir, entry.Name())
			sessions = append(sessions, Session{ID: ID("legacy:v1:X:" + entry.Name()), Name: entry.Name(), Exec: path, Path: path, Type: X11})
		}
	}
	return sessions, nil
}
func (discoverer *Discoverer) discoverShellSessions() (sessions []Session, result error) {
	if discoverer.ShellsFile == "" {
		return nil, nil
	}
	file, err := discoverer.OpenShells(discoverer.ShellsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := file.Close(); err != nil {
			result = errors.Join(result, fmt.Errorf("close shells file: %w", err))
		}
	}()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		path := strings.Fields(line)[0]
		resolved, err := discoverer.ExecLookPath(path)
		if err != nil {
			continue
		}
		if resolved == "" {
			resolved = path
		}
		if canonical, err := filepath.EvalSymlinks(resolved); err == nil {
			resolved = canonical
		}
		sessions = append(sessions, Session{ID: ID("shell:v1:C:" + filepath.Clean(resolved) + ":" + filepath.Base(path)), Name: filepath.Base(path), Exec: path, Path: discoverer.ShellsFile, Type: Console, IsShell: true})
	}
	return sessions, scanner.Err()
}
