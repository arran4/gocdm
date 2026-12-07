package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/arran4/gocdm/config"
)

func TestHealthEvaluatesTheIntendedGettyContext(t *testing.T) {
	t.Parallel()
	probe := healthProbe{
		process: ProcessContext{
			UID: 1000, EUID: 1000, GOOS: "linux", SupportTier: "primary", SupportsLogin: true,
			Getenv:       func(string) string { return "private\x1b[32menvironment" },
			ReadLoginUID: func() (uint32, bool) { return unsetLoginUID, true },
		},
		vt: func(Streams) (loginVT, error) {
			t.Fatal("assessed the desktop's descriptor as a getty VT")
			return loginVT{}, nil
		},
		seat:    func(context.Context) bool { return false },
		thread:  func() (bool, bool) { return false, true },
		service: func(string) bool { return false },
		pam:     true,
	}
	findings := func(asJSON bool, invalidConfig bool) healthReport {
		var output bytes.Buffer
		bad, err := runDoctor(context.Background(), Selection{Mode: ModeSelectLogin}, asJSON,
			Streams{In: strings.NewReader(""), Out: &output, Err: io.Discard}, probe,
			func(_ Selection, mode OperatingMode) (*config.Config, error) {
				if mode != ModeGettyLogin {
					t.Fatal("used desktop configuration policy instead of the intended login mode")
				}
				if invalidConfig {
					return nil, errors.New("private\x1b[32mconfig text")
				}
				return config.DefaultConfig(), nil
			})
		if err != nil || bad != invalidConfig {
			t.Fatalf("configuration report failed=%v error=%v", bad, err)
		}
		if strings.Contains(output.String(), "private") || strings.ContainsRune(output.String(), '\x1b') {
			t.Fatal("sensitive context appeared in the report")
		}
		if !asJSON {
			return healthReport{}
		}
		var report healthReport
		if err := json.Unmarshal(output.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		return report
	}
	report := findings(true, false)
	want := map[string]diagnosticSeverity{
		"operating-mode": diagWarning, "configuration": diagOK, "login-terminal": diagNotChecked,
		"pam-service": diagUnavailable, "logind": diagUnavailable, "audit-baseline": diagOK,
		"pam-thread": diagNotChecked, "selected-session": diagNotChecked, "session-registration": diagNotChecked,
	}
	for _, finding := range report.Findings {
		if severity, ok := want[finding.ID]; ok {
			if finding.Severity != severity || finding.Evidence == "" || finding.Stage == "" {
				t.Errorf("%s: %+v, want severity %s", finding.ID, finding, severity)
			}
			delete(want, finding.ID)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing findings: %v", want)
	}
	findings(false, true)
}

func TestStartupFindingsAreInvocationLocal(t *testing.T) {
	t.Parallel()
	probe := healthProbe{
		process: ProcessContext{
			EUID: 0, SupportsLogin: true,
			ReadLoginUID: func() (uint32, bool) { return unsetLoginUID, true },
		},
		vt:      func(Streams) (loginVT, error) { return loginVT{"3"}, nil },
		seat:    func(context.Context) bool { return true },
		thread:  func() (bool, bool) { return true, true },
		service: func(string) bool { return true },
		tool:    func(string) (string, error) { return "", errors.New("missing") },
		pam:     true,
	}
	cfg := &config.Config{FlagList: []string{"X"}, XTTY: "9"}
	report := probe.startup(context.Background(), Selection{Mode: ModeSelectLogin}, ModeGettyLogin, nil, cfg, nil, Streams{})
	if report.count(diagWarning) != 2 || report.count(diagError) != 0 {
		t.Fatalf("advisory terminal and tools not identified:\n%s", report.text())
	}
	var output bytes.Buffer
	if err := report.writeStage(&output, diagStartup); err != nil {
		t.Fatal(err)
	}
	if strings.Count(output.String(), "GoCDM diagnostics") != 2 || !strings.Contains(output.String(), "x11-terminal-policy") {
		t.Fatalf("unexpected console output %q", output.String())
	}
	probe.pam = false
	noPAM := probe.startup(context.Background(), Selection{Mode: ModeSelectLogin}, ModeGettyLogin, nil, cfg, nil, Streams{})
	if noPAM.count(diagError) != 1 || report.count(diagError) != 0 {
		t.Fatal("nopam state was not isolated from the original report")
	}
}
