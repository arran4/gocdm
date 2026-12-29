package system

import (
	"context"
	"runtime"
	"strings"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("os.v1", dashboard.Definition{Title: "System", Validate: dashboard.NoArgs, Read: collect}, "os")
}

func collect(_ context.Context, s dashboard.Source, _ []string) []string {
	for _, line := range strings.Split(dashboard.ReadFile(s.Files, "etc/os-release"), "\n") {
		if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return []string{strings.Trim(v, "\"'")}
		}
	}
	return []string{runtime.GOOS}
}
