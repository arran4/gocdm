package config

import (
	"os"
	"testing"
)

func TestStateLoadSave(t *testing.T) {
	// We need to mock user home dir. Set both HOME (unix) and USERPROFILE (windows)
	// so os.UserHomeDir resolves to the temp directory on all supported platforms.
	tmpHome, err := os.MkdirTemp("", "gocdm-home")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpHome)

	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)

	// Test load when file does not exist
	state, err := LoadState()
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	if state.LastSession != "" {
		t.Errorf("Expected empty last session, got %s", state.LastSession)
	}

	// Test save
	if err := SaveStateAt(tmpHome, "my-session"); err != nil {
		t.Fatalf("SaveState failed: %v", err)
	}

	// Test load after save
	state, err = LoadState()
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	if state.LastSession != "my-session" {
		t.Errorf("Expected last session 'my-session', got '%s'", state.LastSession)
	}
}

func TestDecodeStateInvalidJSON(t *testing.T) {
	if _, err := decodeState([]byte("invalid json")); err == nil {
		t.Fatal("expected error decoding invalid JSON state")
	}
}
