package x11

import (
	"errors"
	"net"
	"os"
	"strings"
	"testing"
)

func TestSystemsHaveIndependentSocketNamespaces(t *testing.T) {
	t.Parallel()
	for _, directory := range []string{"/first/X11", "/second/X11"} {
		t.Run(directory, func(t *testing.T) {
			t.Parallel()
			var dialed []string
			system, err := NewSystem(SocketDirectory(directory), FileStat(func(path string) (os.FileInfo, error) {
				if path != directory+"/X0" {
					t.Fatalf("foreign stat: %q", path)
				}
				return nil, os.ErrNotExist
			}), SocketDialer(func(network, address string) (net.Conn, error) {
				dialed = append(dialed, address)
				return nil, os.ErrNotExist
			}))
			if err != nil {
				t.Fatal(err)
			}
			display, err := system.FindFreeDisplay()
			if err != nil || display != 0 || len(dialed) != 1 || dialed[0] != "@"+directory+"/X0" {
				t.Fatalf("display=%d, err=%v, dials=%v", display, err, dialed)
			}
		})
	}
}

func TestSystemOptionsAndToolErrors(t *testing.T) {
	t.Parallel()
	for _, option := range []any{FileStat(nil), SocketDialer(nil), SocketDirectory(""), 17} {
		if _, err := NewSystem(option); err == nil {
			t.Fatalf("accepted invalid option %T", option)
		}
	}
	missing := errors.New("missing tool")
	system, err := NewSystem(SocketDirectory("/first"), SocketDirectory("/last"), mockExecProxy{lookPathFn: func(string) (string, error) { return "", missing }})
	if err != nil {
		t.Fatal(err)
	}
	if system.socketDir != "/last" {
		t.Fatal("later socket directory did not win")
	}
	if err := system.ensureTool("startx"); !errors.Is(err, missing) || !strings.Contains(err.Error(), "startx") {
		t.Fatalf("tool error lost context or cause: %v", err)
	}
}
