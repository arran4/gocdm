package cli

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/arran4/gocdm/config"
)

//go:embed testdata/diagnostics/disclosure.json
var disclosureEnvironment []byte

func TestDiagnosticsDiscloseStatusWithoutValuesOrUntrustedNames(t *testing.T) {
	t.Parallel()
	var environment []string
	if err := json.Unmarshal(disclosureEnvironment, &environment); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	err := writeSessionDiagnostics(&output, ModeGettyLogin, "W", &config.AccountInfo{UID: 1001, GID: 1002, Username: "never-render-name"}, environment)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"ordinary-looking-secret", "otp-123456", "hidden-path", "credential-value", "challenge-response", "top-secret", "API_TOKEN", "UNTRUSTED", "another-secret", "never-render-name", "\x1b"} {
		if strings.Contains(output.String(), secret) {
			t.Fatalf("diagnostic disclosed %q: %s", secret, output.String())
		}
	}
	var got sessionDiagnostics
	if err := json.Unmarshal(output.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Account.UID != 1001 || got.Account.GID != 1002 || got.Account.Source != "authenticated_account" || got.Kind != "wayland" {
		t.Fatalf("identity/session context=%+v", got)
	}
	if got.UndisclosedEntries != 2 || got.MalformedEntries != 2 || got.Environment["HOME"].Count != 2 || got.Environment["XDG_RUNTIME_DIR"].Presence != "absent" {
		t.Fatalf("presence/count diagnostics=%+v", got)
	}
	if got.Environment["PATH"].Syntax != "control_characters" || got.Environment["HOME"].Syntax != "relative_path" || got.Environment["XDG_SESSION_TYPE"].Syntax != "unexpected_session_type" {
		t.Fatalf("syntax diagnostics=%+v", got.Environment)
	}
}

func TestDiagnosticsStableOrderingAndWriterFailure(t *testing.T) {
	t.Parallel()
	var first, second bytes.Buffer
	if err := writeSessionDiagnostics(&first, ModeUserSession, "C", nil, []string{"USER=private", "HOME=/private", "UNKNOWN=secret"}); err != nil {
		t.Fatal(err)
	}
	if err := writeSessionDiagnostics(&second, ModeUserSession, "C", nil, []string{"UNKNOWN=secret", "HOME=/private", "USER=private"}); err != nil {
		t.Fatal(err)
	}
	if first.String() != second.String() {
		t.Fatalf("diagnostics depend on environment order: %q vs %q", first.String(), second.String())
	}
	err := writeSessionDiagnostics(failingOutput{io.ErrClosedPipe}, ModeUserSession, "C", nil, nil)
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("writer error lost: %v", err)
	}
}
