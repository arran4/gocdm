//go:build !windows

package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/sys/unix"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
)

type memoryBriefingState struct{ ack string }

func (state *memoryBriefingState) read() string              { return state.ack }
func (state *memoryBriefingState) write(digest string) error { state.ack = digest; return nil }
func (*memoryBriefingState) close()                          {}

func TestBriefingAcknowledgementFollowsExactMOTD(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{}
	state := &memoryBriefingState{}
	request := userLaunchRequest{
		Account:     config.AccountInfo{Username: "fixture", HomeDir: "/home/fixture", UID: 1234},
		Choice:      SessionChoice{Config: &config.Config{LoginBriefing: "motd"}},
		Environment: []string{"XDG_STATE_HOME=/state/fixture"},
	}
	openState := func(home, xdg string, uid int) (briefingState, error) {
		if home != "/home/fixture" || xdg != "/state/fixture" || uid != 1234 {
			t.Fatalf("unexpected state location or identity: %q, %q, %d", home, xdg, uid)
		}
		return state, nil
	}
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
			files["etc/motd"] = &fstest.MapFile{Data: []byte(step.text)}
			prior := state.ack
			called := false
			err := showAuthenticatedBriefing(request, briefingDependencies{
				files: files, openState: openState, warnings: io.Discard,
				show: func(lines []string, dismissible bool, _ ...any) (bool, error) {
					called = true
					if !dismissible || len(lines) != 1 || !strings.Contains(lines[0], "Notice") {
						t.Fatalf("unexpected briefing: %q (dismissible=%t)", lines, dismissible)
					}
					if step.cancel {
						return true, dialog.ErrCancelled
					}
					return step.dismiss, nil
				},
			})
			if called != step.present || errors.Is(err, dialog.ErrCancelled) != step.cancel || (err != nil && !step.cancel) {
				t.Fatalf("shown=%t; err=%v", called, err)
			}
			if changed := state.ack != prior; changed != (step.dismiss && !step.cancel) {
				t.Fatalf("preference changed=%t after dismiss=%t, cancel=%t", changed, step.dismiss, step.cancel)
			}
		})
	}
}

func TestMOTDStateOSPermissionsAndSymlink(t *testing.T) {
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
	if err := writeMOTDAck(fd, uid, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %o; want 0600", info.Mode().Perm())
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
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

func TestInlineMOTDReceiptRevalidatedAfterPAM(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                       string
		actualText, actualHome     string
		dismiss, wantShow, wantAck bool
	}{
		{"accepted preview", "Notice", "/state/fixture", true, false, true},
		{"no dismissal", "Notice", "/state/fixture", false, false, false},
		{"PAM changed XDG state", "Notice", "/state/other", true, true, false},
		{"MOTD changed", "New notice", "/state/fixture", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := fstest.MapFS{"etc/motd": &fstest.MapFile{Data: []byte("Notice")}}
			account := config.AccountInfo{Username: "fixture", HomeDir: "/home/fixture", UID: 1234}
			state := &memoryBriefingState{}
			open := func(home, xdg string, uid int) (briefingState, error) { return state, nil }
			preview := prepareLoginMOTD(account, "/state/fixture", files, open)
			if preview.Text != "Notice" || !preview.CanDismiss || state.ack != "" {
				t.Fatalf("preview = %+v, ack = %q", preview, state.ack)
			}
			cfg := &config.Config{LoginBriefing: "greeting session motd"}
			receipt := makeBriefingReceipt(cfg, preview, tc.dismiss)
			files["etc/motd"] = &fstest.MapFile{Data: []byte(tc.actualText)}
			called := false
			err := showAuthenticatedBriefing(userLaunchRequest{Account: account,
				Choice:      SessionChoice{Config: cfg, Briefing: receipt},
				Environment: []string{"XDG_STATE_HOME=" + tc.actualHome}},
				briefingDependencies{files: files, openState: open, warnings: io.Discard,
					show: func(lines []string, canDismiss bool, _ ...any) (bool, error) {
						called = true
						if len(lines) != 1 || !strings.Contains(lines[0], tc.actualText) {
							t.Fatalf("unexpected residual briefing %q", lines)
						}
						return false, nil
					}})
			if err != nil || called != tc.wantShow || (state.ack != "") != tc.wantAck {
				t.Fatalf("err=%v show=%v ack=%q", err, called, state.ack)
			}
			if tc.wantAck {
				if again := prepareLoginMOTD(account, "/state/fixture", files, open); again.Text != "" {
					t.Fatalf("acknowledged MOTD shown again: %+v", again)
				}
			}
		})
	}
}

func TestInlineMOTDUnavailableStateDoesNotDismiss(t *testing.T) {
	files := fstest.MapFS{"etc/motd": &fstest.MapFile{Data: []byte("Notice")}}
	account := config.AccountInfo{Username: "fixture", HomeDir: "/home/fixture", UID: 1234}
	cfg := &config.Config{LoginBriefing: "motd"}
	if preview := previewLoginMOTD(account, cfg, nil); preview.Text != "" {
		t.Fatalf("unverified state context unexpectedly produced preview: %+v", preview)
	}
	open := func(string, string, int) (briefingState, error) { return nil, os.ErrPermission }
	preview := prepareLoginMOTD(account, "", files, open)
	if preview.Text != "Notice" || preview.CanDismiss {
		t.Fatalf("unwritable state preview = %+v", preview)
	}
	if makeBriefingReceipt(cfg, preview, true).DismissMOTD {
		t.Fatal("unavailable state accepted dismissal")
	}
}
