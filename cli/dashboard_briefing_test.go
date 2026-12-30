package cli

import (
	"testing"

	"github.com/arran4/gocdm/internal/dashboard"
)

func TestDashboardBriefingsRespectExplicitOverflow(t *testing.T) {
	motd := dashboard.Resolved{Definition: dashboard.Definition{Presentation: "motd"}}
	greeting := dashboard.Resolved{Definition: dashboard.Definition{Presentation: "greeting"}}
	for _, tc := range []struct {
		name, legacy                string
		configured                  bool
		selection, overflow         []dashboard.Resolved
		wantSelection, wantOverflow string
	}{
		{"legacy fallback", "greeting motd", false, nil, nil, "greeting motd", "greeting motd"},
		{"selection only", "greeting motd", true, []dashboard.Resolved{greeting, motd}, nil, "greeting motd", ""},
		{"overflow only", "greeting motd", true, nil, []dashboard.Resolved{motd}, "", "motd"},
		{"explicit overlap", "none", true, []dashboard.Resolved{greeting, motd}, []dashboard.Resolved{motd}, "greeting motd", "motd"},
		{"legacy additional overflow", "none", false, nil, []dashboard.Resolved{motd}, "none", "motd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selection, overflow := dashboardBriefings(tc.legacy, tc.configured, tc.selection, tc.overflow)
			if selection != tc.wantSelection || overflow != tc.wantOverflow {
				t.Fatalf("selection=%q overflow=%q; want %q %q", selection, overflow, tc.wantSelection, tc.wantOverflow)
			}
		})
	}
}
