//go:build linux && !nopam

package cli

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// PinPAMStartupThread is called by the executable's init so its main
// goroutine inherits the leader thread. A direct PAM login must write the
// audit identity and fork from that thread. The executable ends after one
// login lifecycle. Ordinary unprivileged invocations need no pin.
func PinPAMStartupThread() {
	if os.Getuid() == 0 && os.Geteuid() == 0 {
		runtime.LockOSThread()
	}
}

func lockPAMThread() (func(), error) {
	runtime.LockOSThread()
	if unix.Gettid() != os.Getpid() {
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("direct PAM login must run on the startup OS thread (use the gocdm executable)")
	}
	return runtime.UnlockOSThread, nil
}
