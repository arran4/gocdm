package x11

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type Commands interface {
	Command(name string, arg ...string) *exec.Cmd
	LookPath(file string) (string, error)
}

type realExecProxy struct{}

func (realExecProxy) Command(name string, arg ...string) *exec.Cmd {
	return exec.Command(name, arg...)
}

func (realExecProxy) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (system *System) ensureTool(tool string) error {
	if _, err := system.commands.LookPath(tool); err != nil {
		return fmt.Errorf("required tool %q not found in PATH: %w", tool, err)
	}
	return nil
}

// isSecureTTYPath validates that the provided string is a valid virtual terminal path.
// It must reside securely in /dev/ (no subdirectories), start with "/dev/tty",
// be followed by a valid number, and actually be a character device on the filesystem.
func (system *System) isSecureTTYPath(path string) bool {
	if !strings.HasPrefix(path, "/dev/tty") || strings.Contains(path[8:], "/") {
		return false
	}

	suffix := path[8:]
	if len(suffix) == 0 {
		return false
	}
	for _, char := range suffix {
		if char < '0' || char > '9' {
			return false
		}
	}

	info, err := system.stat(path)
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

// IsDisplayActive checks if the given display number is active.
func (system *System) IsDisplayActive(display int) bool {
	socketPath := fmt.Sprintf("%s/X%d", system.socketDir, display)

	// Try abstract socket first (Linux)
	abstractPath := fmt.Sprintf("@%s", socketPath)
	if conn, err := system.dial("unix", abstractPath); err == nil {
		conn.Close()
		return true
	}

	// Try traditional socket file
	if _, err := system.stat(socketPath); os.IsNotExist(err) {
		return false // No socket file, display is inactive
	}

	conn, err := system.dial("unix", socketPath)
	if err == nil {
		conn.Close()
		return true // Connection successful, display is active
	}

	// Connection failed, check if it's because connection is refused (dead socket)
	if opErr, ok := err.(*net.OpError); ok {
		if sysErr, ok := opErr.Err.(*os.SyscallError); ok {
			if sysErr.Err == syscall.ECONNREFUSED {
				return false // Stale socket file, display is inactive
			}
		}
	}

	// For any other error (e.g. permission denied), assume active
	return true
}

// SwitchVT switches the virtual terminal to the given VT number.
func (system *System) SwitchVT(vt string) error {
	cmd := system.commands.Command("chvt", vt)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to switch to VT %s: %w", vt, err)
	}
	return nil
}

// FindFreeDisplay finds the first available X display number starting from 0.
func (system *System) FindFreeDisplay() (int, error) {
	for i := 0; i < 7; i++ {
		if !system.IsDisplayActive(i) {
			return i, nil
		}
	}
	return -1, fmt.Errorf("no free display found")
}

// GetVT returns the VT number to use.
// xtty is the configured XTTY setting (e.g. "7" or "keep").
func (system *System) GetVT(xtty string, _ int) (string, error) {
	if xtty == "" {
		xtty = "7"
	}
	if xtty == "keep" {
		// Use current TTY
		cmd := system.commands.Command("tty")
		cmd.Stdin = os.Stdin
		out, err := cmd.Output()
		if err != nil {
			return "", err
		}
		s := strings.TrimSpace(string(out))
		if system.isSecureTTYPath(s) {
			return strings.TrimPrefix(s, "/dev/tty"), nil
		}
		return "", fmt.Errorf("invalid tty: %s", s)
	}

	val, err := strconv.Atoi(xtty)
	if err != nil || val < 1 || val > 63 {
		return "", fmt.Errorf("xtty must be keep or a VT number from 1 to 63")
	}
	return strconv.Itoa(val), nil
}

// LaunchOptions configures X session launching and optional child credential drop/workdir.
type LaunchOptions struct {
	Context    context.Context
	Bin        []string
	Display    int
	VT         string
	CurrentVT  string
	KeepTTY    bool // Already supervised in the foreground on the login VT.
	ConsoleKit bool
	CKTimeout  int
	AltStartX  bool
	StartXLog  string
	ServerArgs []string
	Env        []string
	Dir        string
	UID        *int
	GID        *int
	Groups     []int
}

// LaunchXSession launches the X session using startx.
// bin: the command to execute (e.g., ["/usr/bin/xterm"]).
// display: the X display number.
// vt: the VT number.
// consoleKit: whether to use ConsoleKit monitoring.
// ckTimeout: timeout for ConsoleKit monitoring in seconds.
// altStartX: whether to use alternate startx launch method.
// startXLog: path to log file.
// serverArgs: additional arguments for X server.
func (system *System) LaunchXSession(bin []string, display int, vt string, consoleKit bool, ckTimeout int, altStartX bool, startXLog string, serverArgs []string, env []string) error {
	return system.LaunchXSessionWithOptions(LaunchOptions{
		Bin:        bin,
		Display:    display,
		VT:         vt,
		ConsoleKit: consoleKit,
		CKTimeout:  ckTimeout,
		AltStartX:  altStartX,
		StartXLog:  startXLog,
		ServerArgs: serverArgs,
		Env:        env,
	})
}

// LaunchXSessionWithOptions launches an X session using the provided LaunchOptions.
func (system *System) LaunchXSessionWithOptions(opts LaunchOptions) error {
	return system.launchXSessionWithSignals(opts, nil)
}

func (system *System) launchXSessionWithSignals(opts LaunchOptions, testSigs <-chan os.Signal) (result error) {
	if os.Geteuid() == 0 && opts.UID != nil && *opts.UID != 0 {
		return fmt.Errorf("startx must be prepared under the target user's credentials")
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	bin := opts.Bin
	display := opts.Display
	vt := opts.VT
	consoleKit := opts.ConsoleKit
	ckTimeout := opts.CKTimeout
	altStartX := opts.AltStartX
	startXLog := opts.StartXLog
	serverArgs := opts.ServerArgs
	env := opts.Env
	if len(bin) == 0 {
		return fmt.Errorf("session command cannot be empty")
	}
	for _, arg := range bin {
		if arg == "--" {
			return fmt.Errorf("session command cannot contain '--'")
		}
	}

	resolvedBin, err := system.commands.LookPath(bin[0])
	if err != nil {
		return fmt.Errorf("failed to resolve session executable %q: %w", bin[0], err)
	}

	safeBin := make([]string, len(bin))
	copy(safeBin, bin)
	safeBin[0] = resolvedBin

	if altStartX {
		return fmt.Errorf("altStartX is deprecated and not supported; set altstartx=no")
	}
	if consoleKit && ckTimeout != 30 {
		return fmt.Errorf("ckTimeout is deprecated and not supported; set cktimeout=30")
	}
	if opts.KeepTTY && (opts.CurrentVT == "" || opts.CurrentVT != vt) {
		return fmt.Errorf("startx requires its planned controlling VT")
	}
	needVTSwitch := opts.CurrentVT == "" || opts.CurrentVT != vt
	if needVTSwitch {
		if err := system.ensureTool("chvt"); err != nil {
			return err
		}
	}
	if err := system.ensureTool("startx"); err != nil {
		return err
	}
	if consoleKit {
		if err := system.ensureTool("ck-launch-session"); err != nil {
			return err
		}
	}

	if needVTSwitch {
		if err := system.SwitchVT(vt); err != nil {
			return fmt.Errorf("failed VT handoff before launching X session: %w", err)
		}
	}

	xArgs := []string{fmt.Sprintf(":%d", display)}
	xArgs = append(xArgs, serverArgs...)
	xArgs = append(xArgs, "vt"+vt)

	cmdArgs := []string{}
	if consoleKit {
		cmdArgs = append(cmdArgs, "ck-launch-session")
	}
	cmdArgs = append(cmdArgs, safeBin...)
	cmdArgs = append(cmdArgs, "--")
	cmdArgs = append(cmdArgs, xArgs...)

	cmd := system.commands.Command("startx", cmdArgs...)
	if opts.KeepTTY {
		cmd.Stdin = os.Stdin
	} else {
		cmd.SysProcAttr = newSysProcAttrWithCred(opts.UID, opts.GID, opts.Groups)
	}
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	if len(env) > 0 {
		cmd.Env = append([]string{}, env...)
	}

	for _, part := range strings.Split(filepath.ToSlash(startXLog), "/") {
		if part == ".." {
			return fmt.Errorf("invalid startXLog path: path traversal is not allowed")
		}
	}

	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if startXLog != "" {
		outfile, err := openStartXLog(startXLog)
		if err != nil {
			return err
		}
		defer func() {
			if err := outfile.Close(); err != nil {
				result = errors.Join(result, fmt.Errorf("close X11 log: %w", err))
			}
		}()
		cmd.Stdout, cmd.Stderr = outfile, outfile
	}
	if opts.KeepTTY {
		// The parent GoCDM already supervises this foreground group. A
		// separate session would detach startx from the controlling VT.
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("startx on display :%d, VT%s: %w", display, vt, err)
		}
		return nil
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start session: %w", err)
	}

	var sigCh chan os.Signal
	var forwardSrc <-chan os.Signal
	if testSigs != nil {
		forwardSrc = testSigs
	} else {
		sigCh = make(chan os.Signal, 4)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		forwardSrc = sigCh
	}

	stopForward := make(chan struct{})
	cancelled := ctx.Done()
	forwardDone := make(chan struct{})
	go func() {
		defer close(forwardDone)
		for {
			select {
			case <-stopForward:
				return
			case <-cancelled:
				signalProcessGroup(cmd.Process, syscall.SIGTERM)
				cancelled = nil
			case sig, ok := <-forwardSrc:
				if !ok {
					return
				}
				signalProcessGroup(cmd.Process, sig)
			}
		}
	}()

	err = cmd.Wait()
	if sigCh != nil {
		signal.Stop(sigCh)
	}
	close(stopForward)
	<-forwardDone
	return err
}
