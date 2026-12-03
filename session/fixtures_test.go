package session

import (
	"embed"
	"testing"
)

//go:embed testdata/scenarios/*
var scenarioFixtures embed.FS

func scenarioFixture(t testing.TB, name string) string {
	t.Helper()
	data, err := scenarioFixtures.ReadFile("testdata/scenarios/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
