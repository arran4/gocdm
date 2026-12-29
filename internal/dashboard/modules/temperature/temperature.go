package temperature

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("temperature.numeric.v1", dashboard.Definition{Title: "Temperature", Validate: dashboard.Names, Read: collect}, "temperature")
}

func collect(_ context.Context, s dashboard.Source, args []string) []string {
	if s.Files == nil {
		return nil
	}
	entries, e := fs.ReadDir(s.Files, "sys/class/hwmon")
	if e != nil {
		return nil
	}
	var result []string
	for _, d := range entries {
		base := path.Join("sys/class/hwmon", d.Name())
		chip := dashboard.CleanLine(dashboard.ReadFile(s.Files, path.Join(base, "name")))
		if chip == "" {
			continue
		}
		children, _ := fs.ReadDir(s.Files, base)
		for _, f := range children {
			sensor, ok := strings.CutSuffix(f.Name(), "_input")
			if !ok || !strings.HasPrefix(sensor, "temp") {
				continue
			}
			if len(args) > 0 && !slices.Contains(args, chip) && !slices.Contains(args, sensor) && !slices.Contains(args, chip+"."+sensor) {
				continue
			}
			v, e := strconv.ParseInt(strings.TrimSpace(dashboard.ReadFile(s.Files, path.Join(base, f.Name()))), 10, 64)
			if e != nil || v < -100000 || v > 250000 {
				continue
			}
			label := dashboard.CleanLine(dashboard.ReadFile(s.Files, path.Join(base, sensor+"_label")))
			if label == "" {
				label = sensor
			}
			result = append(result, fmt.Sprintf("%s %s %.1f°C", chip, label, float64(v)/1000))
			if len(result) >= 8 {
				return result
			}
		}
	}
	return result
}
