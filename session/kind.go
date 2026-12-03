package session

import (
	"fmt"
	"strings"
)

// Kind is the session vocabulary shared by discovery, launch and environment.
type Kind string

const (
	Console Kind = "C"
	X11     Kind = "X"
	Wayland Kind = "W"
)

// ParseKind accepts legacy C/W/X tokens and their explicit descriptive names.
// Arbitrary prefixes are rejected rather than choosing an unrelated launch path.
func ParseKind(raw string) (Kind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "c", "console", "tty":
		return Console, nil
	case "w", "wayland":
		return Wayland, nil
	case "x", "x11":
		return X11, nil
	default:
		return "", fmt.Errorf("unsupported session kind %q (expected C, W or X)", raw)
	}
}

// XDGType returns the authoritative XDG session type, rejecting invalid kinds.
func (kind Kind) XDGType() (string, error) {
	switch kind {
	case Console:
		return "tty", nil
	case X11:
		return "x11", nil
	case Wayland:
		return "wayland", nil
	default:
		return "", fmt.Errorf("unsupported session kind %q", kind)
	}
}
