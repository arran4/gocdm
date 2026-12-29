package load

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("load.numeric.v1", dashboard.Definition{Title: "Load 1/5/15m", Validate: dashboard.NoArgs, Read: collect}, "load")
}

func collect(_ context.Context, s dashboard.Source, _ []string) []string {
	f := strings.Fields(dashboard.ReadFile(s.Files, "proc/loadavg"))
	if len(f) < 3 {
		return nil
	}
	for _, v := range f[:3] {
		x, e := strconv.ParseFloat(v, 64)
		if e != nil || math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
			return nil
		}
	}
	return []string{strings.Join(f[:3], "  ")}
}
