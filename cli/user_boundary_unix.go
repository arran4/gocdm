//go:build !windows

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
)

type regularConfigFiles struct{}

func (regularConfigFiles) Open(path string) (fs.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return checkedInput(fd, path, false)
}

// trustedConfigFiles is used only before login or for admin policy files.
// Starting at /, each component is opened relative to the previous verified
// descriptor. Only root may modify the traversed directories and final file.
type trustedConfigFiles struct{}

func (trustedConfigFiles) Open(path string) (fs.File, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimPrefix(absolute, "/"), "/")
	parent, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(parent) }()
	for index, part := range parts {
		flags := unix.O_RDONLY | unix.O_NONBLOCK | unix.O_CLOEXEC | unix.O_NOFOLLOW
		directory := index < len(parts)-1
		if directory {
			flags |= unix.O_DIRECTORY
		}
		fd, err := unix.Openat(parent, part, flags, 0)
		if err != nil {
			return nil, &os.PathError{Op: "open trusted path", Path: absolute, Err: err}
		}
		if !directory {
			return checkedInput(fd, absolute, true)
		}
		var st unix.Stat_t
		err = unix.Fstat(fd, &st)
		if err != nil || st.Uid != 0 || st.Mode&0022 != 0 {
			unix.Close(fd)
			return nil, fmt.Errorf("untrusted directory in %q", absolute)
		}
		unix.Close(parent)
		parent = fd
	}
	return nil, fmt.Errorf("missing trusted file path")
}

func checkedInput(fd int, path string, trusted bool) (fs.File, error) {
	file := os.NewFile(uintptr(fd), path)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		file.Close()
		return nil, &os.PathError{Op: "stat", Path: path, Err: err}
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || (trusted && (st.Uid != 0 || st.Mode&0022 != 0)) {
		file.Close()
		return nil, fmt.Errorf("refusing nonregular or untrusted input %q", path)
	}
	return file, nil
}

func readTheme(path string, files fs.FS) (*dialog.DialogRC, error) {
	file, err := files.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open theme: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxUserPayload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUserPayload {
		return nil, fmt.Errorf("theme exceeds size limit")
	}
	return dialog.ParseDialogRCReader(bytes.NewReader(data))
}

func readAuthenticatedSelection(ctx context.Context, request userSelectionRequest, notices io.Writer) (userSelectionData, error) {
	var data userSelectionData
	if os.Geteuid() != 0 {
		return data, errors.New("direct login selection requires the privileged supervisor")
	}
	executable, err := authenticatedHelperExecutable()
	if err != nil {
		return data, err
	}
	credentials, err := buildAccountCredential(&request.Account)
	if err != nil {
		return data, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return data, err
	}
	child := exec.CommandContext(ctx, executable)
	child.Dir = "/"
	child.Env = cleanUserOperationEnv("selection", &request.Account)
	child.Stdin = bytes.NewReader(payload)
	child.Stderr = notices
	child.SysProcAttr = &syscall.SysProcAttr{Credential: credentials}
	// A pipe and a bounded decoder prevent a user-controlled directory or
	// child from causing an unbounded allocation in the login supervisor.
	output, err := child.StdoutPipe()
	if err != nil {
		return data, err
	}
	if err := child.Start(); err != nil {
		return data, err
	}
	decodeErr := decodeUserPayload(output, &data)
	closeErr := output.Close()
	if err := child.Wait(); err != nil {
		return data, fmt.Errorf("read session choices under authenticated credentials: %w", errors.Join(err, ctx.Err()))
	}
	if decodeErr != nil || closeErr != nil {
		return data, errors.Join(decodeErr, closeErr)
	}
	return data, nil
}

func runAuthenticatedProgram(ctx context.Context, request userLaunchRequest, streams Streams) (int, error) {
	if os.Geteuid() != 0 {
		return 1, errors.New("direct login launch requires the privileged supervisor")
	}
	executable, err := authenticatedHelperExecutable()
	if err != nil {
		return 1, err
	}
	// The child inherits its terminal on stdin. Keep the launch description
	// on a separate private file descriptor, away from both argv and env.
	payload, err := os.CreateTemp("/tmp", "gocdm-launch-")
	if err != nil {
		return 1, err
	}
	defer payload.Close()
	if err := os.Remove(payload.Name()); err != nil {
		return 1, err
	}
	if err := json.NewEncoder(payload).Encode(request); err != nil {
		return 1, err
	}
	if _, err := payload.Seek(0, io.SeekStart); err != nil {
		return 1, err
	}
	return runSupervisedSession(SupervisedSessionSpec{
		Context: ctx, Binary: executable, Env: cleanUserOperationEnv("launch", &request.Account),
		Dir: "/", Account: &request.Account, Stdin: streams.In, Stdout: streams.Out, Stderr: streams.Err,
		extraFiles: []*os.File{payload},
	})
}

func activateLoginVT(input io.Reader, vt string) error {
	file, ok := input.(interface{ Fd() uintptr })
	if !ok || !term.IsTerminal(int(file.Fd())) || !validVT(vt) {
		return errors.New("cannot switch VT without a valid terminal descriptor and VT number")
	}
	value, err := strconv.Atoi(vt)
	if err != nil {
		return err
	}
	return activateConsoleVT(int(file.Fd()), value)
}

func userConfig(home string, fallback *config.Config) (*config.Config, error) {
	files := regularConfigFiles{}
	for _, relative := range []string{".cdmrc", ".config/cdm/cdmrc"} {
		file, err := files.Open(filepath.Join(home, relative))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(file, maxUserPayload+1))
		if err := errors.Join(readErr, file.Close()); err != nil {
			return nil, err
		}
		if len(data) > maxUserPayload {
			return nil, errors.New("user configuration exceeds size limit")
		}
		return config.ReadConfig(bytes.NewReader(data))
	}
	return fallback, nil
}
