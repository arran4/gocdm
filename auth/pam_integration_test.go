//go:build pam_integration && !nopam && linux

package auth

import (
	"bytes"
	"embed"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"text/template"

	"github.com/msteinert/pam/v2"
)

//go:embed testdata/pam/*
var nativePAMFixtures embed.FS

func TestIsolatedNativePAMConversation(t *testing.T) {
	if !pam.CheckPamHasStartConfdir() {
		t.Skip("PAM lacks pam_start_confdir; no host policy fallback is permitted")
	}
	compiler, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("isolated PAM module requires cc and PAM headers")
	}
	root := t.TempDir()
	source, err := nativePAMFixtures.ReadFile("testdata/pam/fixture.c")
	if err != nil {
		t.Fatal(err)
	}
	sourcePath, modulePath := filepath.Join(root, "fixture.c"), filepath.Join(root, "fixture.so")
	if err := os.WriteFile(sourcePath, source, 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(compiler, "-fPIC", "-shared", "-Wall", "-Wextra", "-Werror", "-o", modulePath, sourcePath, "-lpam")
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("compile isolated PAM fixture: %v\n%s", err, output)
	}
	serviceTemplate, err := template.ParseFS(nativePAMFixtures, "testdata/pam/service.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, option string }{{"ordinary", ""}, {"expired-token", "change"}, {"rejected", ""}, {"cancelled", ""}, {"expired-account", "expired"}} {
		t.Run(test.name, func(t *testing.T) {
			configuration := t.TempDir()
			var policy bytes.Buffer
			if err := serviceTemplate.Execute(&policy, struct{ Module, Option string }{modulePath, test.option}); err != nil {
				t.Fatal(err)
			}
			const service = "gocdm-isolated-fixture"
			if err := os.WriteFile(filepath.Join(configuration, service), policy.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			responses := []string{"fixture-user", "fixture-password", "hardware-token", "654321"}
			if test.option == "change" {
				responses = append(responses, "fixture-current-token", "fixture-new-token", "fixture-new-token")
			}
			conversation := &scriptedConversation{responses: responses}
			if test.name == "rejected" {
				conversation.responses[1] = "wrong-fixture-secret"
			}
			if test.name == "cancelled" {
				conversation.failAt = 2
				conversation.failure = ErrConversationCancelled
			}
			uid, gid := os.Geteuid(), os.Getegid()
			transaction, err := runPAMConversation(conversation, "isolated-fixture", func(respond func(pamConvStyle, string) (string, error)) (pamHandle, error) {
				backend, err := pam.StartConfDir(service, "", pam.ConversationFunc(func(style pam.Style, text string) (string, error) {
					mapped, ok := mapPamStyle(style)
					if !ok {
						return respond(pamConvStyle(-1), text)
					}
					return respond(mapped, text)
				}), configuration)
				if err != nil {
					return nil, err
				}
				return &pamTxAdapter{tx: backend}, nil
			})
			if test.name == "rejected" || test.name == "cancelled" || test.name == "expired-account" {
				if err == nil || transaction != nil {
					t.Fatal("failed native conversation acquired a session")
				}
				if test.name == "rejected" && !RetryableAuthentication(err) {
					t.Fatalf("ordinary native rejection was not classified: %v", err)
				}
				if test.name == "cancelled" && (!errors.Is(err, ErrConversationCancelled) || RetryableAuthentication(err)) {
					t.Fatalf("native cancellation was lost: %v", err)
				}
				if test.name == "expired-account" && (!errors.Is(err, pam.ErrAcctExpired) || RetryableAuthentication(err)) {
					t.Fatalf("native account policy was bypassed: %v", err)
				}
				if strings.Contains(err.Error(), "wrong-fixture-secret") {
					t.Fatal("native failure disclosed a response")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := transaction.CloseSession(); err != nil {
					t.Errorf("native transaction cleanup: %v", err)
				}
			})
			if transaction.Username() != "fixture-user" {
				t.Fatal("native canonical identity was lost")
			}
			if err := transaction.SetEnv("XDG_SESSION_TYPE", "tty"); err != nil {
				t.Fatal(err)
			}
			if err := transaction.OpenSession(); err != nil {
				t.Fatal(err)
			}
			environment, err := transaction.Env()
			if err != nil {
				t.Fatal(err)
			}
			joined := "|" + strings.Join(environment, "|") + "|"
			for _, entry := range []string{"GOCDM_FIXTURE_CRED=established", "GOCDM_FIXTURE_OPEN=1", "XDG_SESSION_TYPE=tty"} {
				if !strings.Contains(joined, "|"+entry+"|") {
					t.Fatalf("native environment missing %q", entry)
				}
			}
			if test.option == "change" && !strings.Contains(joined, "|GOCDM_FIXTURE_CHANGED=1|") {
				t.Fatal("PAM token change was not completed")
			}
			if err := transaction.CloseSession(); err != nil {
				t.Fatal(err)
			}
			if err := transaction.CloseSession(); err != nil {
				t.Fatal(err)
			}
			if _, err := transaction.Env(); err == nil {
				t.Fatal("closed native environment appeared available")
			}
			if len(conversation.prompts) != len(responses) {
				t.Fatalf("native prompt count=%d want %d", len(conversation.prompts), len(responses))
			}
			styles := []PromptStyle{PromptVisible, PromptHidden, PromptVisible, PromptHidden}
			if test.option == "change" {
				styles = append(styles, PromptHidden, PromptHidden, PromptHidden)
			}
			var got []PromptStyle
			for _, prompt := range conversation.prompts {
				got = append(got, prompt.Style)
			}
			if !reflect.DeepEqual(got, styles) {
				t.Fatalf("native echo policy=%v", got)
			}
			want := []Notice{{NoticeInfo, "Native fixture banner"}, {NoticeInfo, "Native session notice"}, {NoticeInfo, "Native logout notice"}}
			if !reflect.DeepEqual(conversation.messages, want) {
				t.Fatalf("native notices=%v", conversation.messages)
			}
			if os.Geteuid() != uid || os.Getegid() != gid {
				t.Fatal("fixture changed process credentials")
			}
			if len(transaction.DrainNotices()) != 0 {
				t.Fatal("native notices would be delivered twice")
			}
		})
	}
}
