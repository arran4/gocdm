package auth

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestPromptCredentials(t *testing.T) {
	t.Parallel()
	in := descriptorReader{Reader: strings.NewReader("alice\n"), descriptor: 42}
	readPassword := PasswordReader(func(fd int) ([]byte, error) {
		if fd != 42 {
			t.Fatalf("hidden prompt used descriptor %d, want supplied descriptor 42", fd)
		}
		return []byte("secret"), nil
	})
	var out bytes.Buffer

	username, password, err := PromptCredentialsWithOptions(in, &out, readPassword)
	if err != nil {
		t.Fatalf("PromptCredentials failed: %v", err)
	}
	if username != "alice" {
		t.Fatalf("username = %q, want %q", username, "alice")
	}
	if password != "secret" {
		t.Fatalf("password = %q, want %q", password, "secret")
	}
	if got := out.String(); got != "login: password: \n" {
		t.Fatalf("prompt output = %q", got)
	}
}

func TestPromptCredentialsPasswordError(t *testing.T) {
	t.Parallel()
	failure := errors.New("boom")
	_, _, err := PromptCredentialsWithOptions(strings.NewReader("alice\n"), &bytes.Buffer{}, PasswordReader(func(int) ([]byte, error) { return nil, failure }))
	if !errors.Is(err, failure) {
		t.Fatalf("hidden input failure lost: %v", err)
	}
}

type descriptorReader struct {
	io.Reader
	descriptor uintptr
}

func (r descriptorReader) Fd() uintptr { return r.descriptor }

func TestCredentialOptionsAreLocalAndLastWins(t *testing.T) {
	t.Parallel()
	first := PasswordReader(func(int) ([]byte, error) { t.Fatal("earlier password reader called"); return nil, nil })
	last := PasswordReader(func(int) ([]byte, error) { return []byte("last"), nil })
	_, password, err := PromptCredentialsWithOptions(strings.NewReader("alice\n"), &bytes.Buffer{}, first, last)
	if err != nil || password != "last" {
		t.Fatalf("password option precedence failed: error=%v", err)
	}
	_, _, err = PromptCredentialsWithOptions(strings.NewReader(""), &bytes.Buffer{}, true)
	if err == nil {
		t.Fatal("unknown credential option accepted")
	}
}
