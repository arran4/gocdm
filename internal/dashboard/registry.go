package dashboard

import (
	"context"
	"fmt"
	"maps"
)

// A module can later expose an optional focus contract without making every
// read-only panel focusable or changing the central control keyboard handling.
type Focusable interface{ CanFocus() bool }
type Definition struct {
	Title        string
	AccountOnly  bool
	Presentation string
	Validate     func([]string) error
	Read         func(context.Context, Source, []string) []string
}
type Registry map[string]Definition

// Register adds a provider and its aliases atomically. A duplicate name,
// including a collision between aliases, is an error even if the definitions
// happen to be identical.
func (r Registry) Register(id string, def Definition, aliases ...string) error {
	if r == nil {
		return fmt.Errorf("nil dashboard registry")
	}
	if def.Title == "" || def.Validate == nil || (def.Read == nil) == (def.Presentation == "") {
		return fmt.Errorf("invalid dashboard definition for %q", id)
	}
	names := append([]string{id}, aliases...)
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if !namePattern.MatchString(name) || name == "none" {
			return fmt.Errorf("invalid dashboard provider name %q", name)
		}
		if _, exists := r[name]; exists || seen[name] {
			return fmt.Errorf("duplicate dashboard provider %q", name)
		}
		seen[name] = true
	}
	for _, name := range names {
		r[name] = def
	}
	return nil
}

var registered = make(Registry)

// MustRegister is called from provider package init functions. A bad or
// duplicate registration is a programming error and fails startup. It must
// not read host or account data; collectors run only through Collect.
func MustRegister(id string, def Definition, aliases ...string) {
	if err := registered.Register(id, def, aliases...); err != nil {
		panic(err)
	}
}

// Registered returns an independent snapshot after provider imports have been
// initialized. Import builtins for the complete standard catalog.
func Registered() Registry {
	return maps.Clone(registered)
}
