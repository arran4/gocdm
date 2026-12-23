package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"testing"

	"github.com/arran4/gocdm/auth"
	"github.com/arran4/gocdm/cmd"
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/x11"
)

// sessionScenario groups the independently replaceable application operations
// used by the existing login scenarios. Every test owns its own instance.
type sessionScenario struct {
	process        ProcessContext
	configure      ConfigurationOperation
	configFiles    *config.Loader
	authentication authenticationServices
	selector       sessionSelector
	planner        launchPlanner
	executor       sessionExecutor
	streams        Streams
	userX          func([]string, int, string, bool, int, bool, string, []string, []string) error
}

func newSessionScenario(t *testing.T) *sessionScenario {
	t.Helper()
	scenario := &sessionScenario{process: defaultProcessContext(), authentication: newAuthenticationServices(), selector: newSessionSelector(), planner: newLaunchPlanner(), executor: newSessionExecutor(), streams: Streams{In: bytes.NewReader(nil), Out: io.Discard, Err: io.Discard}}
	// Environment-integration scenarios intentionally resolve process input at run.
	scenario.executor.environment.base = nil
	scenario.configure = loadInvocationConfig
	scenario.authentication.tty = func(io.Reader) (string, error) { return "tty2", nil }
	scenario.authentication.newAuthenticator = func(string) auth.ConversationAuthenticator { return mockAuthenticator{} }
	return scenario
}

// useConfigFixture exercises the real loader with an embedded, explicit config.
func (scenario *sessionScenario) useConfigFixture(name string) string {
	scenario.configFiles = config.NewLoader(config.ConfigPaths{}, scenarioFixtures)
	scenario.configure = func(request Selection, mode OperatingMode) (*config.Config, error) {
		if mode == ModeGettyLogin {
			return scenario.configFiles.LoadSystem(request.ConfigPath)
		}
		return scenario.configFiles.Load(request.ConfigPath)
	}
	return "testdata/scenarios/" + name
}

func mockUnsupported(t *testing.T, scenario *sessionScenario) {
	t.Helper()
	scenario.process.SupportsLogin = true
	scenario.process.SupportTier = "primary"
	scenario.planner.supportsX = true
}

func (scenario *sessionScenario) run(request Selection, exit func(int)) {
	executor := scenario.executor
	if executor.environment.base == nil {
		executor.environment.base = os.Environ()
	}
	executor.environment.directory = func(home string, out io.Writer) (string, error) {
		return resolveSessionCwdWithStat(home, scenario.process.Stat, out)
	}
	executor.environment.currentVT = func() string { return currentVTFromContext(scenario.process) }
	executor.state.uid = scenario.process.EUID
	executor.programs.lookPath = scenario.planner.lookPath
	if scenario.userX != nil {
		original := executor.programs.launchX
		executor.programs.launchX = func(options x11.LaunchOptions) error {
			if options.UID != nil {
				return original(options)
			}
			return scenario.userX(options.Bin, options.Display, options.VT, options.ConsoleKit, options.CKTimeout, options.AltStartX, options.StartXLog, options.ServerArgs, options.Env)
		}
	}
	selector := scenario.selector
	selector.files.loadUser = func(path string, account *config.AccountInfo) (*config.Config, error) {
		if scenario.configFiles != nil {
			return scenario.configFiles.LoadForUser(path, account.HomeDir, account.UID, scenario.process.EUID == 0 && account.UID != 0)
		}
		return config.LoadConfigForUser(path, account.HomeDir, account.UID, scenario.process.EUID == 0 && account.UID != 0)
	}
	planner := scenario.planner
	planner.supportTier = scenario.process.SupportTier
	planner.loginVT = func(Streams) (loginVT, error) {
		vt := currentVTFromContext(scenario.process)
		if vt == "" {
			vt = "2" // The scenario's authentication descriptor is tty2.
		}
		return loginVT{number: vt}, nil
	}
	err := RunSession(request, SessionContext{Context: context.Background()}, scenario.process, scenario.streams, scenario.configure, AuthenticationOperation(scenario.authentication.run), SelectionOperation(selector.choose), PlanningOperation(planner.plan), ExecutionOperation(executor.run))
	if err == nil {
		return
	}
	code := 1
	var explicit *cmd.ErrExitCode
	if errors.As(err, &explicit) {
		code, err = explicit.Code, explicit.Err
	}
	if err != nil {
		fmt.Fprintln(scenario.streams.Err, err)
	}
	exit(code)
}

type testConversation struct {
	responses []string
	index     int
	notices   []auth.Notice
}

func (conversation *testConversation) Prompt(prompt auth.Prompt) (string, error) {
	conversation.notices = append(conversation.notices, prompt.Notices...)
	if conversation.index >= len(conversation.responses) {
		return "", auth.ErrConversationCancelled
	}
	response := conversation.responses[conversation.index]
	conversation.index++
	return response, nil
}
func (conversation *testConversation) Messages(notices []auth.Notice) error {
	conversation.notices = append(conversation.notices, notices...)
	return nil
}
func testConversationCredentials(conversation auth.Conversation) (string, string, error) {
	username, err := conversation.Prompt(auth.Prompt{Style: auth.PromptVisible, Text: "Account: "})
	if err != nil {
		return "", "", err
	}
	response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptHidden, Text: "Challenge: "})
	if err != nil {
		return "", "", err
	}
	return username, response, nil
}

func currentUsername() string {
	if envUser := os.Getenv("USER"); envUser != "" {
		return envUser
	}
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}
