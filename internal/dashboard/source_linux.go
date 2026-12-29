//go:build linux

package dashboard

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func HostSource() Source {
	return Source{Files: os.DirFS("/"), Now: time.Now, Wait: func(ctx context.Context) bool {
		t := time.NewTimer(150 * time.Millisecond)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}, Disk: func(p string) (uint64, uint64, error) {
		var s unix.Statfs_t
		if err := unix.Statfs(p, &s); err != nil {
			return 0, 0, err
		}
		return uint64(s.Blocks), uint64(s.Bavail), nil
	}, History: func(ctx context.Context, account string, n int) []string {
		var out []string
		for _, line := range queryLines(ctx, "/usr/bin/last", "-n", strconv.Itoa(n), "--", account) {
			fields := strings.Fields(line)
			if len(fields) > 0 && fields[0] == account {
				out = append(out, line)
			}
		}
		return out
	}, Journal: func(ctx context.Context, kernel bool) []string {
		args := []string{"-n", "8", "--no-pager", "--quiet", "-o", "short-monotonic"}
		if kernel {
			args = append([]string{"-k"}, args...)
		}
		lines := queryLines(ctx, "/usr/bin/journalctl", args...)
		for i, line := range lines {
			r := []rune(line)
			if len(r) > 72 {
				lines[i] = string(r[:71]) + "…"
			}
		}
		return lines
	}, Service: func(ctx context.Context, unit string) (string, error) {
		// Only status queries; no shell or unit actions. Unit selectors are
		// validated before this boundary. An unavailable systemd bus is omitted.
		ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", "show", "--no-pager", "--property=ActiveState", "--value", "--", unit)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
		b, e := cmd.Output()
		if e != nil || len(b) > 128 {
			return "", e
		}
		return strings.TrimSpace(string(b)), nil
	}}
}

func queryLines(parent context.Context, binary string, args ...string) []string {
	ctx, cancel := context.WithTimeout(parent, 750*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return nil
	}
	if e = cmd.Start(); e != nil {
		return nil
	}
	data, e := io.ReadAll(io.LimitReader(pipe, 16*1024+1))
	if e != nil || len(data) > 16*1024 {
		cancel()
		_ = pipe.Close()
		_ = cmd.Wait()
		return nil
	}
	if cmd.Wait() != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "wtmp begins") {
			out = append(out, line)
		}
	}
	return out
}
