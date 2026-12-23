//go:build !windows

package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
)

func TestBriefingAcknowledgementFollowsExactMOTD(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("preference writes deliberately unavailable as root")
	}
	home := t.TempDir()
	motd := filepath.Join(home, "motd-fixture")
	xdg := filepath.Join(home, "xdg-state")
	request := userLaunchRequest{
		Account:     config.AccountInfo{Username: "fixture", HomeDir: home, UID: os.Geteuid()},
		Choice:      SessionChoice{Config: &config.Config{LoginBriefing: "motd"}},
		Environment: []string{"XDG_STATE_HOME=" + xdg},
	}
	state := filepath.Join(xdg, "gocdm", motdStateFile)
	for _, step := range []struct {
		name, text               string
		present, dismiss, cancel bool
	}{
		{"first login", "Notice\n", true, false, false},
		{"can cancel without ack", "Notice\n", true, true, true},
		{"still visible after cancel", "Notice\n", true, true, false},
		{"unchanged exact bytes suppressed", "Notice\n", false, false, false},
		{"changed bytes redisplay", "Notice\n\n", true, false, false},
		{"empty notice omitted", "\t\n", false, false, false},
	} {
		t.Run(step.name, func(t *testing.T) {
			if err := os.WriteFile(motd, []byte(step.text), 0600); err != nil {
				t.Fatal(err)
			}
			called := false
			err := showAuthenticatedBriefing(request, motd, func(lines []string, dismissible bool, _ ...any) (bool, error) {
				called = true
				if !dismissible || len(lines) != 1 || !strings.Contains(lines[0], "Notice") {
					t.Fatalf("unexpected briefing: %q (dismissible=%t)", lines, dismissible)
				}
				if step.cancel {
					return true, dialog.ErrCancelled
				}
				return step.dismiss, nil
			}, io.Discard)
			if called != step.present || errors.Is(err, dialog.ErrCancelled) != step.cancel || (err != nil && !step.cancel) {
				t.Fatalf("shown=%t; err=%v", called, err)
			}
			if step.dismiss && !step.cancel {
				info, err := os.Stat(state)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatalf("state should be a private file: %v, %v", info, err)
				}
			}
		})
	}
}

func TestMOTDStateRejectsSymlink(t *testing.T) {
	uid := os.Geteuid()
	if uid == 0 {
		t.Skip("preference writes deliberately unavailable as root")
	}
	home := t.TempDir()
	target := filepath.Join(home, "untouched")
	if err := os.WriteFile(target, []byte("caller data"), 0600); err != nil {
		t.Fatal(err)
	}
	fd, err := openBriefingStateDir(home, "", uid)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	p := filepath.Join(home, ".local", "state", "gocdm", motdStateFile)
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	if readMOTDAck(fd, uid) != "" || writeMOTDAck(fd, uid, strings.Repeat("b", 64)) == nil {
		t.Fatal("symlink was accepted")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "caller data" {
		t.Fatalf("symlink target changed: %q, %v", data, err)
	}
}
