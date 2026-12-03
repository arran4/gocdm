package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/arran4/gocdm/cmd"
)

func TestInvocationPresenceAndStreams(t *testing.T) {
	for i := 0; i < 8; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			version := t.Name()
			root, err := NewRootWithOptions("gocdm", version, "none", "unknown", RootOptions{
				IO: CommandIO{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr},
			})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			root.CommandAction = func(c *RootCmd) error {
				calls++
				if c.login || c.tuiLogin || !c.seen["login"] || !c.seen["tuiLogin"] || c.rcfile != "version" {
					t.Fatalf("explicit false/positional values lost: login=%v tui=%v presence=%v rcfile=%q", c.login, c.tuiLogin, c.seen, c.rcfile)
				}
				return nil
			}
			if err := root.Execute([]string{"-login=false", "--tui-login=false", "--", "version"}); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"help"}, {"--help"}, {"version"}} {
				if err := root.Execute(args); err != nil {
					t.Fatal(err)
				}
			}
			if calls != 1 || stdout.String() != "Version: "+version+"\nCommit: none\nDate: unknown\n" || !strings.Contains(stderr.String(), "Usage: gocdm") {
				t.Fatalf("calls=%d stdout=%q stderr=%q", calls, stdout.String(), stderr.String())
			}
		})
	}
}

func TestProcessStatusAndRendering(t *testing.T) {
	for _, tc := range []struct {
		err     error
		code    int
		message string
	}{
		{nil, 0, ""},
		{&cmd.UsageError{Kind: cmd.UsageUnknownFlag, Message: "unknown flag"}, 2, "Error: unknown flag\n"},
		{errors.New("session failed"), 1, "Error: session failed\n"},
		{fmt.Errorf("child: %w", &cmd.ErrExitCode{Code: 17}), 17, ""},
		{&cmd.ErrExitCode{Code: 2, Err: errors.New("mode conflict")}, 2, "Error: mode conflict\n"},
	} {
		var output bytes.Buffer
		generatedRenderError(&output, tc.err)
		if code := generatedExitCode(tc.err); code != tc.code || output.String() != tc.message {
			t.Fatalf("error=%v: status=%d output=%q; want status=%d output=%q", tc.err, code, output.String(), tc.code, tc.message)
		}
	}
}
