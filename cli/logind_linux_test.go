package cli

import (
	"context"
	_ "embed"
	"errors"
	"strings"
	"testing"

	"github.com/arran4/gocdm/session"
)

//go:embed testdata/logind/x11-session.txt
var logindSessionFixture string

func TestGraphicalSessionUsesActualLogindRegistration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, metadata, pamID string
		missing, seated, fail bool
	}{
		{name: "registered", metadata: logindSessionFixture, pamID: "17"},
		{name: "different VT", metadata: strings.Replace(logindSessionFixture, "VTNr=3", "VTNr=9", 1), fail: true},
		{name: "different user", metadata: strings.Replace(logindSessionFixture, "User=1001", "User=0", 1), fail: true},
		{name: "metadata is advisory", metadata: logindSessionFixture},
		{name: "advertised ID does not prove registration", missing: true, seated: true, pamID: "17", fail: true},
		{name: "wrong advertised registration", metadata: logindSessionFixture, pamID: "25", fail: true},
		{name: "alternative seat management", missing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := logindProbe{
				seatFile: func() bool { return tc.seated },
				query: func(_ context.Context, args ...string) (string, error) {
					if args[0] != "show-session" || tc.missing {
						return "", errors.New("unavailable")
					}
					if args[1] != "self" {
						t.Fatal("trusted advertised session ID")
					}
					return tc.metadata, nil
				},
			}
			registered, err := probe.verifySession(context.Background(), LaunchPlan{Kind: session.X11, VT: "3"}, 1001, map[string]string{"XDG_SESSION_ID": tc.pamID})
			if (err != nil) != tc.fail || registered != (!tc.missing && !tc.fail) {
				t.Fatalf("result=%v, want failure=%v", err, tc.fail)
			}
		})
	}
}
