package config

import (
	"encoding/json"
	"fmt"
	"github.com/arran4/gocdm/session"
	"os"
	"path/filepath"
)

type State struct {
	Version       int        `json:"version,omitempty"`
	LastSessionID session.ID `json:"last_session_id,omitempty"`
	LastSession   string     `json:"last_session"`
}

func LoadState() (*State, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return &State{}, err
	}
	return LoadStateAt(home)
}

// LoadStateAt loads saved session state from home without privilege checks.
func LoadStateAt(home string) (*State, error) {
	return LoadStateForUser(home, -1)
}

// LoadStateForUser safely loads saved session state from home/.config/gocdm/state.json.
func LoadStateForUser(home string, expectedUID int) (*State, error) {
	if home == "" {
		return &State{}, fmt.Errorf("home directory not provided")
	}
	relPath := filepath.Join(".config", "gocdm", "state.json")
	data, err := SafeReadUserFile(home, relPath, expectedUID, true)
	if err != nil {
		if os.IsNotExist(err) {
			return &State{}, nil
		}
		return &State{}, err
	}

	return decodeState(data)
}

func decodeState(data []byte) (*State, error) {
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return &State{}, err
	}
	if state.Version < 0 || state.Version > 1 {
		return &State{}, fmt.Errorf("unsupported saved-state version %d", state.Version)
	}
	return &state, nil
}

// SaveStateAt saves lastSession under home/.config/gocdm/state.json safely without symlinks.
func SaveStateAt(home, lastSession string) error {
	return SafeSaveStateAt(home, lastSession, -1)
}

// SafeSaveStateAt saves lastSession under home/.config/gocdm/state.json atomically and safely.
// When expectedUID >= 0, it refuses to write non-root user state while running as root
// and verifies directory/file ownership without mutating permissions via chown.
func SafeSaveStateAt(home, lastSession string, expectedUID int) error {
	return SafeSaveSelectionAt(home, State{LastSession: lastSession}, expectedUID)
}

// SafeSaveSelectionAt persists a stable identity alongside the legacy display label.
// It retains the same real credential and descriptor checks as SafeSaveStateAt.
func SafeSaveSelectionAt(home string, state State, expectedUID int) error {
	if home == "" {
		return fmt.Errorf("home directory not provided")
	}
	if expectedUID >= 0 && os.Geteuid() == 0 && expectedUID != 0 {
		return fmt.Errorf("refusing to write user state in %q while running as root (expected uid %d)", home, expectedUID)
	}
	if err := ValidateHomeDir(home); err != nil {
		return err
	}

	state.Version = 1
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}

	return safeSaveStatePlatform(home, data, expectedUID)
}
