package cli

import (
	"fmt"
	"strconv"
	"strings"
)

type loginVT struct {
	number string
}

func (vt loginVT) tty() string { return "tty" + vt.number }

func readLoginVT(streams Streams) (loginVT, error) {
	tty, err := authenticationTTY(streams.In)
	if err != nil {
		return loginVT{}, err
	}
	number := strings.TrimPrefix(tty, "tty")
	if number == tty || !validVT(number) {
		return loginVT{}, nil
	}
	if err := verifyLoginVT(streams, number); err != nil {
		return loginVT{}, err
	}
	return loginVT{number: number}, nil
}

func planX11LoginVT(configured string, vt loginVT, args []string) ([]string, error) {
	if vt.number == "" {
		return nil, fmt.Errorf("direct X11 login requires a controlling Linux virtual terminal")
	}
	if configured != "" && configured != "keep" && configured != vt.number {
		return nil, fmt.Errorf("xtty=%q does not match the login terminal %s; separate VT handoff is unavailable in direct login", configured, vt.tty())
	}
	serverArgs := make([]string, 0, len(args)+1)
	for _, arg := range args {
		if number, numeric := strings.CutPrefix(arg, "vt"); numeric {
			if _, err := strconv.Atoi(number); err == nil {
				return nil, fmt.Errorf("specify the Xorg terminal only through xtty")
			}
		}
		if arg == "--" || strings.HasPrefix(arg, ":") {
			return nil, fmt.Errorf("serverargs cannot override the X display or argument boundary")
		}
		if arg != "-keeptty" {
			serverArgs = append(serverArgs, arg)
		}
	}
	return append(serverArgs, "-keeptty"), nil
}
