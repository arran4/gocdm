//go:build !windows

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/sys/unix"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
	"github.com/arran4/gocdm/internal/dashboard"
)

const maxMOTD = 64 << 10
const motdStateFile = "motd.sha256"

type briefingState interface {
	read() string
	write(string) error
	close()
}

type briefingDependencies struct {
	files     fs.FS
	openState func(home, xdg string, uid int) (briefingState, error)
	show      func([]string, bool, ...any) (bool, error)
	warnings  io.Writer
}

type hostBriefingFiles struct{}

func (hostBriefingFiles) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	return (regularConfigFiles{}).Open(filepath.Join("/", name))
}

type diskBriefingState struct{ fd, uid int }

func (state diskBriefingState) read() string { return readMOTDAck(state.fd, state.uid) }
func (state diskBriefingState) write(digest string) error {
	return writeMOTDAck(state.fd, state.uid, digest)
}
func (state diskBriefingState) close() { _ = unix.Close(state.fd) }

func openDiskBriefingState(home, xdg string, uid int) (briefingState, error) {
	fd, err := openBriefingStateDir(home, xdg, uid)
	if err != nil {
		return nil, err
	}
	return diskBriefingState{fd: fd, uid: uid}, nil
}

func runLoginBriefing(request userLaunchRequest) error {
	account := request.Account
	cfg := request.Choice.Config
	if cfg == nil || ((cfg.LoginBriefing == "" || cfg.LoginBriefing == "none") && len(request.Choice.DashboardOverflow) == 0) || account.UID <= 0 ||
		os.Getuid() != account.UID || os.Geteuid() != account.UID {
		return nil
	}
	// The launch helper intentionally starts with a minimal environment.
	// tcell needs the validated terminal type from the future session.
	term := config.EnvSliceToMap(request.Environment)["TERM"]
	if term == "" {
		term = "linux"
	}
	if err := os.Setenv("TERM", term); err != nil {
		return err
	}
	return showAuthenticatedBriefing(request, briefingDependencies{
		files: hostBriefingFiles{}, openState: openDiskBriefingState, show: dialog.ShowLoginBriefing, warnings: os.Stderr,
	})
}

// Preview static MOTD using the provisional authenticated PAM environment.
// An unavailable snapshot leaves MOTD entirely to the post-PAM briefing.
func previewLoginMOTD(account config.AccountInfo, cfg *config.Config, stateHome *string) motdPreview {
	if stateHome == nil || account.UID <= 0 || account.UID != os.Geteuid() || !slices.Contains(strings.Fields(cfg.LoginBriefing), "motd") {
		return motdPreview{}
	}
	return prepareLoginMOTD(account, *stateHome, hostBriefingFiles{}, openDiskBriefingState)
}

func prepareLoginMOTD(account config.AccountInfo, xdg string, files fs.FS, openState func(string, string, int) (briefingState, error)) motdPreview {
	display, digest := readDisplayMOTD(files)
	if display == "" {
		return motdPreview{}
	}
	state, _ := openState(account.HomeDir, xdg, account.UID)
	if state != nil {
		defer state.close()
		if state.read() == digest {
			return motdPreview{}
		}
	}
	return motdPreview{Text: display, Digest: digest, StateHome: briefingStateHome(account.HomeDir, xdg), CanDismiss: state != nil}
}

func readDisplayMOTD(files fs.FS) (string, string) {
	raw := readBriefingMOTD(files)
	if raw == nil {
		return "", ""
	}
	display := strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		default:
			return r
		}
	}, strings.ToValidUTF8(string(raw), "�")))
	if display == "" {
		return "", ""
	}
	sum := sha256.Sum256(raw)
	return display, hex.EncodeToString(sum[:])
}

func showAuthenticatedBriefing(request userLaunchRequest, deps briefingDependencies) error {
	cfg := request.Choice.Config
	var lines []string
	var state briefingState
	digest := ""
	defer func() {
		if state != nil {
			state.close()
		}
	}()
	for _, field := range strings.Fields(cfg.LoginBriefing) {
		switch field {
		case "greeting":
			if request.Choice.Briefing.Greeting {
				continue
			}
			if name := strings.TrimSpace(safeMenuText(request.Account.Username)); name != "" {
				lines = append(lines, "Signed in as "+name+".")
			}
		case "session":
			if request.Choice.Briefing.Session {
				continue
			}
			if name := strings.TrimSpace(safeMenuText(request.Choice.Session.Name)); name != "" {
				lines = append(lines, "Selected session: "+name)
			}
		case "motd":
			display, currentDigest := readDisplayMOTD(deps.files)
			if display == "" {
				continue
			}
			digest = currentDigest
			env := config.EnvSliceToMap(request.Environment)
			state, _ = deps.openState(request.Account.HomeDir, env["XDG_STATE_HOME"], request.Account.UID)
			if state != nil && state.read() == digest {
				digest = ""
				continue
			}
			receipt := request.Choice.Briefing
			if receipt.MOTDDigest == digest && receipt.MOTDStateHome == briefingStateHome(request.Account.HomeDir, env["XDG_STATE_HOME"]) {
				if receipt.DismissMOTD {
					if state == nil || state.write(digest) != nil {
						fmt.Fprintln(deps.warnings, "Warning: could not save MOTD preference; the message may appear next time.")
					}
				}
				digest = ""
				continue
			}
			lines = append(lines, "Message of the day\n"+display)
		}
	}
	var opts []any
	if len(request.Choice.DashboardOverflow) > 0 {
		opts = append(opts, dialog.DashboardOption{Enabled: true, Mode: cfg.Dashboard.Stage(dashboard.Overflow).Mode, Panels: request.Choice.DashboardOverflow})
	}
	if len(lines) == 0 && len(opts) == 0 {
		return nil
	}
	dismiss, err := deps.show(lines, digest != "" && state != nil, opts...)
	if err != nil {
		return err
	}
	if dismiss && digest != "" && state != nil {
		if err := state.write(digest); err != nil {
			fmt.Fprintln(deps.warnings, "Warning: could not save MOTD preference; the message may appear next time.")
		}
	}
	return nil
}

func readBriefingMOTD(files fs.FS) []byte {
	file, err := files.Open("etc/motd")
	if err != nil {
		return nil
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxMOTD+1))
	if err != nil || len(data) > maxMOTD {
		return nil
	}
	return data
}

func openBriefingStateDir(home, xdg string, uid int) (int, error) {
	if uid <= 0 || uid != os.Getuid() || uid != os.Geteuid() {
		return -1, fmt.Errorf("MOTD state requires credentials of the non-root account")
	}
	base, dirs := home, []string{".local", "state", "gocdm"}
	if filepath.IsAbs(xdg) {
		base, dirs = filepath.Clean(xdg), []string{"gocdm"}
		if _, err := os.Lstat(base); os.IsNotExist(err) {
			// A missing configured state root may be created directly below
			// its verified user-owned parent, not through arbitrary paths.
			base, dirs = filepath.Dir(base), []string{filepath.Base(base), "gocdm"}
		}
	}
	if !filepath.IsAbs(base) {
		return -1, fmt.Errorf("MOTD state directory is not absolute")
	}
	fd, err := unix.Open(base, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return -1, err
	}
	if err := verifyBriefingDir(fd, uid, false); err != nil {
		unix.Close(fd)
		return -1, err
	}
	for index, component := range dirs {
		next, err := openBriefingSubdir(fd, component)
		unix.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = next
		if err := verifyBriefingDir(fd, uid, index == len(dirs)-1); err != nil {
			unix.Close(fd)
			return -1, err
		}
	}
	return fd, nil
}

func openBriefingSubdir(parent int, name string) (int, error) {
	flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW
	fd, err := unix.Openat(parent, name, flags, 0)
	if err != unix.ENOENT {
		return fd, err
	}
	if err := unix.Mkdirat(parent, name, 0700); err != nil && err != unix.EEXIST {
		return -1, err
	}
	return unix.Openat(parent, name, flags, 0)
}

func verifyBriefingDir(fd, uid int, private bool) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	var blocked uint32 = 0022
	if private {
		blocked = 0077
	}
	if st.Uid != uint32(uid) || uint32(st.Mode)&blocked != 0 {
		return fmt.Errorf("MOTD state directory must be owned by the signed-in user and suitably private")
	}
	return nil
}

func readMOTDAck(dir, uid int) string {
	fd, err := unix.Openat(dir, motdStateFile, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return ""
	}
	file := os.NewFile(uintptr(fd), motdStateFile)
	defer file.Close()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Uid != uint32(uid) ||
		uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || uint32(st.Mode)&0077 != 0 {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(file, 65))
	if err != nil || len(data) != 64 {
		return ""
	}
	return string(data)
}

func writeMOTDAck(dir, uid int, digest string) error {
	var st unix.Stat_t
	if err := unix.Fstatat(dir, motdStateFile, &st, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if st.Uid != uint32(uid) || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || uint32(st.Mode)&0077 != 0 {
			return fmt.Errorf("refusing unsafe MOTD preference file")
		}
	} else if err != unix.ENOENT {
		return err
	}
	// No privileged writes, no writes through existing user-controlled
	// links, and replacement is atomic inside the verified directory.
	name := fmt.Sprintf(".motd.%d", os.Getpid())
	fd, err := unix.Openat(dir, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Unlinkat(dir, name, 0) }()
	file := os.NewFile(uintptr(fd), name)
	_, writeErr := io.WriteString(file, digest)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return unix.Renameat(dir, name, dir, motdStateFile)
}
