package dialog

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Only Linux's numbered local VTs have a meaningful tty0/active. SSH,
// pseudo terminals, and redirected stdin must not trigger this recovery path.
func localVTName() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	input, err := os.Readlink("/proc/self/fd/" + strconv.FormatUint(uint64(os.Stdin.Fd()), 10))
	if err != nil || filepath.Dir(input) != "/dev" {
		return ""
	}
	name := filepath.Base(input)
	number, ok := strings.CutPrefix(name, "tty")
	if !ok {
		return ""
	}
	n, err := strconv.Atoi(number)
	if err != nil || n <= 0 || strconv.Itoa(n) != number {
		return ""
	}
	return name
}

func activeLinuxVT() string {
	raw, err := os.ReadFile("/sys/class/tty/tty0/active")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func returnedToVT(local, previous, current string) bool {
	return local != "" && previous != "" && previous != local && current == local
}
