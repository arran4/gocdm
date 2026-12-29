package lastlogin

import (
	"context"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("last-login.v1", dashboard.Definition{Title: "Last login", AccountOnly: true, Validate: dashboard.NoArgs, Read: collect(1)}, "last-login")
	dashboard.MustRegister("last-logins.v1", dashboard.Definition{Title: "Recent logins", AccountOnly: true, Validate: dashboard.NoArgs, Read: collect(5)}, "last-logins")
}

func collect(n int) func(context.Context, dashboard.Source, []string) []string {
	return func(ctx context.Context, s dashboard.Source, _ []string) []string {
		if s.Account == "" || s.History == nil {
			return nil
		}
		return s.History(ctx, s.Account, n)
	}
}
