//go:build !nowaylandwrappers

package session

import "strings"

const PlasmaWaylandWrapperPath = "/usr/libexec/plasma-dbus-run-session-if-needed"

func defaultWaylandWrappers() []string {
	return []string{PlasmaWaylandWrapperPath,
		"/usr/lib64/libexec/plasma-dbus-run-session-if-needed",
		"/usr/lib/plasma-dbus-run-session-if-needed", "plasma-dbus-run-session-if-needed"}
}

func rewriteDesktopCommand(command string, discoverer *Discoverer) string {
	return ApplyWaylandWrappers(command, discoverer)
}

// ApplyWaylandWrappers modifies the exec command to include necessary wrappers
// (like the SDDM dbus/logind wrapper for KDE Plasma) without double-wrapping
// Plasma 6 desktop entries that already include it or dbus-run-session.
func ApplyWaylandWrappers(execCmd string, d *Discoverer) string {
	if !strings.Contains(execCmd, "startplasma-wayland") {
		return execCmd
	}
	if strings.Contains(execCmd, "plasma-dbus-run-session-if-needed") || strings.Contains(execCmd, "dbus-run-session") {
		return execCmd
	}

	for _, candidate := range d.WaylandWrappers {
		if resolved, err := d.ExecLookPath(candidate); err == nil {
			if resolved != "" {
				return resolved + " " + execCmd
			}
			return candidate + " " + execCmd
		}
	}
	return execCmd
}
