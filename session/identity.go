package session

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/arran4/gocdm/internal/commandline"
)

// ID identifies a logical session, independently of its display label or order.
type ID string

func DesktopID(kind Kind, filename string) ID {
	return ID(fmt.Sprintf("desktop:v1:%s:%s", kind, filepath.Base(filename)))
}

func ConfiguredID(kind Kind, command string) (ID, error) {
	if _, err := kind.XDGType(); err != nil {
		return "", err
	}
	arguments, err := commandline.Split(command)
	if err != nil {
		return "", err
	}
	if len(arguments) == 0 || arguments[0] == "" {
		return "", fmt.Errorf("session command is empty")
	}
	// JSON encoding of a string slice cannot fail and preserves argument borders.
	encoded, _ := json.Marshal(arguments)
	digest := sha256.Sum256(encoded)
	return ID(fmt.Sprintf("configured:v1:%s:%x", kind, digest)), nil
}

// Key supplies an identity for explicitly constructed sessions as well as those
// returned by discovery. Invalid session commands have no usable fallback key.
func (session Session) Key() ID {
	if session.ID != "" {
		return session.ID
	}
	key, err := ConfiguredID(session.Type, session.Exec)
	if err != nil {
		return ""
	}
	return key
}

// PreferredIndex uses stable identity first. A legacy display label is honored
// only when unique; a missing/stale identity never falls back to an ambiguous label.
func PreferredIndex(sessions []Session, id ID, legacyName string) int {
	if id != "" {
		for index, candidate := range sessions {
			if candidate.Key() == id {
				return index
			}
		}
		return 0
	}
	match := -1
	for index, candidate := range sessions {
		if legacyName != "" && candidate.Name == legacyName {
			if match >= 0 {
				return 0
			}
			match = index
		}
	}
	if match >= 0 {
		return match
	}
	return 0
}
