package disk

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("disk.numeric.v1", dashboard.Definition{Title: "Disk usage", Validate: paths, Read: collect}, "disk")
}

func paths(args []string) error {
	for _, a := range args {
		if !strings.HasPrefix(a, "/") || path.Clean(a) != a || len(a) > 128 {
			return fmt.Errorf("invalid absolute filesystem path %q", a)
		}
	}
	return nil
}

func collect(_ context.Context, s dashboard.Source, args []string) []string {
	if s.Disk == nil {
		return nil
	}
	if len(args) == 0 {
		args = []string{"/"}
	}
	var out []string
	for _, p := range args {
		total, free, e := s.Disk(p)
		if e == nil && total > 0 && free <= total {
			out = append(out, fmt.Sprintf("%s %.0f%% used", p, 100*float64(total-free)/float64(total)))
		}
	}
	return out
}
