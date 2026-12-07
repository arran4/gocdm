//go:build linux && !nopam

package cli

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

func lockPAMThread() (func(), error) {
	runtime.LockOSThread()
	if unix.Gettid() != os.Getpid() {
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("direct PAM login must run on the startup OS thread (use the gocdm executable)")
	}
	return runtime.UnlockOSThread, nil
}
