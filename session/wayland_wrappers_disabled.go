//go:build nowaylandwrappers

package session

func defaultWaylandWrappers() []string                           { return nil }
func rewriteDesktopCommand(command string, _ *Discoverer) string { return command }
