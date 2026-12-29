package motd

import "github.com/arran4/gocdm/internal/dashboard"

func init() {
	dashboard.MustRegister("motd.v1", dashboard.Definition{Title: "Message of the day", AccountOnly: true, Presentation: "motd", Validate: dashboard.NoArgs}, "motd")
}
