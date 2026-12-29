package greeting

import "github.com/arran4/gocdm/internal/dashboard"

func init() {
	dashboard.MustRegister("greeting.v1", dashboard.Definition{Title: "Welcome", AccountOnly: true, Presentation: "greeting", Validate: dashboard.NoArgs}, "greeting")
}
