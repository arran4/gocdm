//go:build !windows

package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/arran4/gocdm/config"
	"golang.org/x/sys/unix"
)

// TTYCleanup restores original TTY ownership and permissions after a supervised session exits.
type TTYCleanup func() error

func noopTTYCleanup() error { return nil }

func detectCurrentVT() string { return currentVTFromContext(defaultProcessContext()) }

func prepareTTYForAccount(acct *config.AccountInfo) (TTYCleanup, string, error) {
	return prepareTTYForInput(acct, os.Stdin)
}

func prepareTTYForInput(acct *config.AccountInfo, input io.Reader) (TTYCleanup, string, error) {
	file, ok := input.(interface{ Fd() uintptr })
	if !ok {
		return noopTTYCleanup, "", nil
	}
	fd := int(file.Fd())
	ttyPath, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	if err != nil || !isSecureTTYPath(ttyPath) {
		return noopTTYCleanup, detectCurrentVT(), nil
	}

	vt := strings.TrimPrefix(ttyPath, "/dev/tty")
	if os.Geteuid() != 0 || acct == nil || !validVT(vt) {
		return noopTTYCleanup, vt, nil
	}

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return noopTTYCleanup, vt, fmt.Errorf("fstat tty fd %d (%s): %w", fd, ttyPath, err)
	}
	if (uint32(st.Mode) & uint32(unix.S_IFMT)) != uint32(unix.S_IFCHR) {
		return noopTTYCleanup, vt, fmt.Errorf("stdin tty %s is not a character device", ttyPath)
	}
	if runtime.GOOS == "linux" {
		number, _ := strconv.Atoi(vt)
		if unix.Major(uint64(st.Rdev)) != 4 || unix.Minor(uint64(st.Rdev)) != uint32(number) {
			return noopTTYCleanup, vt, fmt.Errorf("descriptor is not Linux VT %s", vt)
		}
	}
	origUID := int(st.Uid)
	origGID := int(st.Gid)
	origMode := uint32(st.Mode) & 0o7777

	ttyGID := acct.GID
	if grp, err := user.LookupGroup("tty"); err == nil {
		if parsedGID, convErr := strconv.Atoi(grp.Gid); convErr == nil && parsedGID >= 0 {
			ttyGID = parsedGID
		}
	}

	if err := unix.Fchown(fd, acct.UID, ttyGID); err != nil {
		return noopTTYCleanup, vt, fmt.Errorf("fchown tty %s: %w", ttyPath, err)
	}
	if err := unix.Fchmod(fd, 0o620); err != nil {
		return noopTTYCleanup, vt, errors.Join(fmt.Errorf("fchmod tty %s: %w", ttyPath, err), unix.Fchown(fd, origUID, origGID))
	}

	var once sync.Once
	cleanup := func() error {
		var restoreErr error
		once.Do(func() {
			restoreErr = errors.Join(
				unix.Fchown(fd, origUID, origGID),
				unix.Fchmod(fd, origMode),
			)
		})
		return restoreErr
	}
	return cleanup, vt, nil
}
