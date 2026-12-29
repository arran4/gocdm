package battery

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("battery.v1", dashboard.Definition{Title: "Battery", Validate: dashboard.NoArgs, Read: collect}, "battery")
}

func collect(_ context.Context, s dashboard.Source, _ []string) []string {
	if s.Files == nil {
		return nil
	}
	dir := "sys/class/power_supply"
	entries, _ := fs.ReadDir(s.Files, dir)
	var out []string
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		if strings.TrimSpace(dashboard.ReadFile(s.Files, path.Join(p, "type"))) != "Battery" || strings.TrimSpace(dashboard.ReadFile(s.Files, path.Join(p, "scope"))) == "Device" {
			continue
		}
		v, err := strconv.Atoi(strings.TrimSpace(dashboard.ReadFile(s.Files, path.Join(p, "capacity"))))
		if err == nil && v >= 0 && v <= 100 {
			out = append(out, fmt.Sprintf("%s %d%%", e.Name(), v))
		}
	}
	return out
}
