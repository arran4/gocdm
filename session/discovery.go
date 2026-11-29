package session

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/arran4/gocdm/config"
)

var (
	X11SessionsDir     = "/etc/X11/Sessions"
	XSessionsDir       = "/usr/share/xsessions"
	WaylandSessionsDir = "/usr/share/wayland-sessions"
	ShellsFile         = "/etc/shells"
	discoveryGeteuid   = os.Geteuid
)

var postParseDesktopHooks []func(string, *Discoverer) string

// RegisterPostParseDesktopHook allows external modules (like wayland wrappers) to register hooks to modify the exec command.
func RegisterPostParseDesktopHook(hook func(string, *Discoverer) string) {
	postParseDesktopHooks = append(postParseDesktopHooks, hook)
}

type Session struct {
	Name         string
	Exec         string
	Type         string // "X", "C", or "W" (Wayland)
	Path         string
	DesktopID    string
	DesktopNames []string
	IsShell      bool
}

type Discoverer struct {
	ExecLookPath func(string) (string, error)
	ShellsFile   string
	OpenShells   func(string) (io.ReadCloser, error)
}

func NewDiscoverer() *Discoverer {
	var mu sync.Mutex
	type result struct {
		path string
		err  error
	}
	cache := make(map[string]result)

	return &Discoverer{
		ShellsFile: ShellsFile,
		OpenShells: func(path string) (io.ReadCloser, error) {
			return os.Open(path)
		},
		ExecLookPath: func(file string) (string, error) {
			mu.Lock()
			res, ok := cache[file]
			mu.Unlock()

			if ok {
				return res.path, res.err
			}

			path, err := exec.LookPath(file)
			mu.Lock()
			cache[file] = result{path, err}
			mu.Unlock()
			return path, err
		},
	}
}

func DiscoverSessions(userHome string) ([]Session, error) {
	return NewDiscoverer().Discover(userHome)
}

func (d *Discoverer) Discover(userHome string) ([]Session, error) {
	var sessions []Session
	seen := make(map[string]bool)

	addSession := func(s Session) {
		key := s.Name + "|" + s.Exec
		if !seen[key] {
			sessions = append(sessions, s)
			seen[key] = true
		}
	}

	// 1. User specific sessions (Highest priority)
	if userHome != "" {
		rejectSymlinks := discoveryGeteuid() == 0

		// ~/.xsession, ~/.xinitrc
		userSessions, err := d.discoverUserSessions(userHome, rejectSymlinks)
		if err == nil {
			for _, s := range userSessions {
				addSession(s)
			}
		}

		// ~/.local/share/xsessions
		if !rejectSymlinks || !hasSymlinkComponent(userHome, ".local", "share", "xsessions") {
			localXSessions, err := d.discoverCustomSessionsWithPolicy(filepath.Join(userHome, ".local", "share", "xsessions"), "X", rejectSymlinks)
			if err == nil {
				for _, s := range localXSessions {
					addSession(s)
				}
			}
		}

		// ~/.config/wayland-sessions
		if !rejectSymlinks || !hasSymlinkComponent(userHome, ".config", "wayland-sessions") {
			localWaylandSessions, err := d.discoverCustomSessionsWithPolicy(filepath.Join(userHome, ".config", "wayland-sessions"), "W", rejectSymlinks)
			if err == nil {
				for _, s := range localWaylandSessions {
					addSession(s)
				}
			}
		}
	}

	// 2. System sessions
	// Try /etc/X11/Sessions (Legacy)
	legacySessions, err := d.discoverX11Sessions()
	if err == nil {
		for _, s := range legacySessions {
			addSession(s)
		}
	}

	// Try /usr/share/xsessions
	xSessions, err := d.discoverXSessions()
	if err == nil {
		for _, s := range xSessions {
			addSession(s)
		}
	}

	// Try /usr/share/wayland-sessions
	wSessions, err := d.discoverWaylandSessions()
	if err == nil {
		for _, s := range wSessions {
			addSession(s)
		}
	}

	// Try shell sessions from ShellsFile
	shellSessions, err := d.discoverShellSessions()
	if err == nil {
		for _, s := range shellSessions {
			addSession(s)
		}
	}

	// Sort sessions by name
	sort.SliceStable(sessions, func(i, j int) bool {
		return sessions[i].Name < sessions[j].Name
	})

	return sessions, nil
}

func hasSymlinkComponent(base string, parts ...string) bool {
	cur := base
	for _, p := range parts {
		cur = filepath.Join(cur, p)
		info, err := os.Lstat(cur)
		if err != nil {
			return false
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

func (d *Discoverer) discoverUserSessions(home string, rejectSymlinks bool) ([]Session, error) {
	var sessions []Session

	checkFile := func(filename, name string) {
		path := filepath.Join(home, filename)
		var info os.FileInfo
		var err error
		if rejectSymlinks {
			info, err = os.Lstat(path)
			if err != nil || info.Mode()&os.ModeSymlink != 0 {
				return
			}
		} else {
			info, err = os.Stat(path)
		}
		if err == nil && !info.IsDir() {
			// Check if executable? Usually shells source them, but let's assume if it exists it's runnable via sh
			// Or check execute bit?
			// Standard says .xinitrc is a shell script.
			// Let's assume it's a valid session if it exists.
			// Type X for .xinitrc/.xsession
			sessions = append(sessions, Session{
				Name: name,
				Exec: path,
				Type: "X",
				Path: path,
			})
		}
	}

	checkFile(".xinitrc", "Custom X Session (.xinitrc)")
	checkFile(".xsession", "Custom X Session (.xsession)")

	return sessions, nil
}

func (d *Discoverer) discoverCustomSessions(dir string, sessionType string) ([]Session, error) {
	return d.discoverCustomSessionsWithPolicy(dir, sessionType, false)
}

func (d *Discoverer) discoverCustomSessionsWithPolicy(dir string, sessionType string, rejectSymlinks bool) ([]Session, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var sessions []Session
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".desktop") {
			if rejectSymlinks && entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			wg.Add(1)
			go func(name string) {
				defer wg.Done()
				desktopPath := filepath.Join(dir, name)
				if rejectSymlinks {
					info, err := os.Lstat(desktopPath)
					if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
						return
					}
				}
				session, err := d.parseDesktopFile(desktopPath, sessionType)
				if err == nil {
					mu.Lock()
					sessions = append(sessions, session)
					mu.Unlock()
				}
			}(entry.Name())
		}
	}
	wg.Wait()
	return sessions, nil
}

func (d *Discoverer) discoverX11Sessions() ([]Session, error) {
	dir := X11SessionsDir
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var sessions []Session
	for _, entry := range entries {
		if !entry.IsDir() {
			path := filepath.Join(dir, entry.Name())
			sessions = append(sessions, Session{
				Name: entry.Name(),
				Exec: path,
				Type: "X",
				Path: path,
			})
		}
	}
	return sessions, nil
}

func (d *Discoverer) discoverXSessions() ([]Session, error) {
	return d.discoverCustomSessions(XSessionsDir, "X")
}

func (d *Discoverer) discoverWaylandSessions() ([]Session, error) {
	return d.discoverCustomSessions(WaylandSessionsDir, "W")
}

func (d *Discoverer) discoverShellSessions() ([]Session, error) {
	file, err := d.OpenShells(d.ShellsFile)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var sessions []Session
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Use only the first field to ignore trailing comments/whitespace
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		shellPath := fields[0]

		// Attempt to resolve the shell binary
		if _, err := d.ExecLookPath(shellPath); err != nil {
			continue // Skip invalid shells
		}

		name := filepath.Base(shellPath)

		sessions = append(sessions, Session{
			Name:    name,
			Exec:    shellPath,
			Type:    "C",
			Path:    d.ShellsFile,
			IsShell: true,
		})
	}

	return sessions, scanner.Err()
}

// IsRegisteredShell reports whether rawPath or resolvedPath corresponds to an entry in shellsFile
// (defaulting to ShellsFile /etc/shells when empty), accounting for symlinks such as merged /usr.
func IsRegisteredShell(rawPath, resolvedPath, shellsFile string) bool {
	if shellsFile == "" {
		shellsFile = ShellsFile
	}
	f, err := os.Open(shellsFile)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	resolvedReal := ""
	if resolvedPath != "" {
		if r, err := filepath.EvalSymlinks(resolvedPath); err == nil {
			resolvedReal = r
		} else {
			resolvedReal = resolvedPath
		}
	}
	rawReal := ""
	if rawPath != "" {
		if r, err := filepath.EvalSymlinks(rawPath); err == nil {
			rawReal = r
		}
	}

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		entry := fields[0]
		if entry == rawPath || (resolvedPath != "" && entry == resolvedPath) {
			return true
		}
		if entryReal, err := filepath.EvalSymlinks(entry); err == nil {
			if (resolvedReal != "" && entryReal == resolvedReal) || (rawReal != "" && entryReal == rawReal) {
				return true
			}
		}
	}
	return false
}

// stripFreedesktopExecVariables removes Freedesktop Exec field codes from the command line.
// Some window managers or display managers specify %f, %u, etc., in their .desktop files.
// For a display manager, we generally want to remove these or ignore them.
func stripFreedesktopExecVariables(execCmd string) string {
	vars := []string{"%f", "%F", "%u", "%U", "%i", "%c", "%k"}
	for _, v := range vars {
		execCmd = strings.ReplaceAll(execCmd, v, "")
	}
	// Clean up any double spaces that might have been left behind
	execCmd = strings.Join(strings.Fields(execCmd), " ")
	return execCmd
}

func (d *Discoverer) parseDesktopFile(path string, defaultType string) (Session, error) {
	file, err := os.Open(path)
	if err != nil {
		return Session{}, err
	}
	defer file.Close()

	var execCmd, name, tryExec string
	var desktopNames []string
	var hidden, noDisplay bool
	sawSection := false
	inDesktopEntry := false

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sawSection = true
			inDesktopEntry = line == "[Desktop Entry]"
			continue
		}
		if sawSection && !inDesktopEntry {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		switch {
		case key == "Exec":
			execCmd = value
		case key == "TryExec":
			tryExec = value
		case key == "Name":
			name = value
		case strings.HasPrefix(key, "Name[") && strings.HasSuffix(key, "]") && name == "":
			name = value
		case key == "DesktopNames":
			desktopNames = desktopNames[:0]
			for _, part := range strings.Split(value, ";") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					desktopNames = append(desktopNames, trimmed)
				}
			}
		case key == "Hidden":
			hidden = strings.EqualFold(value, "true")
		case key == "NoDisplay":
			noDisplay = strings.EqualFold(value, "true")
		}
	}

	if hidden || noDisplay {
		return Session{}, fmt.Errorf("session %q is hidden", path)
	}

	if execCmd == "" || name == "" {
		return Session{}, fmt.Errorf("missing Exec or Name")
	}

	execCmd = stripFreedesktopExecVariables(execCmd)

	for _, hook := range postParseDesktopHooks {
		execCmd = hook(execCmd, d)
	}

	// Check TryExec if present
	if tryExec != "" {
		if _, err := d.ExecLookPath(tryExec); err != nil {
			return Session{}, fmt.Errorf("TryExec binary not found: %s", tryExec)
		}
	}

	// Check if executable in Exec exists (if not checked by TryExec)
	// Some Exec lines are complex, e.g. "gnome-session --session=gnome"
	// We only check the first token.
	if tryExec == "" {
		cmdParts, splitErr := config.SplitCommand(execCmd)
		if splitErr != nil {
			cmdParts = strings.Fields(execCmd)
		}
		if len(cmdParts) > 0 {
			bin := cmdParts[0]
			// Only check if it's an absolute path or in PATH
			// Some desktop files use full paths, some use binaries in PATH.
			if _, err := d.ExecLookPath(bin); err != nil {
				return Session{}, fmt.Errorf("executable not found: %s", bin)
			}
		}
	}

	return Session{
		Name:         name,
		Exec:         execCmd,
		Type:         defaultType,
		Path:         path,
		DesktopID:    strings.TrimSuffix(filepath.Base(path), ".desktop"),
		DesktopNames: desktopNames,
	}, nil
}
