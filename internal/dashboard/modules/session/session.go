package session

import "github.com/arran4/gocdm/internal/dashboard"

func init() {
	dashboard.MustRegister("session.v1", dashboard.Definition{Title: "Session", AccountOnly: true, Presentation: "session", Validate: dashboard.NoArgs}, "session")
}
