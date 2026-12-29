// Package builtins imports all bundled dashboard provider packages.
package builtins

import (
	"github.com/arran4/gocdm/internal/dashboard"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/battery"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/clock"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/cpu"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/disk"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/greeting"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/journal"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/lastlogin"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/load"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/mail"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/motd"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/network"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/service"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/session"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/system"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/temperature"
	_ "github.com/arran4/gocdm/internal/dashboard/modules/uptime"
)

// Registry returns a fresh snapshot of the registered providers.
func Registry() dashboard.Registry { return dashboard.Registered() }
