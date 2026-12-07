//go:build linux && !nopam

package main

import (
	"os"
	"runtime"
)

func init() {
	// main inherits the startup OS thread when init locks it. Direct login
	// must keep PAM and its child fork on this thread because Linux audit
	// identity belongs to the task writing /proc/self/loginuid. Only root
	// can use direct login. The executable exits after each login lifecycle.
	if os.Getuid() == 0 && os.Geteuid() == 0 {
		runtime.LockOSThread()
	}
}
