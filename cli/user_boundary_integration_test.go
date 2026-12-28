//go:build linux && kernel_integration

package cli

import (
	"bytes"
	"context"
	"embed"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/internal/dashboard"
	"github.com/arran4/gocdm/session"
	"golang.org/x/sys/unix"
)

//go:embed testdata/user-boundary/*
var boundaryFixtures embed.FS

// TestMain lets the isolated test binary use the same helper entry point as
// the compiled CLI while the parent asserts the kernel credential transition.
func TestMain(m *testing.M) {
	if code, handled := InternalUserOperation(); handled {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

type boundaryFixture struct {
	root, home, bin string
	account         config.AccountInfo
}

func newBoundaryFixture(t *testing.T) boundaryFixture {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("requires actual root and setuid capability in an isolated test environment")
	}
	root := t.TempDir()
	for _, dir := range []string{filepath.Dir(root), root} {
		if err := os.Chmod(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	home := filepath.Join(root, "home")
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	account := config.AccountInfo{Username: "fixture", HomeDir: home, Shell: "/bin/sh", UID: 65534, GID: 65534, Groups: []int{65534, 65533}}
	for _, dir := range []string{home, bin} {
		if err := os.Chown(dir, account.UID, account.GID); err != nil {
			t.Fatal(err)
		}
	}
	return boundaryFixture{root: root, home: home, bin: bin, account: account}
}

func (fixture boundaryFixture) install(t *testing.T, name, path string, mode os.FileMode, owned bool) []byte {
	t.Helper()
	data, err := boundaryFixtures.ReadFile("testdata/user-boundary/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if owned {
		if err := os.Chown(path, fixture.account.UID, fixture.account.GID); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func TestKernelUserSelectionReadsOnlyAccountAccessibleFiles(t *testing.T) {
	f := newBoundaryFixture(t)
	cfgPath, themePath := filepath.Join(f.home, ".cdmrc"), filepath.Join(f.home, "theme")
	f.install(t, "console.cdmrc", cfgPath, 0600, true)
	f.install(t, "theme", themePath, 0600, true)
	request := userSelectionRequest{Account: f.account, System: *config.DefaultConfig()}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	data, err := readAuthenticatedSelection(ctx, request, &stderr)
	if err != nil || len(data.Sessions) != 1 || data.Sessions[0].Name != "Synthetic console" || data.Theme == nil || data.Config.CountFrom != 3 {
		t.Fatalf("user selection: %+v err=%v stderr=%q", data, err, stderr.String())
	}
	request.System.XTTY, request.System.Display = "9", 2
	choice, err := chooseAuthenticatedSession(ctx, Selection{}, &request.System, &f.account, Streams{Err: &stderr})
	if err != nil {
		t.Fatal(err)
	}
	if choice.Config.XTTY != "9" || choice.Config.Display != 2 || choice.Config.LockTTY || choice.Config.CountFrom != 3 {
		t.Fatalf("user choice overrode administrator VT policy: %+v", choice.Config)
	}
	protected := filepath.Join(f.root, "root-theme")
	want := f.install(t, "theme", protected, 0600, false)
	if err := os.Remove(themePath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(protected, themePath); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if _, err := readAuthenticatedSelection(ctx, request, &stderr); err == nil || !strings.Contains(stderr.String(), "permission denied") {
		t.Fatalf("protected theme was accessible: err=%v stderr=%q", err, stderr.String())
	}
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(protected, cfgPath); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if _, err := readAuthenticatedSelection(ctx, request, &stderr); err == nil || !strings.Contains(stderr.String(), "permission denied") {
		t.Fatalf("protected configuration was accessible: err=%v stderr=%q", err, stderr.String())
	}
	if current, err := os.ReadFile(protected); err != nil || !bytes.Equal(current, want) {
		t.Fatalf("protected fixture changed: %v", err)
	}
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(cfgPath, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(cfgPath, f.account.UID, f.account.GID); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if _, err := readAuthenticatedSelection(ctx, request, &stderr); err == nil || !strings.Contains(stderr.String(), "nonregular") {
		t.Fatalf("FIFO configuration did not fail safely: %v, %q", err, stderr.String())
	}
}

func TestKernelDiscoveryCannotReadProtectedDesktop(t *testing.T) {
	f := newBoundaryFixture(t)
	entries := filepath.Join(f.home, ".local", "share", "xsessions")
	if err := os.MkdirAll(entries, 0755); err != nil {
		t.Fatal(err)
	}
	protected := filepath.Join(f.root, "root.desktop")
	f.install(t, "locked.desktop", protected, 0600, false)
	if err := os.Symlink(protected, filepath.Join(entries, "fixture.desktop")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	if _, err := readAuthenticatedSelection(ctx, userSelectionRequest{Account: f.account, System: *config.DefaultConfig()}, &stderr); err == nil || !strings.Contains(stderr.String(), "permission denied") {
		t.Fatalf("protected desktop was accessible: err=%v stderr=%q", err, stderr.String())
	}
}

func TestKernelLaunchUsesCredentialsCWDAndPAMPath(t *testing.T) {
	f := newBoundaryFixture(t)
	f.install(t, "probe.sh", filepath.Join(f.bin, "fixture-probe"), 0700, true)
	chosen := SessionChoice{Session: session.Session{Type: session.Console, Name: "Console", Exec: "fixture-probe"}, Config: config.DefaultConfig()}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, kind := range []session.Kind{session.Console, session.Wayland} {
		chosen.Session.Type = kind
		var out, stderr bytes.Buffer
		code, err := runAuthenticatedProgram(ctx, userLaunchRequest{Account: f.account, Choice: chosen, Plan: LaunchPlan{Kind: kind, Args: []string{"fixture-probe"}}, Environment: []string{"HOME=" + f.home, "PATH=" + f.bin}}, Streams{In: strings.NewReader(""), Out: &out, Err: &stderr})
		if err != nil || code != 0 || !strings.Contains(out.String(), "id=65534 gid=65534 groups=65534 65533") || !strings.Contains(out.String(), "cwd="+f.home+" home="+f.home) {
			t.Fatalf("%s status=%d err=%v output=%q errors=%q", kind, code, err, out.String(), stderr.String())
		}
	}
	state, err := config.LoadStateForUser(f.home, f.account.UID)
	if err != nil || state.LastSession != "Console" || state.LastSessionID == "" {
		t.Fatalf("state=%+v err=%v", state, err)
	}
}

func TestKernelX11LogUsesAccountPermissions(t *testing.T) {
	f := newBoundaryFixture(t)
	f.install(t, "startx.sh", filepath.Join(f.bin, "startx"), 0700, true)
	protectedDir := filepath.Join(f.root, "protected")
	if err := os.Mkdir(protectedDir, 0755); err != nil {
		t.Fatal(err)
	}
	protected := filepath.Join(protectedDir, "private.log")
	want := f.install(t, "theme", protected, 0600, false)
	intermediate := filepath.Join(f.home, "elsewhere")
	if err := os.Symlink(protectedDir, intermediate); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.home, "linked.log")
	if err := os.Symlink(protected, link); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(f.home, "pipe.log")
	if err := unix.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(fifo, f.account.UID, f.account.GID); err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(f.home, "normal.log")
	for _, path := range []string{protected, filepath.Join(intermediate, "private.log"), link, fifo, allowed} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cfg := config.DefaultConfig()
			cfg.ConsoleKit, cfg.StartXLog = false, path
			var stderr bytes.Buffer
			request := userLaunchRequest{Account: f.account, Choice: SessionChoice{Config: cfg, Session: session.Session{Type: session.X11, Exec: "/bin/sh", Name: "Synthetic X11"}}, Plan: LaunchPlan{Kind: session.X11, Display: 0, VT: "2", Args: []string{"/bin/sh"}}, Environment: []string{"PATH=" + f.bin}}
			code, err := runAuthenticatedProgram(ctx, request, Streams{In: strings.NewReader(""), Out: io.Discard, Err: &stderr})
			if err != nil {
				t.Fatal(err)
			}
			if path != allowed {
				if code == 0 || !strings.Contains(stderr.String(), "startXLog") && !strings.Contains(stderr.String(), "log file") {
					t.Fatalf("unsafe log path accepted: exit=%d stderr=%q", code, stderr.String())
				}
				return
			}
			if code != 0 {
				t.Fatalf("allowed log failed: exit=%d stderr=%q", code, stderr.String())
			}
			log, err := os.ReadFile(allowed)
			if err != nil || !strings.Contains(string(log), "startx uid=65534 cwd="+f.home) {
				t.Fatalf("log=%q err=%v", log, err)
			}
			info, err := os.Stat(allowed)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0600 {
				t.Fatalf("log permissions=%v", info.Mode().Perm())
			}
		})
	}
	if current, err := os.ReadFile(protected); err != nil || !bytes.Equal(current, want) {
		t.Fatalf("protected log changed: %v", err)
	}
}

func TestKernelX11LogRemainsUnprivilegedDuringPathChanges(t *testing.T) {
	f := newBoundaryFixture(t)
	f.install(t, "startx.sh", filepath.Join(f.bin, "startx"), 0700, true)
	protectedDir := filepath.Join(f.root, "private")
	allowedDir := filepath.Join(f.home, "allowed")
	for _, directory := range []string{protectedDir, allowedDir} {
		if err := os.Mkdir(directory, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chown(allowedDir, f.account.UID, f.account.GID); err != nil {
		t.Fatal(err)
	}
	protected := filepath.Join(protectedDir, "startx.log")
	want := f.install(t, "theme", protected, 0600, false)
	link := filepath.Join(f.home, "logdir")
	if err := os.Symlink(allowedDir, link); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		for {
			for _, target := range []string{protectedDir, allowedDir} {
				select {
				case <-stop:
					done <- nil
					return
				default:
				}
				next := link + ".new"
				if err := os.Symlink(target, next); err != nil {
					done <- err
					return
				}
				if err := os.Rename(next, link); err != nil {
					done <- err
					return
				}
				runtime.Gosched()
			}
		}
	}()
	defer func() {
		close(stop)
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	cfg := config.DefaultConfig()
	cfg.ConsoleKit, cfg.StartXLog = false, filepath.Join(link, "startx.log")
	request := userLaunchRequest{
		Account: f.account,
		Choice: SessionChoice{
			Config:  cfg,
			Session: session.Session{Type: session.X11, Name: "Synthetic X11", Exec: "/bin/sh"},
		},
		Plan:        LaunchPlan{Kind: session.X11, Display: 0, VT: "2", Args: []string{"/bin/sh"}},
		Environment: []string{"PATH=" + f.bin},
	}
	for attempt := 0; attempt < 8; attempt++ {
		var stderr bytes.Buffer
		code, err := runAuthenticatedProgram(ctx, request, Streams{In: strings.NewReader(""), Out: io.Discard, Err: &stderr})
		if err != nil || (code != 0 && !strings.Contains(stderr.String(), "permission denied")) {
			t.Fatalf("launch %d: status=%d err=%v stderr=%q", attempt, code, err, stderr.String())
		}
	}
	if current, err := os.ReadFile(protected); err != nil || !bytes.Equal(current, want) {
		t.Fatalf("protected log changed: %v", err)
	}
}

func TestKernelDashboardReadsOnlyAuthenticatedAccountFiles(t *testing.T) {
	f := newBoundaryFixture(t)
	mail := filepath.Join(f.home, "Maildir", "new")
	if err := os.MkdirAll(mail, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(filepath.Dir(mail), f.account.UID, f.account.GID); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(mail, f.account.UID, f.account.GID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mail, "notice"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	var cfg dashboard.Config
	if err := cfg.Set("dashboard.selection", "mail"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request := userDashboardRequest{Account: f.account, Config: cfg}
	panels, err := readAuthenticatedDashboard(ctx, request)
	if err != nil || len(panels) != 1 || panels[0].Text() != "1 new (Maildir)" {
		t.Fatalf("private dashboard: %v %v", panels, err)
	}
	// A root-only directory is inaccessible to a downgraded helper even
	// though the supervisor can read it.
	if err := os.Chown(mail, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mail, 0700); err != nil {
		t.Fatal(err)
	}
	panels, err = readAuthenticatedDashboard(ctx, request)
	if err != nil || len(panels) != 0 {
		t.Fatalf("protected mailbox exposed: %v %v", panels, err)
	}
}
