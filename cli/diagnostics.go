package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
)

type environmentDiagnostic struct {
	Presence string `json:"presence"`
	Count    int    `json:"count"`
	Syntax   string `json:"syntax,omitempty"`
}

type sessionDiagnostics struct {
	Mode    string `json:"mode"`
	Kind    string `json:"session_kind"`
	Account struct {
		Source string `json:"source"`
		UID    int    `json:"uid"`
		GID    int    `json:"gid"`
	} `json:"account"`
	Environment        map[string]environmentDiagnostic `json:"environment"`
	UndisclosedEntries int                              `json:"undisclosed_entries"`
	MalformedEntries   int                              `json:"malformed_entries"`
}

// No environment values or unrecognized names are rendered, including values
// under familiar names. Syntax is a shape check, not authorization or proof that
// a runtime directory or D-Bus session is actually usable.
func writeSessionDiagnostics(output io.Writer, mode OperatingMode, kind session.Kind, account *config.AccountInfo, environment []string) error {
	diagnostic := sessionDiagnostics{Mode: "unknown", Kind: "unknown", Environment: make(map[string]environmentDiagnostic)}
	if mode == ModeGettyLogin || mode == ModeUserSession {
		diagnostic.Mode = string(mode)
	}
	switch kind {
	case session.Console:
		diagnostic.Kind = "console"
	case session.Wayland:
		diagnostic.Kind = "wayland"
	case session.X11:
		diagnostic.Kind = "x11"
	}
	diagnostic.Account.Source = "process_credentials"
	diagnostic.Account.UID, diagnostic.Account.GID = os.Getuid(), os.Getgid()
	if account != nil {
		diagnostic.Account.Source = "authenticated_account"
		diagnostic.Account.UID, diagnostic.Account.GID = account.UID, account.GID
	}
	for _, name := range []string{
		"DBUS_SESSION_BUS_ADDRESS", "DESKTOP_SESSION", "HOME", "LANG", "LOGNAME", "PATH", "PWD", "SHELL", "TERM", "USER",
		"XDG_CURRENT_DESKTOP", "XDG_RUNTIME_DIR", "XDG_SEAT", "XDG_SESSION_CLASS", "XDG_SESSION_DESKTOP", "XDG_SESSION_ID", "XDG_SESSION_TYPE", "XDG_VTNR",
	} {
		diagnostic.Environment[name] = environmentDiagnostic{Presence: "absent"}
	}
	for _, entry := range environment {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || name == "" {
			diagnostic.MalformedEntries++
			continue
		}
		status, known := diagnostic.Environment[name]
		if !known {
			diagnostic.UndisclosedEntries++
			continue
		}
		status.Count++
		status.Presence = "present"
		if value == "" {
			status.Presence = "empty"
		}
		status.Syntax = diagnosticSyntax(name, value)
		diagnostic.Environment[name] = status
	}
	if err := json.NewEncoder(output).Encode(diagnostic); err != nil {
		return fmt.Errorf("write session diagnostics: %w", err)
	}
	return nil
}

func diagnosticSyntax(name, value string) string {
	if !utf8.ValidString(value) {
		return "invalid_utf8"
	}
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "control_characters"
	}
	if value == "" {
		return "empty"
	}
	switch name {
	case "HOME", "PWD", "SHELL", "XDG_RUNTIME_DIR":
		if !filepath.IsAbs(value) {
			return "relative_path"
		}
	case "XDG_SESSION_TYPE":
		if value != "tty" && value != "x11" && value != "wayland" {
			return "unexpected_session_type"
		}
	}
	return "present"
}
