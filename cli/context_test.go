package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
)

type spyLoginSession struct {
	username    string
	events      *[]string
	pamEnv      []string
	pamPutEnv   map[string]string
	notices     []auth.Notice
	openErr     error
	closeCalled *bool
}

func (s *spyLoginSession) Username() string {
	return s.username
}

func (s *spyLoginSession) SetEnv(key, value string) error {
	if s.pamPutEnv == nil {
		s.pamPutEnv = make(map[string]string)
	}
	s.pamPutEnv[key] = value
	if s.events != nil {
		*s.events = append(*s.events, "set_env:"+key)
	}
	return nil
}

func (s *spyLoginSession) OpenSession() error {
	if s.events != nil {
		*s.events = append(*s.events, "open_session")
	}
	return s.openErr
}

func (s *spyLoginSession) Env() ([]string, error) {
	return s.pamEnv, nil
}

func (s *spyLoginSession) DrainNotices() []auth.Notice {
	out := s.notices
	s.notices = nil
	if s.events != nil {
		*s.events = append(*s.events, "drain_notices")
	}
	return out
}

func (s *spyLoginSession) CloseSession() error {
	if s.events != nil {
		*s.events = append(*s.events, "close_session")
	}
	if s.closeCalled != nil {
		*s.closeCalled = true
	}
	return nil
}

type spyAuthenticator struct {
	events  *[]string
	session auth.LoginSession
}

func (a spyAuthenticator) AuthenticateConversation(conversation auth.Conversation, _ string) (auth.LoginSession, error) {
	username, _, err := testConversationCredentials(conversation)
	if err != nil {
		return nil, err
	}
	if a.events != nil {
		*a.events = append(*a.events, "auth")
	}
	if session, ok := a.session.(*spyLoginSession); ok && session.username == "" {
		session.username = username
	}
	return a.session, nil
}

func setupGettyContextTestEnv(t *testing.T) *sessionScenario {
	t.Helper()
	scenario := newSessionScenario(t)
	mockUnsupported(t, scenario)
	scenario.process.UID, scenario.process.EUID = 0, 0
	scenario.process.IsTerminal = func(int) bool { return true }
	scenario.executor.prepareTTY = func(*config.AccountInfo) (TTYCleanup, string, error) { return noopTTYCleanup, "", nil }
	for _, name := range []string{"DISPLAY", "WAYLAND_DISPLAY", "SSH_TTY", "SSH_CONNECTION", "SSH_CLIENT"} {
		t.Setenv(name, "")
	}
	return scenario
}

func TestGettyLoginUsesAuthenticatedUserConfigAndSessionsNotRoots(t *testing.T) {
	scenario := setupGettyContextTestEnv(t)

	tmpDir := t.TempDir()
	rootHome := filepath.Join(tmpDir, "root-home")
	aliceHome := filepath.Join(tmpDir, "alice-home")
	if err := os.MkdirAll(rootHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(aliceHome, 0o755); err != nil {
		t.Fatal(err)
	}

	// Root's home has a config and .xinitrc that must NEVER be selected for alice.
	if err := os.WriteFile(filepath.Join(rootHome, ".cdmrc"), []byte(scenarioFixture(t, "root.cdmrc")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootHome, ".xinitrc"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	sysCfg := filepath.Join(tmpDir, "etc-cdmrc")
	if err := os.WriteFile(sysCfg, []byte("dialogrc=\"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	scenario.configFiles = config.NewLoader(config.ConfigPaths{System: sysCfg}, nil)
	scenario.configure = func(request Selection, mode OperatingMode) (*config.Config, error) {
		return scenario.configFiles.LoadSystem(request.ConfigPath)
	}

	// Alice uses her own .cdmrc with empty binlist so session discovery runs against aliceHome.
	if err := os.WriteFile(filepath.Join(aliceHome, ".cdmrc"), []byte("countfrom=2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	passwdPath := filepath.Join(tmpDir, "passwd")
	uid := os.Geteuid()
	if err := os.WriteFile(passwdPath, []byte(fmt.Sprintf("alice:x:%d:%d:Alice:%s:/bin/zsh\n", uid, uid, aliceHome)), 0o644); err != nil {
		t.Fatal(err)
	}
	pamEnvPath := filepath.Join(tmpDir, "pam_env.conf")
	if err := os.WriteFile(pamEnvPath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	scenario.authentication.passwdFile = passwdPath
	scenario.executor.environment.pamEnvFile = pamEnvPath

	// Launcher environment points HOME at rootHome with a secret that must not leak.
	t.Setenv("HOME", rootHome)
	t.Setenv("USER", "root")
	t.Setenv("LEAKED_SECRET", "top-secret-value")

	var discoveredHome string
	scenario.selector.discover = func(userHome string) ([]session.Session, error) {
		discoveredHome = userHome
		return []session.Session{{Name: "alice-zsh", Exec: "/bin/zsh", Type: "C"}}, nil
	}
	scenario.authentication.newAuthenticator = func(string) auth.ConversationAuthenticator {
		return spyAuthenticator{session: &spyLoginSession{pamEnv: []string{"XDG_RUNTIME_DIR=/run/user/1001"}}}
	}
	scenario.authentication.conversation = func(context.Context, Selection, *config.Config, Streams) (auth.Conversation, error) {
		return &testConversation{responses: []string{"alice", "pw"}}, nil
	}
	scenario.planner.lookPath = func(file string) (string, error) { return file, nil }

	var savedHome, savedSession string
	scenario.executor.state.saveAuthenticated = func(acct *config.AccountInfo, selection config.State) error {
		savedHome = acct.HomeDir
		savedSession = selection.LastSession
		if acct.UID != uid {
			return fmt.Errorf("expectedUID=%d want %d", acct.UID, uid)
		}
		return nil
	}

	var capturedSpec SupervisedSessionSpec
	scenario.executor.programs.supervise = func(spec SupervisedSessionSpec) (int, error) {
		capturedSpec = spec
		return 0, nil
	}

	var exited bool
	var exitCode int
	scenario.run(Selection{Mode: ModeSelectLogin}, func(c int) { exited = true; exitCode = c })

	if !exited || exitCode != 0 {
		t.Fatalf("expected exit(0), got exited=%v code=%d", exited, exitCode)
	}
	if discoveredHome != aliceHome {
		t.Fatalf("DiscoverSessionsFn called with %q, want %q (not rootHome %q)", discoveredHome, aliceHome, rootHome)
	}
	if capturedSpec.Dir != aliceHome {
		t.Fatalf("supervised Dir = %q, want %q", capturedSpec.Dir, aliceHome)
	}
	if savedHome != aliceHome || savedSession != "alice-zsh" {
		t.Fatalf("SaveStateAsUserFn got (%q, %q), want (%q, %q)", savedHome, savedSession, aliceHome, "alice-zsh")
	}
	envMap := config.EnvSliceToMap(capturedSpec.Env)
	if envMap["HOME"] != aliceHome || envMap["USER"] != "alice" || envMap["LOGNAME"] != "alice" || envMap["SHELL"] != "/bin/zsh" {
		t.Fatalf("unexpected identity vars in exec env: %v", envMap)
	}
	if _, leaked := envMap["LEAKED_SECRET"]; leaked {
		t.Fatal("LEAKED_SECRET from launcher env leaked into authenticated session")
	}
	if envMap["XDG_RUNTIME_DIR"] != "/run/user/1001" {
		t.Fatalf("expected PAM XDG_RUNTIME_DIR, got %q", envMap["XDG_RUNTIME_DIR"])
	}
}

func TestGettyLoginPrivilegeAndStateOrdering(t *testing.T) {
	scenario := setupGettyContextTestEnv(t)

	tmpDir := t.TempDir()
	aliceHome := filepath.Join(tmpDir, "alice")
	if err := os.MkdirAll(aliceHome, 0o755); err != nil {
		t.Fatal(err)
	}
	passwdPath := filepath.Join(tmpDir, "passwd")
	uid := os.Geteuid()
	if err := os.WriteFile(passwdPath, []byte(fmt.Sprintf("alice:x:%d:%d:Alice:%s:/bin/bash\n", uid, uid, aliceHome)), 0o644); err != nil {
		t.Fatal(err)
	}
	pamEnvPath := filepath.Join(tmpDir, "pam_env.conf")
	if err := os.WriteFile(pamEnvPath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	scenario.authentication.passwdFile = passwdPath
	scenario.executor.environment.pamEnvFile = pamEnvPath

	cfgPath := filepath.Join(tmpDir, "cdmrc")
	if err := os.WriteFile(cfgPath, []byte(scenarioFixture(t, "echo-shell.cdmrc")), 0o644); err != nil {
		t.Fatal(err)
	}

	var events []string
	scenario.authentication.newAuthenticator = func(string) auth.ConversationAuthenticator {
		return spyAuthenticator{events: &events, session: &spyLoginSession{events: &events}}
	}
	scenario.authentication.conversation = func(context.Context, Selection, *config.Config, Streams) (auth.Conversation, error) {
		return &testConversation{responses: []string{"alice", "pw"}}, nil
	}
	scenario.planner.lookPath = func(file string) (string, error) { return "/bin/" + file, nil }
	scenario.executor.prepareTTY = func(acct *config.AccountInfo) (TTYCleanup, string, error) {
		events = append(events, "prepare_tty")
		return func() error {
			events = append(events, "restore_tty")
			return nil
		}, "", nil
	}
	scenario.executor.state.saveAuthenticated = func(acct *config.AccountInfo, selection config.State) error {
		events = append(events, "save_state_as_user")
		return nil
	}
	var gotSpec SupervisedSessionSpec
	scenario.executor.programs.supervise = func(spec SupervisedSessionSpec) (int, error) {
		gotSpec = spec
		events = append(events, "supervise")
		return 0, nil
	}

	var exited bool
	var exitCode int
	scenario.run(Selection{Mode: ModeSelectLogin, ConfigPath: cfgPath}, func(c int) { exited = true; exitCode = c })

	if !exited || exitCode != 0 {
		t.Fatalf("expected exit(0), got exited=%v code=%d", exited, exitCode)
	}
	if gotSpec.Account == nil || gotSpec.Account.Username != "alice" || gotSpec.Dir != aliceHome {
		t.Fatalf("unexpected supervised spec: account=%+v dir=%q", gotSpec.Account, gotSpec.Dir)
	}
	want := []string{
		"auth",
		"set_env:XDG_SESSION_TYPE",
		"set_env:XDG_SESSION_CLASS",
		"set_env:XDG_VTNR",
		"set_env:XDG_SEAT",
		"open_session",
		"drain_notices",
		"prepare_tty",
		"save_state_as_user",
		"supervise",
		"restore_tty",
		"close_session",
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("call order = %v, want %v", events, want)
	}
}

func TestGettyLoginMissingHomeFallsBackToRootDir(t *testing.T) {
	scenario := setupGettyContextTestEnv(t)

	tmpDir := t.TempDir()
	missingHome := filepath.Join(tmpDir, "does-not-exist")
	passwdPath := filepath.Join(tmpDir, "passwd")
	if err := os.WriteFile(passwdPath, []byte(fmt.Sprintf("alice:x:1001:1001:Alice:%s:/bin/bash\n", missingHome)), 0o644); err != nil {
		t.Fatal(err)
	}
	pamEnvPath := filepath.Join(tmpDir, "pam_env.conf")
	if err := os.WriteFile(pamEnvPath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	scenario.authentication.passwdFile = passwdPath
	scenario.executor.environment.pamEnvFile = pamEnvPath

	cfgPath := filepath.Join(tmpDir, "cdmrc")
	if err := os.WriteFile(cfgPath, []byte(scenarioFixture(t, "echo.cdmrc")), 0o644); err != nil {
		t.Fatal(err)
	}
	scenario.authentication.newAuthenticator = func(string) auth.ConversationAuthenticator {
		return spyAuthenticator{session: &spyLoginSession{}}
	}
	scenario.authentication.conversation = func(context.Context, Selection, *config.Config, Streams) (auth.Conversation, error) {
		return &testConversation{responses: []string{"alice", "pw"}}, nil
	}
	scenario.planner.lookPath = func(file string) (string, error) { return "/bin/" + file, nil }
	scenario.executor.state.saveAuthenticated = func(acct *config.AccountInfo, selection config.State) error {
		return os.ErrNotExist
	}

	var capturedSpec SupervisedSessionSpec
	scenario.executor.programs.supervise = func(spec SupervisedSessionSpec) (int, error) {
		capturedSpec = spec
		return 0, nil
	}

	var outputBuffer bytes.Buffer
	scenario.streams.Err = &outputBuffer

	var exited bool
	var exitCode int
	scenario.run(Selection{Mode: ModeSelectLogin, ConfigPath: cfgPath}, func(c int) { exited = true; exitCode = c })

	errOut := outputBuffer.Bytes()

	if !exited || exitCode != 0 {
		t.Fatalf("expected exit(0), got exited=%v code=%d", exited, exitCode)
	}
	if capturedSpec.Dir != "/" {
		t.Fatalf("supervised Dir = %q, want /", capturedSpec.Dir)
	}
	if !strings.Contains(string(errOut), "falling back to /") {
		t.Fatalf("expected fallback warning on stderr, got %q", string(errOut))
	}
	envMap := config.EnvSliceToMap(capturedSpec.Env)
	if envMap["PWD"] != "/" {
		t.Fatalf("expected PWD=/ after fallback, got %q", envMap["PWD"])
	}
}

func TestGettyLoginFailuresCloseSessionAndNeverFallbackToRootEnv(t *testing.T) {
	t.Run("account lookup failure closes PAM session", func(t *testing.T) {
		scenario := setupGettyContextTestEnv(t)
		tmpDir := t.TempDir()
		passwdPath := filepath.Join(tmpDir, "passwd")
		if err := os.WriteFile(passwdPath, []byte("root:x:0:0:root:/root:/bin/sh\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		scenario.authentication.passwdFile = passwdPath
		cfgPath := filepath.Join(tmpDir, "cdmrc")
		if err := os.WriteFile(cfgPath, []byte(scenarioFixture(t, "echo.cdmrc")), 0o644); err != nil {
			t.Fatal(err)
		}

		var closed bool
		scenario.authentication.newAuthenticator = func(string) auth.ConversationAuthenticator {
			return spyAuthenticator{session: &spyLoginSession{closeCalled: &closed}}
		}
		scenario.authentication.conversation = func(context.Context, Selection, *config.Config, Streams) (auth.Conversation, error) {
			return &testConversation{responses: []string{"ghost", "pw"}}, nil
		}
		scenario.executor.programs.supervise = func(SupervisedSessionSpec) (int, error) {
			t.Fatal("RunSupervisedSessionFn must not be called when account lookup fails")
			return 1, nil
		}

		exited := false
		code := -1
		scenario.run(Selection{Mode: ModeSelectLogin, ConfigPath: cfgPath}, func(c int) { exited = true; code = c })
		if !exited || code != 1 {
			t.Fatalf("expected exit(1), got exited=%v code=%d", exited, code)
		}
		if !closed {
			t.Fatal("expected PAM login session to be closed on account lookup failure")
		}
	})

	t.Run("session env build failure exits instead of falling back to os.Environ", func(t *testing.T) {
		scenario := setupGettyContextTestEnv(t)
		tmpDir := t.TempDir()
		aliceHome := filepath.Join(tmpDir, "alice")
		if err := os.MkdirAll(aliceHome, 0o755); err != nil {
			t.Fatal(err)
		}
		passwdPath := filepath.Join(tmpDir, "passwd")
		if err := os.WriteFile(passwdPath, []byte(fmt.Sprintf("alice:x:1001:1001:Alice:%s:/bin/bash\n", aliceHome)), 0o644); err != nil {
			t.Fatal(err)
		}
		scenario.authentication.passwdFile = passwdPath
		// Point PamEnvConfPath to a directory so BuildGettySessionEnv fails.
		scenario.executor.environment.pamEnvFile = tmpDir

		cfgPath := filepath.Join(tmpDir, "cdmrc")
		if err := os.WriteFile(cfgPath, []byte(scenarioFixture(t, "echo.cdmrc")), 0o644); err != nil {
			t.Fatal(err)
		}

		var closed bool
		scenario.authentication.newAuthenticator = func(string) auth.ConversationAuthenticator {
			return spyAuthenticator{session: &spyLoginSession{closeCalled: &closed}}
		}
		scenario.authentication.conversation = func(context.Context, Selection, *config.Config, Streams) (auth.Conversation, error) {
			return &testConversation{responses: []string{"alice", "pw"}}, nil
		}
		scenario.planner.lookPath = func(file string) (string, error) { return "/bin/" + file, nil }
		scenario.executor.programs.supervise = func(SupervisedSessionSpec) (int, error) {
			t.Fatal("RunSupervisedSessionFn must not be called when env construction fails")
			return 1, nil
		}

		exited := false
		code := -1
		scenario.run(Selection{Mode: ModeSelectLogin, ConfigPath: cfgPath}, func(c int) { exited = true; code = c })
		if !exited || code != 1 {
			t.Fatalf("expected exit(1), got exited=%v code=%d", exited, code)
		}
		if !closed {
			t.Fatal("expected PAM session closed when env build fails")
		}
	})
}

func TestUserSessionModePreservesInheritedEnvAndCWD(t *testing.T) {
	scenario := setupGettyContextTestEnv(t)
	uid := os.Getuid()
	if uid == 0 {
		uid = 1000
	}
	scenario.process.UID = uid
	scenario.process.EUID = uid

	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("USER_CUSTOM_TOKEN", "keep-me")

	cfgPath := filepath.Join(tmpDir, "cdmrc")
	if err := os.WriteFile(cfgPath, []byte(scenarioFixture(t, "echo.cdmrc")), 0o644); err != nil {
		t.Fatal(err)
	}
	scenario.executor.programs.supervise = func(SupervisedSessionSpec) (int, error) {
		t.Fatal("RunSupervisedSessionFn must not be called in user mode")
		return 1, nil
	}
	scenario.planner.lookPath = func(file string) (string, error) { return "/bin/" + file, nil }

	var capturedEnv []string
	scenario.executor.programs.exec = func(binary string, args []string, env []string) error {
		capturedEnv = env
		return nil
	}
	scenario.run(Selection{Mode: ModeSelectUser, ConfigPath: cfgPath}, func(c int) { t.Fatalf("unexpected exit(%d)", c) })

	envMap := config.EnvSliceToMap(capturedEnv)
	if envMap["USER_CUSTOM_TOKEN"] != "keep-me" {
		t.Fatalf("expected USER_CUSTOM_TOKEN preserved, got %q", envMap["USER_CUSTOM_TOKEN"])
	}
	state, err := config.LoadStateAt(tmpDir)
	if err != nil || state.LastSession != "Echo" {
		t.Fatalf("expected saved state 'Echo' in %s, got state=%+v err=%v", tmpDir, state, err)
	}
}
