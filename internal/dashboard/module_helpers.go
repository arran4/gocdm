package dashboard

import (
	"fmt"
	"io"
	"io/fs"
	"strings"
	"unicode"
)

// NoArgs validates providers that accept no arguments.
func NoArgs(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("takes no arguments")
	}
	return nil
}

// Names validates simple, bounded sensor and service selectors.
func Names(args []string) error {
	for _, a := range args {
		if len(a) > 128 || !namePattern.MatchString(a) {
			return fmt.Errorf("invalid selector %q", a)
		}
	}
	return nil
}

// ReadFile reads a bounded file from an injected filesystem.
func ReadFile(root fs.FS, name string) string {
	if root == nil {
		return ""
	}
	file, err := root.Open(name)
	if err != nil {
		return ""
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64*1024+1))
	if err != nil || len(data) > 64*1024 {
		return ""
	}
	return string(data)
}

// CleanLine removes control and formatting characters before display.
func CleanLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}
