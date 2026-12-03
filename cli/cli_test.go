package cli

import (
	"bytes"
	"fmt"
	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
	"github.com/arran4/gocdm/x11"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

type mockLoginSession struct{}

func (m mockLoginSession) Username() string               { return "" }
func (m mockLoginSession) SetEnv(key, value string) error { return nil }
func (m mockLoginSession) OpenSession() error             { return nil }
func (m mockLoginSession) Env() []string                  { return nil }
func (m mockLoginSession) DrainNotices() []auth.Notice    { return nil }
func (m mockLoginSession) CloseSession() error            { return nil }

type mockAuthenticator struct {
	err error
}

func (m mockAuthenticator) Authenticate(username, password string) (auth.LoginSession, error) {
	if m.err != nil {
		return nil, m.err
	}
	return mockLoginSession{}, nil
}
func TestValidateTTYStreams(t *testing.T) {
	for _, dry := range []bool{false, true} {
		err := validateTTYStreams(dry, Streams{}, func(int) bool { return false })
		if (err == nil) != dry {
			t.Fatalf("dryRun=%v error=%v", dry, err)
		}
	}
}
func mockEnvFiles(t *testing.T, scenario *sessionScenario) {
	t.Helper()
	directory := t.TempDir()
	scenario.authentication.passwdFile = directory + "/passwd"
	scenario.executor.environment.pamEnvFile = directory + "/pam_env.conf"
	if err := os.WriteFile(scenario.authentication.passwdFile, []byte(currentUsername()+":x:1000:1000:User:/home/user:/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scenario.executor.environment.pamEnvFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunDryRunNoSessions(t *testing.T) {
	t.Parallel()
	selector := newSessionSelector()
	selector.files.home = func() (string, error) { return "", nil }
	selector.discover = func(string) ([]session.Session, error) { return nil, nil }
	err := RunSession(Selection{Mode: ModeSelectUser, DryRun: true},
		ConfigurationOperation(func(Selection, OperatingMode) (*config.Config, error) { return config.DefaultConfig(), nil }),
		SelectionOperation(selector.choose),
		Streams{Out: io.Discard, Err: io.Discard},
	)
	if err == nil || !strings.Contains(err.Error(), "No sessions found") {
		t.Fatalf("expected empty-discovery failure, got %v", err)
	}
}

func TestRunLoginModePromptFailure(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	mockUnsupported(t, scenario)

	scenario.authentication.newAuthenticator = func(service string) auth.Authenticator {
		return mockAuthenticator{}
	}
	scenario.authentication.prompt = func(in io.Reader, out io.Writer) (string, string, error) { return "", "", fmt.Errorf("prompt failed") }
	scenario.authentication.tui = func(title, theme, version string, authFunc func(string, string) error) (string, string, error) {
		return "", "", fmt.Errorf("prompt failed")
	}
	tmpDir, err := os.MkdirTemp("", "cdm-test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	configPath := tmpDir + "/cdmrc"
	if err := os.WriteFile(configPath, []byte("binlist=(\"echo test\")\nnamelist=(\"Test\")\nflaglist=(\"C\")"), 0o644); err != nil {
		t.Fatal(err)
	}

	var outputBuffer bytes.Buffer
	scenario.streams.Err = &outputBuffer

	exited := false
	code := -1
	scenario.run(Selection{ConfigPath: configPath, DryRun: true, Mode: ModeSelectLogin}, func(c int) { exited = true; code = c })

	out := outputBuffer.Bytes()
	if !exited || code != 1 {
		t.Fatalf("expected exit(1), got exited=%v code=%d", exited, code)
	}
	if !strings.Contains(string(out), "Authentication prompt failed") {
		t.Fatalf("expected prompt failure message, got %q", string(out))
	}
}
func TestRunLoginModeAuthenticationFailure(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	mockUnsupported(t, scenario)

	scenario.authentication.newAuthenticator = func(service string) auth.Authenticator {
		return mockAuthenticator{err: fmt.Errorf("pam denied")}
	}
	scenario.authentication.prompt = func(in io.Reader, out io.Writer) (string, string, error) { return "demo", "badpass", nil }
	scenario.authentication.tui = func(title, theme, version string, authFunc func(string, string) error) (string, string, error) {
		err := authFunc("demo", "badpass")
		return "demo", "badpass", err
	}
	tmpDir, err := os.MkdirTemp("", "cdm-test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	configPath := tmpDir + "/cdmrc"
	if err := os.WriteFile(configPath, []byte("binlist=(\"echo test\")\nnamelist=(\"Test\")\nflaglist=(\"C\")"), 0o644); err != nil {
		t.Fatal(err)
	}

	var outputBuffer bytes.Buffer
	scenario.streams.Err = &outputBuffer

	exited := false
	code := -1
	scenario.run(Selection{ConfigPath: configPath, DryRun: true, Mode: ModeSelectLogin}, func(c int) { exited = true; code = c })

	out := outputBuffer.Bytes()
	if !exited || code != 1 {
		t.Fatalf("expected exit(1), got exited=%v code=%d", exited, code)
	}
	if !strings.Contains(string(out), "Authentication prompt failed or cancelled") {
		t.Fatalf("expected authentication failure message, got %q", string(out))
	}
}
func TestRunLoginModeConsoleIntegrationHarness(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	mockUnsupported(t, scenario)

	scenario.process.UID = 0
	scenario.process.EUID = 0

	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_CLIENT", "")

	scenario.executor.state.save = func(home, lastSession string, expectedUID int) error { return nil }
	scenario.executor.prepareTTY = func(acct *config.AccountInfo) (TTYCleanup, string, error) { return noopTTYCleanup, "", nil }
	scenario.executor.state.saveAuthenticated = func(acct *config.AccountInfo, lastSession string) error { return nil }
	scenario.authentication.newAuthenticator = func(service string) auth.Authenticator { return mockAuthenticator{} }
	scenario.authentication.prompt = func(in io.Reader, out io.Writer) (string, string, error) { return "demo", "secret", nil }
	scenario.authentication.tui = func(title, theme, version string, authFunc func(string, string) error) (string, string, error) {
		err := authFunc("demo", "secret")
		return "demo", "secret", err
	}
	scenario.process.IsTerminal = func(fd int) bool { return true }
	scenario.planner.lookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
	var droppedUser string
	var capturedBinary string
	var capturedArgs []string
	var capturedEnv []string
	scenario.executor.programs.supervise = func(spec SupervisedSessionSpec) (int, error) {
		if spec.Account != nil {
			droppedUser = spec.Account.Username
		}
		capturedBinary = spec.Binary
		capturedArgs = append([]string{}, spec.Args...)
		capturedEnv = append([]string{}, spec.Env...)
		return 0, nil
	}
	tmpDir, err := os.MkdirTemp("", "cdm-test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	passwdPath := tmpDir + "/passwd"
	pamEnvPath := tmpDir + "/pam_env.conf"
	if err := os.WriteFile(passwdPath, []byte("demo:x:1001:1001:Demo:/home/demo:/bin/bash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pamEnvPath, []byte("EDITOR DEFAULT=vim\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	scenario.authentication.passwdFile = passwdPath
	scenario.executor.environment.pamEnvFile = pamEnvPath

	configPath := tmpDir + "/cdmrc"
	content := `binlist=("echo hi")
namelist=("Test")
flaglist=("C")`
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	exited := false
	code := -1
	scenario.run(Selection{ConfigPath: configPath, Mode: ModeSelectLogin}, func(c int) { exited = true; code = c })
	if !exited || code != 0 {
		t.Fatalf("expected exit(0) after supervised session ends, got exited=%v code=%d", exited, code)
	}
	if droppedUser != "demo" {
		t.Fatalf("expected supervised account for demo, got %q", droppedUser)
	}
	if capturedBinary != "/usr/bin/echo" {
		t.Fatalf("expected binary /usr/bin/echo, got %q", capturedBinary)
	}
	if len(capturedArgs) == 0 || capturedArgs[0] != "echo" {
		t.Fatalf("expected argv to start with echo, got %v", capturedArgs)
	}
	joined := strings.Join(capturedEnv, "\n")
	if !strings.Contains(joined, "HOME=/home/demo") || !strings.Contains(joined, "SHELL=/bin/bash") || !strings.Contains(joined, "USER=demo") {
		t.Fatalf("expected assembled session env for demo user, got %q", joined)
	}
}
func TestRunWaylandSessionDryRun(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	tmpDir, err := os.MkdirTemp("", "cdm-test")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := os.RemoveAll(tmpDir); err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})
	configPath := tmpDir + "/cdmrc"
	content := `binlist=("sway")
namelist=("Sway")
flaglist=("W")`
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	exited := false
	code := -1
	mockExit := func(c int) {
		exited = true
		code = c
	}
	// Capture stdout

	var outputBuffer bytes.Buffer
	scenario.streams.Out = &outputBuffer
	// Should do dry run and return successfully
	scenario.run(Selection{ConfigPath: configPath, DryRun: true}, mockExit)

	output := outputBuffer.String()
	if exited {
		t.Errorf("Expected dry run to return without exit, but exited with %d", code)
	}
	expectedOutput := "Dry run: would execute Wayland program: sway []\n"
	if output != expectedOutput {
		t.Errorf("Expected output %q, got %q", expectedOutput, output)
	}
}
func TestRunConsoleSessionDryRun(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	tmpDir, err := os.MkdirTemp("", "cdm-test")
	if err != nil {
		t.Fatal(err)
	}

	scenario.selector.discover = func(userHome string) ([]session.Session, error) {
		d := session.NewDiscoverer()
		d.ShellsFile = os.DevNull // Empty file so it finds no shell sessions
		return d.Discover(userHome)
	}

	t.Cleanup(func() {

		if err := os.RemoveAll(tmpDir); err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})
	configPath := tmpDir + "/cdmrc"
	content := `binlist=("echo test")
namelist=("Test")
flaglist=("C")`
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	exited := false
	code := -1
	mockExit := func(c int) {
		exited = true
		code = c
	}
	// Should do dry run and return successfully
	scenario.run(Selection{ConfigPath: configPath, DryRun: true}, mockExit)
	if exited {
		t.Errorf("Expected dry run to return without exit, but exited with %d", code)
	}
}
func TestRunXSessionDryRun(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	mockUnsupported(t, scenario)
	tmpDir, err := os.MkdirTemp("", "cdm-test")
	if err != nil {
		t.Fatal(err)
	}

	scenario.selector.discover = func(userHome string) ([]session.Session, error) {
		d := session.NewDiscoverer()
		d.ShellsFile = os.DevNull // Empty file so it finds no shell sessions
		return d.Discover(userHome)
	}

	t.Cleanup(func() {

		if err := os.RemoveAll(tmpDir); err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})
	configPath := tmpDir + "/cdmrc"
	content := `binlist=("startx")
namelist=("TestX")
flaglist=("X")`
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	exited := false
	code := -1
	mockExit := func(c int) {
		exited = true
		code = c
	}
	// Should do dry run and return successfully
	scenario.run(Selection{ConfigPath: configPath, DryRun: true}, mockExit)
	if exited {
		t.Errorf("Expected dry run to return without exit, but exited with %d", code)
	}
}
func TestRunConsoleEmptyCommand(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	tmpDir, err := os.MkdirTemp("", "cdm-test")
	if err != nil {
		t.Fatal(err)
	}

	scenario.selector.discover = func(userHome string) ([]session.Session, error) {
		d := session.NewDiscoverer()
		d.ShellsFile = os.DevNull // Empty file so it finds no shell sessions
		return d.Discover(userHome)
	}

	t.Cleanup(func() {

		if err := os.RemoveAll(tmpDir); err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})
	t.Setenv("HOME", tmpDir)
	configPath := tmpDir + "/cdmrc"
	content := `binlist=("")
namelist=("Empty")
flaglist=("C")`
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	exited := false
	code := -1
	mockExit := func(c int) {
		exited = true
		code = c
	}
	scenario.run(Selection{ConfigPath: configPath, DryRun: true}, mockExit)
	if !exited || code != 1 {
		t.Errorf("Expected exit(1) for empty command, got exited=%v code=%d", exited, code)
	}
}
func TestRunInvalidConfig(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	exited := false
	code := -1
	mockExit := func(c int) {
		exited = true
		code = c
	}
	scenario.run(Selection{ConfigPath: "/nonexistent/path/that/will/fail"}, mockExit)
	if !exited || code != 1 {
		t.Errorf("Expected exit(1) for invalid config, got exited=%v code=%d", exited, code)
	}
}
func TestRunXSessionLockTTYActive(t *testing.T) {
	scenario := newSessionScenario(t)
	mockEnvFiles(t, scenario)
	mockUnsupported(t, scenario)
	tmpDir, err := os.MkdirTemp("", "cdm-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(tmpDir); err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})
	origExecCommand := x11.ExecCommand
	defer func() { x11.ExecCommand = origExecCommand }()
	x11.ExecCommand = func(name string, arg ...string) *exec.Cmd {
		cs := []string{"-test.run=TestHelperProcess", "--", name}
		cs = append(cs, arg...)
		cmd := exec.Command(os.Args[0], cs...)
		cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "MOCK_TTY_KEEP=1")
		return cmd
	}
	configPath := tmpDir + "/cdmrc"
	content := `binlist=("startx")
namelist=("TestX")
flaglist=("X")
locktty=yes
display=0
xtty=keep`
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	exited := false
	code := -1
	mockExit := func(c int) {
		exited = true
		code = c
	}
	// Capture stdout

	var outputBuffer bytes.Buffer
	scenario.streams.Out = &outputBuffer
	// Setup an empty temp dir as X11 socket directory so display :0 is considered inactive
	origX11Dir := x11.X11SocketDir
	x11.X11SocketDir = t.TempDir()
	defer func() { x11.X11SocketDir = origX11Dir }()
	// This tests the dry run logic with locktty parsed
	// Since X11 socket dir is mocked to an empty directory, display :0 is inactive
	scenario.run(Selection{ConfigPath: configPath, DryRun: true}, mockExit)

	output := outputBuffer.String()
	if exited {
		t.Errorf("Expected dry run to return without exit, but exited with %d", code)
	}

	expectedInactive := "Dry run: would launch X session: [startx] on display :0 VT7\n"

	if !strings.HasPrefix(output, expectedInactive) {
		t.Errorf("Expected output to start with %q, got %q", expectedInactive, output)
	}
}
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	defer os.Exit(0)
	args := os.Args
	for len(args) > 0 {
		if args[0] == "--" {
			args = args[1:]
			break
		}
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "No command\n")
		os.Exit(2)
	}
	cmd := args[0]
	if cmd == "tty" {
		if os.Getenv("MOCK_TTY_KEEP") == "1" {
			fmt.Println("/dev/tty7")
			os.Exit(0)
		}
		os.Exit(1)
	}
	if cmd == "chvt" {
		os.Exit(0)
	}
	if cmd == "startx" {
		os.Exit(0)
	}
}
