package cli

import (
	"context"
	"os"

	"golang.org/x/sys/unix"
)

func healthLogindSeat(ctx context.Context) bool { return systemLogind().seatAvailable(ctx) }
func healthPAMThread() (bool, bool)             { return unix.Gettid() == os.Getpid(), true }

func healthAuditSession() (uint32, bool) { return readAuditNumber("/proc/self/sessionid") }
