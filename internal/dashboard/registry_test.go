package dashboard

import (
	"context"
	"testing"
)

func TestRegistryRegistrationAtomic(t *testing.T) {
	r := make(Registry)
	def := Definition{
		Title: "Fixture",
		Validate: func([]string) error {
			t.Fatal("validation during registration")
			return nil
		},
		Read: func(context.Context, Source, []string) []string {
			t.Fatal("collection during registration")
			return nil
		},
	}
	if err := r.Register("fixture.v1", def, "fixture"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		aliases []string
	}{
		{"fixture.v1", []string{"fresh"}},
		{"new.v1", []string{"fresh", "fixture"}},
		{"new.v1", []string{"fresh", "fresh"}},
		{"new.v1", []string{"new.v1"}},
		{"new.v1", []string{"fresh", "bad selector"}},
		{"none", nil},
	} {
		if err := r.Register(c.name, def, c.aliases...); err == nil {
			t.Fatalf("accepted duplicate or invalid name: %v", c)
		}
		if len(r) != 2 || r["fixture"].Title != "Fixture" || r["fixture.v1"].Title != "Fixture" {
			t.Fatalf("partial registration after error: %v", r)
		}
	}
	for _, bad := range []Definition{
		{},
		{Title: "Missing validator", Read: def.Read},
		{Title: "Missing collector", Validate: def.Validate},
		{Title: "Ambiguous", Validate: def.Validate, Read: def.Read, Presentation: "motd"},
	} {
		if err := r.Register("bad.v1", bad); err == nil {
			t.Fatalf("accepted invalid definition: %+v", bad)
		}
	}
}
