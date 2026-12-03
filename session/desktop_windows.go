//go:build windows

package session

import "os"

func openDesktopEntry(path string) (*os.File, error) {
	return os.Open(path)
}
