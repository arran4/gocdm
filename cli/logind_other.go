//go:build !linux

package cli

import "context"

func verifyGraphicalLogin(context.Context, LaunchPlan, int, []string) (graphicalSessionState, error) {
	return graphicalSessionState{}, nil
}
