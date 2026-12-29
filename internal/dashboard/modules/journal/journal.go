package journal

import (
	"context"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("journal.kernel.v1", dashboard.Definition{Title: "Kernel messages", AccountOnly: true, Validate: dashboard.NoArgs, Read: collect(true)}, "journal")
	dashboard.MustRegister("journal.system.v1", dashboard.Definition{Title: "System journal", AccountOnly: true, Validate: dashboard.NoArgs, Read: collect(false)}, "system-log")
}

func collect(kernel bool) func(context.Context, dashboard.Source, []string) []string {
	return func(ctx context.Context, s dashboard.Source, _ []string) []string {
		if s.Account == "" || s.Journal == nil {
			return nil
		}
		return s.Journal(ctx, kernel)
	}
}
