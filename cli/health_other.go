//go:build !linux

package cli

import "context"

func healthLogindSeat(context.Context) bool { return false }
func healthPAMThread() (bool, bool)         { return false, false }

func healthAuditSession() (uint32, bool) { return 0, false }
