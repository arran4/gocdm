package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
)

type diagnosticSeverity string

const (
	diagOK          diagnosticSeverity = "ok"
	diagWarning     diagnosticSeverity = "warning"
	diagError       diagnosticSeverity = "error"
	diagUnavailable diagnosticSeverity = "unavailable"
	diagNotChecked  diagnosticSeverity = "not_checked"
	diagInfo        diagnosticSeverity = "info"
)

type diagnosticStage string

const (
	diagStartup   diagnosticStage = "startup"
	diagSelection diagnosticStage = "selection"
	diagSession   diagnosticStage = "session"
)

type diagnosticFinding struct {
	ID       string             `json:"id"`
	Severity diagnosticSeverity `json:"severity"`
	Stage    diagnosticStage    `json:"stage"`
	Evidence string             `json:"evidence"`
}

type healthReport struct {
	Requested ModeSelection       `json:"requested_mode"`
	Mode      OperatingMode       `json:"mode"`
	Findings  []diagnosticFinding `json:"findings"`
	display   dialog.Diagnostics
}

// Finding evidence comes from fixed strings or validated numeric/kernel values.
// Raw config errors, file contents and environment values stay out of reports.
func (report *healthReport) record(stage diagnosticStage, id string, severity diagnosticSeverity, evidence string) {
	if report == nil {
		return
	}
	safe := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '�'
		}
		return r
	}, evidence))
	finding := diagnosticFinding{id, severity, stage, string(safe[:min(len(safe), 512)])}
	if i := slices.IndexFunc(report.Findings, func(previous diagnosticFinding) bool { return previous.ID == id }); i >= 0 {
		report.Findings[i] = finding
		return
	}
	report.Findings = append(report.Findings, finding)
}

func (report *healthReport) count(severities ...diagnosticSeverity) int {
	count := 0
	for _, finding := range report.Findings {
		if slices.Contains(severities, finding.Severity) {
			count++
		}
	}
	return count
}

func (report *healthReport) text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "GoCDM health · requested %s · assessed %s\n\n", report.Requested, report.Mode)
	for _, f := range report.Findings {
		fmt.Fprintf(&out, "%s · %s · %s\n  %s\n", f.Severity, f.Stage, f.ID, f.Evidence)
	}
	return out.String()
}

func (report *healthReport) dialogOption() dialog.DiagnosticsOption {
	if report == nil {
		return dialog.DiagnosticsOption{}
	}
	warnings, failures := report.count(diagWarning), report.count(diagError)
	report.display.Report = report.text()
	report.display.Summary = "F2: Diagnostics"
	report.display.ShortSummary = "F2"
	if failures > 0 {
		report.display.Summary = fmt.Sprintf("[!] %d issues · F2: Diagnostics", warnings+failures)
		report.display.ShortSummary = fmt.Sprintf("[!] %d · F2", warnings+failures)
	} else if warnings > 0 {
		label := "warnings"
		if warnings == 1 {
			label = "warning"
		}
		report.display.Summary = fmt.Sprintf("[!] %d %s · F2: Diagnostics", warnings, label)
		report.display.ShortSummary = fmt.Sprintf("[!] %d · F2", warnings)
	}
	report.display.Acknowledge = warnings > 0
	return dialog.DiagnosticsOption{Diagnostics: &report.display}
}

func (report *healthReport) writeStage(output io.Writer, stage diagnosticStage) error {
	if report == nil {
		return nil
	}
	for _, finding := range report.Findings {
		if finding.Stage != stage || (finding.Severity != diagWarning && finding.Severity != diagError) {
			continue
		}
		if _, err := fmt.Fprintf(output, "GoCDM diagnostics [%s] %s: %s\n", finding.Severity, finding.ID, finding.Evidence); err != nil {
			return fmt.Errorf("write login diagnostics: %w", err)
		}
	}
	return nil
}

func (report *healthReport) showStage(ctx context.Context, request Selection, output io.Writer, stage diagnosticStage) error {
	if report == nil {
		return nil
	}
	if request.ConsoleLogin {
		return report.writeStage(output, stage)
	}
	if slices.ContainsFunc(report.Findings, func(f diagnosticFinding) bool {
		return f.Stage == stage && (f.Severity == diagWarning || f.Severity == diagError)
	}) {
		return dialog.ShowDiagnostics(report.text(), dialog.ContextOption{Context: ctx})
	}
	return nil
}

func (report *healthReport) checkSessionAudit(uid int) {
	if report == nil {
		return
	}
	loginUID, available := readSystemLoginUID()
	sessionID, sessionAvailable := healthAuditSession()
	switch {
	case !available:
		report.record(diagSession, "audit-session", diagUnavailable, "The platform did not expose an audit login identity.")
	case loginUID == unsetLoginUID:
		report.record(diagSession, "audit-session", diagInfo, "The PAM session left the audit login identity unset. Audit attribution depends on the system PAM policy.")
	case loginUID != uint32(uid):
		report.record(diagSession, "audit-session", diagWarning, "The audit login identity differs from the authenticated account.")
	case !sessionAvailable || sessionID == unsetLoginUID:
		report.record(diagSession, "audit-session", diagUnavailable, "The audit login UID matches the authenticated account. An audit session ID was not available.")
	default:
		report.record(diagSession, "audit-session", diagOK, "The audit login UID matches the authenticated account and the kernel assigned an audit session ID.")
	}
}

type healthProbe struct {
	process ProcessContext
	vt      func(Streams) (loginVT, error)
	seat    func(context.Context) bool
	thread  func() (bool, bool)
	service func(string) bool
	tool    func(string) (string, error)
	pam     bool
}

func systemHealth() healthProbe {
	return healthProbe{
		process: defaultProcessContext(), vt: readLoginVT, seat: healthLogindSeat,
		thread: healthPAMThread, service: knownPAMService, tool: exec.LookPath, pam: auth.PAMAvailable,
	}
}

func (probe healthProbe) startup(ctx context.Context, request Selection, mode OperatingMode, modeErr error, cfg *config.Config, configErr error, streams Streams) *healthReport {
	report := &healthReport{Requested: request.Mode, Mode: mode}
	record := func(id string, severity diagnosticSeverity, evidence string) {
		report.record(diagStartup, id, severity, evidence)
	}
	if modeErr != nil {
		if !probe.process.SupportsLogin {
			record("operating-mode", diagError, "This platform does not support the requested direct login mode.")
		} else {
			record("operating-mode", diagWarning, "The current process cannot act as getty. Checks describe the requested configuration where possible.")
		}
	} else {
		record("operating-mode", diagOK, "The operating mode resolves in the current execution context.")
	}
	record("platform", diagInfo, "GoCDM platform: "+probe.process.GOOS+" ("+probe.process.SupportTier+").")
	switch {
	case probe.process.UID != probe.process.EUID:
		record("privileges", diagError, "Real and effective user IDs differ. GoCDM requires an ordinary executable.")
	case probe.process.EUID == 0:
		record("privileges", diagInfo, "The current process has effective UID 0.")
	default:
		record("privileges", diagInfo, "The current process has unprivileged credentials.")
	}
	if configErr != nil {
		record("configuration", diagError, "Could not read or validate configuration for this mode. Check the path, permissions and syntax.")
	} else {
		record("configuration", diagOK, "Configuration parsed under the applicable file access policy, or built-in defaults were selected.")
	}
	if mode == ModeGettyLogin {
		probe.getty(ctx, report, request, cfg, streams, modeErr == nil)
	} else {
		record("login-context", diagNotChecked, "Direct login prerequisites do not apply to an authenticated user selector.")
	}
	report.record(diagSelection, "selected-session", diagNotChecked, "Executable and account checks need a selected session and its execution context.")
	report.record(diagSelection, "selected-executable", diagNotChecked, "The executable and its tools must be resolved with the authenticated account's final environment.")
	report.record(diagSession, "session-registration", diagNotChecked, "Registration, runtime directory and audit identity require an actual PAM session.")
	return report
}

func (probe healthProbe) getty(ctx context.Context, report *healthReport, request Selection, cfg *config.Config, streams Streams, inContext bool) {
	record := func(id string, severity diagnosticSeverity, evidence string) {
		report.record(diagStartup, id, severity, evidence)
	}
	switch {
	case !probe.pam:
		record("pam-service", diagError, "This binary was built without PAM. Direct authentication is unavailable.")
	case probe.service(request.PAMService):
		record("pam-service", diagOK, "A service file was found in a standard PAM directory. Module availability and policy follow the actual PAM transaction.")
	default:
		record("pam-service", diagUnavailable, "A service file was not found in the inspected PAM directories. The system PAM policy may use other paths or fallback rules.")
	}

	var terminal loginVT
	if inContext {
		var err error
		terminal, err = probe.vt(streams)
		switch {
		case err != nil:
			record("login-terminal", diagWarning, "The current terminal could not be verified for direct graphical login.")
		case terminal.number == "":
			record("login-terminal", diagUnavailable, "This input is outside a verified Linux virtual terminal. Direct X11 login requires a controlling VT.")
		default:
			record("login-terminal", diagOK, "The current session owns the foreground on "+terminal.tty()+".")
		}
	} else {
		record("login-terminal", diagNotChecked, "Terminal ownership must be checked from the intended getty invocation.")
	}
	if probe.seat(ctx) {
		record("logind", diagOK, "A logind seat0 is available. Registration for a specific login is checked after PAM opens the session.")
	} else {
		record("logind", diagUnavailable, "A logind seat0 was not detected. Local graphical startup may rely on a different seat manager.")
	}
	var uid uint32
	var auditAvailable bool
	if probe.process.ReadLoginUID != nil {
		uid, auditAvailable = probe.process.ReadLoginUID()
	}
	if !auditAvailable {
		record("audit-baseline", diagUnavailable, "Linux audit login identity is unavailable in this context.")
	} else if uid != unsetLoginUID {
		record("audit-baseline", diagWarning, "The process already has an audit login identity. A fresh getty normally starts with an unset identity.")
	} else {
		record("audit-baseline", diagOK, "The initial audit login identity is unset.")
	}
	if leader, checked := probe.thread(); !checked || !inContext || !probe.pam || probe.process.EUID != 0 {
		record("pam-thread", diagNotChecked, "PAM thread ownership applies to the actual Linux direct-login executable.")
	} else if !leader {
		record("pam-thread", diagError, "Direct login is running off the Linux process leader, which cannot establish the audit identity through PAM.")
	} else {
		record("pam-thread", diagOK, "The current thread is the Linux process leader.")
	}
	if cfg == nil || !slices.Contains(cfg.FlagList, "X") {
		record("x11-prerequisites", diagNotChecked, "No X11 command is explicitly selected by these settings. X11 requirements apply when an X11 session is selected.")
		return
	}
	if terminal.number != "" {
		if _, err := planX11LoginVT(cfg.XTTY, terminal, cfg.ServerArgs); err != nil {
			record("x11-terminal-policy", diagWarning, "Configured X11 terminal or server arguments conflict with the verified login terminal. A console login may still work.")
		}
	}
	for _, utility := range []string{"startx", "xinit"} {
		if _, err := probe.tool(utility); err != nil {
			record("x11-prerequisites", diagWarning, utility+" is unavailable on the current PATH. The authenticated account's PATH is checked at launch.")
			return
		}
	}
	record("x11-prerequisites", diagOK, "startx and xinit were found on the current PATH.")
}

func knownPAMService(name string) bool {
	if name == "" {
		name = "login"
	}
	if len(name) > 128 || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return false
	}
	for _, dir := range []string{"/etc/pam.d", "/usr/lib/pam.d", "/usr/share/pam/pam.d"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func doctorConfiguration(request Selection, mode OperatingMode) (*config.Config, error) {
	if runtime.GOOS == "windows" {
		return loadInvocationConfig(request, mode)
	}
	if mode == ModeGettyLogin {
		return config.NewLoader(config.ConfigPaths{System: config.SystemConfigPath}, trustedConfigFiles{}).LoadSystem(request.ConfigPath)
	}
	home, _ := os.UserHomeDir()
	return config.NewLoader(config.ConfigPaths{Home: home, XDGConfigHome: os.Getenv("XDG_CONFIG_HOME"), System: config.SystemConfigPath}, regularConfigFiles{}).Load(request.ConfigPath)
}

func runDoctor(ctx context.Context, request Selection, asJSON bool, streams Streams, probe healthProbe, configure ConfigurationOperation) (bool, error) {
	streams = streams.defaults()
	mode, _, modeErr := ResolveOperatingMode(request.Mode, probe.process, false)
	if modeErr != nil {
		mode = ModeGettyLogin // Assess the intended configuration from this context.
	}
	cfg, cfgErr := configure(request, mode)
	report := probe.startup(ctx, request, mode, modeErr, cfg, cfgErr, streams)
	var err error
	if asJSON {
		encoder := json.NewEncoder(streams.Out)
		encoder.SetIndent("", "  ")
		err = encoder.Encode(report)
	} else {
		_, err = io.WriteString(streams.Out, report.text())
	}
	return report.count(diagError) != 0, err
}
