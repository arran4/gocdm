//go:build windows

package cli

import (
	"context"
	"fmt"
	"io"
	"io/fs"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
	"github.com/arran4/gocdm/internal/dashboard"
)

type regularConfigFiles struct{}
type trustedConfigFiles struct{}

func (regularConfigFiles) Open(string) (fs.File, error) {
	return nil, fmt.Errorf("direct login is unavailable")
}
func (trustedConfigFiles) Open(string) (fs.File, error) {
	return nil, fmt.Errorf("direct login is unavailable")
}
func readTheme(string, fs.FS) (*dialog.DialogRC, error) {
	return nil, fmt.Errorf("direct login is unavailable")
}
func readAuthenticatedSelection(context.Context, userSelectionRequest, io.Writer) (userSelectionData, error) {
	return userSelectionData{}, fmt.Errorf("direct login is unavailable")
}
func runAuthenticatedProgram(context.Context, userLaunchRequest, Streams) (int, error) {
	return 1, fmt.Errorf("direct login is unavailable")
}
func userConfig(string, *config.Config) (*config.Config, error) {
	return nil, fmt.Errorf("direct login is unavailable")
}

func prepareTTYForInput(*config.AccountInfo, io.Reader) (TTYCleanup, string, error) {
	return nil, "", fmt.Errorf("direct login is unavailable")
}

func readAuthenticatedDashboard(context.Context, userDashboardRequest) ([]dashboard.Panel, error) {
	return nil, fmt.Errorf("direct login is unavailable")
}
