package session

import (
	"bufio"
	"errors"
	"fmt"
	"github.com/arran4/gocdm/internal/commandline"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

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
	// Preserve whitespace inside quoted arguments; the tokenizer handles gaps.
	execCmd = strings.TrimSpace(execCmd)
	return execCmd
}

type unusableDesktop struct {
	cause  error
	hidden bool
}

func (err *unusableDesktop) Error() string { return err.cause.Error() }
func (err *unusableDesktop) Unwrap() error { return err.cause }

func (d *Discoverer) openDesktop(path string) (fs.File, error) {
	if d.Files != nil {
		return d.Files.Open(filepath.ToSlash(path))
	}
	return openDesktopEntry(path)
}

func (d *Discoverer) parseDesktopFile(path string, defaultType Kind) (candidate Session, result error) {
	file, err := d.openDesktop(path)
	if err != nil {
		return Session{}, err
	}
	defer func() {
		if err := file.Close(); err != nil {
			result = errors.Join(result, fmt.Errorf("close desktop entry: %w", err))
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return Session{}, err
	}
	if !info.Mode().IsRegular() {
		return Session{}, &unusableDesktop{cause: fmt.Errorf("desktop entry is not a regular file")}
	}
	return d.parseDesktopReader(file, path, defaultType)
}

func (d *Discoverer) parseDesktopReader(reader io.Reader, path string, defaultType Kind) (Session, error) {
	if _, err := defaultType.XDGType(); err != nil {
		return Session{}, err
	}
	var execCmd, name, tryExec string
	var desktopNames []string
	var hidden, noDisplay bool
	sawSection := false
	inDesktopEntry := false

	scanner := bufio.NewScanner(reader)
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

	if err := scanner.Err(); err != nil {
		return Session{}, fmt.Errorf("scan desktop entry: %w", err)
	}
	if hidden || noDisplay {
		return Session{}, &unusableDesktop{cause: fmt.Errorf("session is hidden"), hidden: true}
	}

	if execCmd == "" || name == "" {
		return Session{}, &unusableDesktop{cause: fmt.Errorf("missing Exec or Name")}
	}

	execCmd = stripFreedesktopExecVariables(execCmd)

	if d.RewriteExec != nil {
		execCmd = d.RewriteExec(execCmd, d)
	}

	arguments, err := commandline.Split(execCmd)
	if err != nil {
		return Session{}, &unusableDesktop{cause: fmt.Errorf("invalid Exec: %w", err)}
	}
	if len(arguments) == 0 || arguments[0] == "" {
		return Session{}, &unusableDesktop{cause: fmt.Errorf("Exec has no command")}
	}
	executable := arguments[0]
	if tryExec != "" {
		executable = tryExec
	}
	if _, err := d.ExecLookPath(executable); err != nil {
		return Session{}, &unusableDesktop{cause: fmt.Errorf("session executable %q: %w", executable, err)}
	}

	return Session{
		ID:           DesktopID(defaultType, path),
		Name:         name,
		Exec:         execCmd,
		Type:         defaultType,
		Path:         path,
		DesktopID:    strings.TrimSuffix(filepath.Base(path), ".desktop"),
		DesktopNames: desktopNames,
	}, nil
}
