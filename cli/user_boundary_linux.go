//go:build linux

package cli

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func authenticatedHelperExecutable() (string, error) {
	// Hold the same executable identity even when the installed pathname is
	// replaced during login. execve opens it after applying child credentials.
	return "/proc/self/exe", nil
}

func activateConsoleVT(fd, vt int) error {
	const vtActivate = 0x5606 // Linux uapi/linux/vt.h
	if err := unix.IoctlSetInt(fd, vtActivate, vt); err != nil {
		return fmt.Errorf("activate VT %d: %w", vt, err)
	}
	return nil
}
