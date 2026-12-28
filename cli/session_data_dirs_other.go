//go:build !linux

package cli

import (
	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/session"
)

func inheritManagerDataDirs(config.AccountInfo, session.Kind, map[string]string) {}
