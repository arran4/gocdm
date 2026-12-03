//go:build !windows

package session

import (
	"os"

	"golang.org/x/sys/unix"
)

func openDesktopEntry(path string) (*os.File, error) {
	// The final descriptor is checked by the parser. Nonblocking open keeps
	// a path replaced by a named pipe from stalling session discovery.
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}
