package auth

import (
	"fmt"
	"io"
	"strings"

	"golang.org/x/term"
)

// NoticeStyle classifies informational or error messages produced by PAM conversation callbacks.
type NoticeStyle int

const (
	NoticeInfo NoticeStyle = iota
	NoticeError
)

// Notice represents a single informational or error message emitted during PAM stages.
type Notice struct {
	Style NoticeStyle
	Text  string
}

// FlushNotices writes buffered PAM notices to stdout/stderr without altering internal whitespace
// (such as MOTD formatting), skipping empty/whitespace-only entries.
func FlushNotices(notices []Notice, stdout, stderr io.Writer) error {
	for _, n := range notices {
		if strings.TrimSpace(n.Text) == "" {
			continue
		}
		out := stdout
		if n.Style == NoticeError {
			out = stderr
		}
		if out == nil {
			return fmt.Errorf("PAM notice output is unavailable")
		}
		if strings.HasSuffix(n.Text, "\n") {
			if _, err := fmt.Fprint(out, n.Text); err != nil {
				return fmt.Errorf("write PAM notice: %w", err)
			}
		} else {
			if _, err := fmt.Fprintln(out, n.Text); err != nil {
				return fmt.Errorf("write PAM notice: %w", err)
			}
		}
	}
	return nil
}

// LoginSession represents an authenticated PAM transaction lifecycle.
type LoginSession interface {
	Username() string
	SetEnv(key, value string) error
	OpenSession() error
	Env() ([]string, error)
	DrainNotices() []Notice
	CloseSession() error
}

// Authenticator validates user credentials.
type Authenticator interface {
	Authenticate(username, password string) (LoginSession, error)
}

// PasswordReader replaces only hidden terminal input for one invocation.
type PasswordReader func(int) ([]byte, error)

// PromptCredentials reads username and password from terminal streams.
func PromptCredentials(in io.Reader, out io.Writer) (string, string, error) {
	return PromptCredentialsWithOptions(in, out)
}

// PromptCredentialsWithOptions accepts PasswordReader overrides; the last wins.
// The production reader uses in's descriptor, never process-global stdin.
func PromptCredentialsWithOptions(in io.Reader, out io.Writer, opts ...any) (string, string, error) {
	readPassword := PasswordReader(term.ReadPassword)
	for _, raw := range opts {
		switch option := raw.(type) {
		case PasswordReader:
			if option == nil {
				return "", "", fmt.Errorf("nil password reader")
			}
			readPassword = option
		default:
			return "", "", fmt.Errorf("unsupported credential option %T", raw)
		}
	}

	if _, err := fmt.Fprint(out, "login: "); err != nil {
		return "", "", err
	}
	usernameRaw, err := readPromptLine(in)
	if err != nil {
		return "", "", err
	}
	username := strings.TrimSpace(usernameRaw)
	if username == "" {
		return "", "", fmt.Errorf("username cannot be empty")
	}

	if _, err := fmt.Fprint(out, "password: "); err != nil {
		return "", "", err
	}
	fd := -1
	if input, ok := in.(interface{ Fd() uintptr }); ok {
		fd = int(input.Fd())
	}
	passwordBytes, err := readPassword(fd)
	if err != nil {
		return "", "", err
	}
	if _, err := fmt.Fprintln(out); err != nil {
		return "", "", err
	}
	return username, string(passwordBytes), nil
}

// Reading one byte at a time prevents a visible prompt from buffering input
// belonging to the subsequent hidden prompt on the same terminal descriptor.
func readPromptLine(input io.Reader) (string, error) {
	var line strings.Builder
	var next [1]byte
	for line.Len() < 4096 {
		if _, err := io.ReadFull(input, next[:]); err != nil {
			return "", err
		}
		if next[0] == '\n' {
			return line.String(), nil
		}
		line.WriteByte(next[0])
	}
	return "", fmt.Errorf("authentication prompt response exceeds 4096 bytes")
}
