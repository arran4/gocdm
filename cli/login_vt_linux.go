package cli

import (
	"fmt"
	"strconv"

	"golang.org/x/sys/unix"
)

func verifyLoginVT(streams Streams, number string) error {
	fd := int(streams.In.(interface{ Fd() uintptr }).Fd())
	vt, _ := strconv.Atoi(number)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("inspect login terminal: %w", err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFCHR || unix.Major(st.Rdev) != 4 || unix.Minor(st.Rdev) != uint32(vt) {
		return fmt.Errorf("login terminal descriptor is not Linux VT%s", number)
	}
	session, err := unix.Getsid(0)
	if err != nil {
		return fmt.Errorf("identify login process session: %w", err)
	}
	owner, err := unix.IoctlGetInt(fd, unix.TIOCGSID)
	if err != nil || owner != session {
		return fmt.Errorf("tty%s is not owned by the current login process session", number)
	}
	group, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	if err != nil || group != unix.Getpgrp() {
		return fmt.Errorf("tty%s foreground is occupied by another process group", number)
	}
	// Interactive output and input must refer to the same device. Stderr
	// can be sent separately to the service journal.
	out, ok := streams.Out.(interface{ Fd() uintptr })
	if !ok {
		return fmt.Errorf("direct login requires output on tty%s", number)
	}
	var peer unix.Stat_t
	if err := unix.Fstat(int(out.Fd()), &peer); err != nil || peer.Mode&unix.S_IFMT != unix.S_IFCHR || peer.Rdev != st.Rdev {
		return fmt.Errorf("direct login requires input and output on tty%s", number)
	}
	return nil
}
