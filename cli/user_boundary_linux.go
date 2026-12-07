//go:build linux

package cli

func authenticatedHelperExecutable() (string, error) {
	// Hold the same executable identity even when the installed pathname is
	// replaced during login. execve opens it after applying child credentials.
	return "/proc/self/exe", nil
}
