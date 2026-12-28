//go:build linux

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
	"golang.org/x/sys/unix"
)

const dataDirsKey = "XDG_DATA_DIRS"

// Only the authenticated graphical child may consult its own user manager.
// Desktop launchers can import their inherited XDG_DATA_DIRS back into that
// manager, masking paths supplied by environment generators.
func inheritManagerDataDirs(account config.AccountInfo, kind session.Kind, env map[string]string) {
	inheritManagerDataDirsWith(account, kind, env, verifyUserIdentity, queryManagerDataDirs)
}

func inheritManagerDataDirsWith(account config.AccountInfo, kind session.Kind, env map[string]string,
	verify func(config.AccountInfo) error, query func(int, string) (string, error)) {
	if account.UID <= 0 || (kind != session.Wayland && kind != session.X11) || verify(account) != nil {
		return
	}
	if env["XDG_RUNTIME_DIR"] == "" {
		return
	}
	manager, err := query(account.UID, env["XDG_RUNTIME_DIR"])
	if err != nil {
		return
	}
	merged, ok := mergeManagerDataDirs(manager, env[dataDirsKey])
	if ok {
		env[dataDirsKey] = merged
	}
}

func validDataDir(value string) bool {
	return filepath.IsAbs(value) && strings.IndexFunc(value, unicode.IsControl) < 0
}

func mergeManagerDataDirs(manager, pam string) (string, bool) {
	paths := strings.Split(manager, ":")
	for _, p := range paths {
		if !validDataDir(p) {
			return "", false
		}
	}
	seen := make(map[string]bool)
	merged := make([]string, 0, len(paths))
	for _, p := range append(paths, strings.Split(pam, ":")...) {
		if validDataDir(p) && !seen[p] {
			seen[p] = true
			merged = append(merged, p)
		}
	}
	return strings.Join(merged, ":"), true
}

func queryManagerDataDirs(uid int, runtimeDir string) (string, error) {
	// Do not use an inherited D-Bus address or query another account's bus.
	if uid <= 0 || os.Getuid() != uid || os.Geteuid() != uid ||
		verifyRuntimeDirectory(session.Wayland, uid, runtimeDir) != nil ||
		strings.ContainsAny(runtimeDir, ",;=%") || strings.IndexFunc(runtimeDir, unicode.IsControl) >= 0 {
		return "", errors.New("unverified user manager runtime directory")
	}
	socket := filepath.Join(runtimeDir, "bus")
	var info unix.Stat_t
	if unix.Lstat(socket, &info) != nil || info.Mode&unix.S_IFMT != unix.S_IFSOCK || info.Uid != uint32(uid) {
		return "", errors.New("unverified user manager bus")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, binary := range []string{"/usr/bin/busctl", "/bin/busctl"} {
		if _, err := os.Stat(binary); err != nil {
			continue
		}
		command := exec.CommandContext(ctx, binary, "--address=unix:path="+socket,
			"--auto-start=no", "--allow-interactive-authorization=no", "--json=short",
			"get-property", "org.freedesktop.systemd1", "/org/freedesktop/systemd1",
			"org.freedesktop.systemd1.Manager", "Environment")
		command.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
		command.Stderr = io.Discard
		stdout, err := command.StdoutPipe()
		if err != nil {
			return "", err
		}
		if err := command.Start(); err != nil {
			return "", err
		}
		data, readErr := io.ReadAll(io.LimitReader(stdout, maxUserPayload+1))
		_ = stdout.Close()
		waitErr := command.Wait()
		if readErr != nil || waitErr != nil || len(data) > maxUserPayload {
			return "", errors.New("cannot read user manager environment")
		}
		// The manager exposes a read-only Environment property, not a per-key
		// query. Discard all other values here; never log or import them.
		return managerDataDirsFromJSON(data)
	}
	return "", exec.ErrNotFound
}

func managerDataDirsFromJSON(data []byte) (string, error) {
	var reply struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &reply); err != nil || reply.Type != "as" {
		return "", errors.New("invalid user manager environment reply")
	}
	var entries []string
	if err := json.Unmarshal(reply.Data, &entries); err != nil {
		// Some busctl releases wrap the array as the one message argument.
		var wrapped [][]string
		if err := json.Unmarshal(reply.Data, &wrapped); err != nil || len(wrapped) != 1 {
			return "", errors.New("invalid user manager environment data")
		}
		entries = wrapped[0]
	}
	var result string
	found := false
	for _, entry := range entries {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || key != dataDirsKey {
			continue
		}
		if found {
			return "", errors.New("duplicate user manager data paths")
		}
		result, found = value, true
	}
	if !found {
		return "", errors.New("user manager data paths not set")
	}
	return result, nil
}
