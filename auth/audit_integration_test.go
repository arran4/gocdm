//go:build pam_integration && !nopam && linux

package auth

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/msteinert/pam/v2"
	"golang.org/x/sys/unix"
)

const auditTestOperation = "GOCDM_TEST_PAM_AUDIT_OPERATION"
const auditTestUnsupported = 77

func init() {
	if os.Getenv(auditTestOperation) == "leader" || os.Getenv(auditTestOperation) == "worker" {
		runtime.LockOSThread()
	}
}

func TestMain(m *testing.M) {
	switch os.Getenv(auditTestOperation) {
	case "leader":
		os.Exit(runAuditFixture(false))
	case "worker":
		result := make(chan int, 1)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			result <- runAuditFixture(true)
		}()
		os.Exit(<-result)
	default:
		os.Exit(m.Run())
	}
}

func TestNativeAuditLoginIdentity(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("credential drop and real pam_loginuid require a disposable root process")
	}
	if !pam.CheckPamHasStartConfdir() {
		t.Skip("PAM lacks pam_start_confdir")
	}
	if readAuditID("/proc/self/loginuid") != "4294967295" {
		t.Skip("test process already has an audit identity; run from a fresh system service")
	}

	dir := t.TempDir()
	service, err := nativePAMFixtures.ReadFile("testdata/pam/audit-service")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "audit-fixture"), service, 0600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Each login starts from the same untouched parent. Two accounts
	// exercise independent login identities without editing host accounts.
	for _, trial := range []struct{ thread, account string }{{"leader", "nobody"}, {"worker", "nobody"}, {"leader", "daemon"}} {
		if _, err := user.Lookup(trial.account); err != nil {
			t.Skipf("fixture account %s unavailable: %v", trial.account, err)
		}
		cmd := exec.Command(executable, dir, trial.account)
		cmd.Env = append(os.Environ(), auditTestOperation+"="+trial.thread)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		t.Logf("%s %s:\n%s", trial.thread, trial.account, output)
		var exit *exec.ExitError
		if trial.thread == "leader" && errors.As(err, &exit) && exit.ExitCode() == auditTestUnsupported {
			t.Skip("fresh subprocess could not establish an audit identity; check module, kernel capabilities and policy")
		}
		if err != nil {
			t.Fatalf("native audit %s: %v", trial.thread, err)
		}
	}
	if readAuditID("/proc/self/loginuid") != "4294967295" {
		t.Fatal("the parent process acquired a fixture audit identity")
	}
}

func readAuditID(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

func recordAuditStage(stage string) {
	fmt.Printf("%s pid=%d tid=%d loginuid=%s sessionid=%s\n", stage, os.Getpid(), unix.Gettid(),
		readAuditID("/proc/thread-self/loginuid"), readAuditID("/proc/thread-self/sessionid"))
}

func runAuditFixture(worker bool) int {
	if len(os.Args) != 3 || (unix.Gettid() != os.Getpid()) != worker || readAuditID("/proc/thread-self/loginuid") != "4294967295" {
		fmt.Fprintln(os.Stderr, "wrong thread or initial audit context")
		return 1
	}
	account, err := user.Lookup(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	recordAuditStage("start")
	login, err := runPAMConversation(&scriptedConversation{}, "fixture", func(func(pamConvStyle, string) (string, error)) (pamHandle, error) {
		tx, err := pam.StartConfDir("audit-fixture", account.Username,
			pam.ConversationFunc(func(pam.Style, string) (string, error) { return "", errors.New("fixture attempted a prompt") }), os.Args[1])
		if err != nil {
			return nil, err
		}
		return recordedAuditPAM{pamHandle: &pamTxAdapter{tx: tx}}, nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	err = login.OpenSession()
	recordAuditStage("after open")
	auditUID, auditSession := readAuditID("/proc/thread-self/loginuid"), readAuditID("/proc/thread-self/sessionid")
	if worker {
		var stage *StageError
		if !errors.As(err, &stage) || stage.Stage != "PAM open session" || auditUID != "4294967295" || auditSession != "4294967295" {
			fmt.Fprintf(os.Stderr, "unexpected nonleader result: %v\n", err)
			return 1
		}
		return 0
	}
	if err != nil || auditUID != account.Uid || auditSession == "" || auditSession == "4294967295" {
		fmt.Fprintf(os.Stderr, "leader could not establish audit identity: %v\n", err)
		_ = login.CloseSession()
		return auditTestUnsupported
	}
	uid, _ := strconv.Atoi(account.Uid)
	gid, _ := strconv.Atoi(account.Gid)
	child := exec.Command("/bin/sh", "-c", "id -u; cat /proc/self/loginuid; echo; cat /proc/self/sessionid")
	child.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
	output, err := child.Output()
	fmt.Printf("child uid/loginuid/sessionid: %s\n", strings.Join(strings.Fields(string(output)), "/"))
	closeErr := login.CloseSession()
	if err != nil || closeErr != nil || strings.Join(strings.Fields(string(output)), "/") != account.Uid+"/"+auditUID+"/"+auditSession {
		fmt.Fprintf(os.Stderr, "audit inheritance or cleanup failed: %v\n", errors.Join(err, closeErr))
		return 1
	}
	return 0
}

type recordedAuditPAM struct{ pamHandle }

func (p recordedAuditPAM) Authenticate() error {
	recordAuditStage("authenticate")
	return p.pamHandle.Authenticate()
}

func (p recordedAuditPAM) SetCred(flag pamCredFlag) error {
	recordAuditStage("setcred")
	return p.pamHandle.SetCred(flag)
}

func (p recordedAuditPAM) OpenSession() error {
	recordAuditStage("open")
	return p.pamHandle.OpenSession()
}

func (p recordedAuditPAM) CloseSession() error {
	recordAuditStage("close")
	return p.pamHandle.CloseSession()
}

func (p recordedAuditPAM) End() error {
	recordAuditStage("end")
	return p.pamHandle.End()
}
