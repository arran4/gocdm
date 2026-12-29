package clock

import (
	"context"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("clock.v1", dashboard.Definition{Title: "Clock", Validate: dashboard.NoArgs, Read: collect}, "clock")
}

func collect(_ context.Context, s dashboard.Source, _ []string) []string {
	return []string{s.Now().Format("Mon 02 Jan 15:04")}
}
