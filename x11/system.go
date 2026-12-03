package x11

import (
	"fmt"
	"net"
	"os"
)

// SocketDirectory changes the socket namespace of one X11 instance.
type SocketDirectory string
type FileStat func(string) (os.FileInfo, error)
type SocketDialer func(string, string) (net.Conn, error)

// System owns the process and socket capabilities used for X11 operations.
// The launch-log and credential boundaries retain their real OS checks.
type System struct {
	commands  Commands
	stat      FileStat
	dial      SocketDialer
	socketDir string
}

func defaultSystem() *System {
	return &System{commands: realExecProxy{}, stat: os.Stat, dial: net.Dial, socketDir: "/tmp/.X11-unix"}
}

// NewSystem accepts Commands, FileStat, SocketDialer and SocketDirectory options.
// Later options of the same type win; nil capabilities and unknown types fail.
func NewSystem(opts ...any) (*System, error) {
	system := defaultSystem()
	for _, raw := range opts {
		switch option := raw.(type) {
		case Commands:
			if option == nil {
				return nil, fmt.Errorf("nil Commands option")
			}
			system.commands = option
		case FileStat:
			if option == nil {
				return nil, fmt.Errorf("nil FileStat option")
			}
			system.stat = option
		case SocketDialer:
			if option == nil {
				return nil, fmt.Errorf("nil SocketDialer option")
			}
			system.dial = option
		case SocketDirectory:
			if option == "" {
				return nil, fmt.Errorf("empty SocketDirectory option")
			}
			system.socketDir = string(option)
		default:
			return nil, fmt.Errorf("unsupported X11 option %T", raw)
		}
	}
	return system, nil
}

func IsDisplayActive(display int) bool               { return defaultSystem().IsDisplayActive(display) }
func FindFreeDisplay() (int, error)                  { return defaultSystem().FindFreeDisplay() }
func SwitchVT(vt string) error                       { return defaultSystem().SwitchVT(vt) }
func GetVT(xtty string, display int) (string, error) { return defaultSystem().GetVT(xtty, display) }

func LaunchXSessionWithOptions(options LaunchOptions) error {
	return defaultSystem().LaunchXSessionWithOptions(options)
}

func LaunchXSession(bin []string, display int, vt string, consoleKit bool, ckTimeout int, altStartX bool, startXLog string, serverArgs, env []string) error {
	return defaultSystem().LaunchXSession(bin, display, vt, consoleKit, ckTimeout, altStartX, startXLog, serverArgs, env)
}
