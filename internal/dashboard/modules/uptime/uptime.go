package uptime

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("uptime.v1", dashboard.Definition{Title: "Uptime", Validate: dashboard.NoArgs, Read: collect}, "uptime")
}

func collect(_ context.Context, s dashboard.Source, _ []string) []string {
	f := strings.Fields(dashboard.ReadFile(s.Files, "proc/uptime"))
	if len(f) == 0 {
		return nil
	}
	seconds, e := strconv.ParseFloat(f[0], 64)
	if e != nil || seconds < 0 || seconds > 1e10 {
		return nil
	}
	return []string{fmt.Sprintf("%dd %dh %dm", int64(seconds)/86400, int64(seconds)/3600%24, int64(seconds)/60%60)}
}
