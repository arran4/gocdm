package cpu

import (
	"context"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("cpu.numeric.v1", dashboard.Definition{Title: "CPU", Validate: dashboard.NoArgs, Read: collect(false)}, "cpu")
	dashboard.MustRegister("cpu.chart.v1", dashboard.Definition{Title: "CPU", Validate: dashboard.NoArgs, Read: collect(true)})
}

func cpuTotals(root fs.FS) (uint64, uint64, bool) {
	f := strings.Fields(strings.SplitN(dashboard.ReadFile(root, "proc/stat"), "\n", 2)[0])
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	var total, idle uint64
	for i, v := range f[1:min(len(f), 9)] {
		n, e := strconv.ParseUint(v, 10, 64)
		if e != nil {
			return 0, 0, false
		}
		total += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	return total, idle, true
}

func collect(chart bool) func(context.Context, dashboard.Source, []string) []string {
	return func(ctx context.Context, s dashboard.Source, _ []string) []string {
		t1, i1, ok := cpuTotals(s.Files)
		if !ok || s.Wait == nil || !s.Wait(ctx) {
			return nil
		}
		t2, i2, ok := cpuTotals(s.Files)
		if !ok || t2 <= t1 || i2 < i1 || i2-i1 > t2-t1 {
			return nil
		}
		pct := int(100*float64(t2-t1-(i2-i1))/float64(t2-t1) + 0.5)
		value := fmt.Sprintf("%d%%", pct)
		if chart {
			n := pct / 5
			return []string{value, "[" + strings.Repeat("#", n) + strings.Repeat(".", 20-n) + "]"}
		}
		return []string{value}
	}
}
