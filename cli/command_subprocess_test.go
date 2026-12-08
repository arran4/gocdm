package cli

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/command/console.cdmrc
var commandConfig []byte

func TestCompiledCommandContract(t *testing.T) {
	bin := buildModeTestBinary(t)
	home := t.TempDir()
	configPath := filepath.Join(home, "cdmrc")
	if err := os.WriteFile(configPath, commandConfig, 0o600); err != nil {
		t.Fatal(err)
	}
	// Bare invocation finds the user's configuration and runs the selector.
	if err := os.WriteFile(filepath.Join(home, ".cdmrc"), commandConfig, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"version", "help", "usage"} {
		if err := os.WriteFile(filepath.Join(home, name), commandConfig, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{name: "bare selector requires terminal", code: 1, stderr: "interactive TTY"},
		{name: "dry run default config", args: []string{"-dry-run"}, stdout: "console program: echo [selected]"},
		{name: "positional config", args: []string{"-dry-run", configPath}, stdout: "console program: echo [selected]"},
		{name: "long equals flags", args: []string{"--config=" + configPath, "--dry-run", "--tui-login=false", "--pam-service=unused"}, stdout: "console program: echo [selected]"},
		{name: "explicit false login", args: []string{"-login=false", "-dry-run", "-config", configPath}, stdout: "console program: echo [selected]"},
		{name: "conflicting explicit false", args: []string{"-login=false", "-mode=login"}, code: 2, stderr: "conflicting mode flags"},
		{name: "mixed config sources", args: []string{"-config", configPath, configPath}, code: 2, stderr: "cannot use both positional config path and -config"},
		{name: "unknown flag", args: []string{"-unknown-flag"}, code: 2, stderr: "flag provided but not defined"},
		{name: "missing flag value", args: []string{"-config"}, code: 2, stderr: "flag needs an argument"},
		{name: "invalid boolean", args: []string{"-tui-login=invalid"}, code: 2, stderr: "invalid boolean value"},
		{name: "read-only doctor", args: []string{"doctor", "--mode=user", "--json"}, stdout: `"id": "session-registration"`},
		{name: "doctor help", args: []string{"doctor", "--help", "--config", filepath.Join(home, "missing")}, stderr: "Assess login configuration"},
		{name: "doctor cannot load config", args: []string{"doctor", "--mode=user", "--config", filepath.Join(home, "missing")}, code: 1, stdout: "error · startup · configuration"},
		{name: "doctor rejects output files", args: []string{"doctor", "--output", filepath.Join(home, "unexpected")}, code: 2, stderr: "flag provided but not defined"},
		{name: "version without application setup", args: []string{"version"}, stdout: scenarioFixture(t, "version.txt")},
		{name: "help without application setup", args: []string{"-help"}, stderr: "Usage: gocdm"},
		{name: "help command", args: []string{"help"}, stderr: "Usage: gocdm"},
		{name: "reserved filename with terminator", args: []string{"-dry-run", "--", "version"}, stdout: "console program: echo [selected]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runCompiledGoCDM(t, bin, home, []string{"XDG_CONFIG_HOME=" + home}, tc.args...)
			if code != tc.code || !strings.Contains(stdout, tc.stdout) || !strings.Contains(stderr, tc.stderr) {
				t.Fatalf("status=%d stdout=%q stderr=%q; want status=%d stdout containing %q stderr containing %q", code, stdout, stderr, tc.code, tc.stdout, tc.stderr)
			}
			if tc.code == 2 && strings.Count(stderr, "Error:") != 1 {
				t.Fatalf("expected one diagnostic, got %q", stderr)
			}
		})
	}
}
