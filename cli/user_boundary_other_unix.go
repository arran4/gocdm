//go:build !linux && !windows

package cli

import (
	"fmt"
	"os"
)

func authenticatedHelperExecutable() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	file, err := (trustedConfigFiles{}).Open(path)
	if err != nil {
		return "", fmt.Errorf("resolve trusted session helper: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	return path, nil
}

func activateConsoleVT(int, int) error {
	return fmt.Errorf("direct-login VT activation is unavailable on this platform")
}
