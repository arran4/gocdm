package service

import (
	"context"
	"fmt"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("service.status.v1", dashboard.Definition{Title: "Services", Validate: validate, Read: collect}, "services")
}

func validate(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("specify unit names")
	}
	return dashboard.Names(args)
}

func collect(ctx context.Context, s dashboard.Source, args []string) []string {
	if s.Service == nil {
		return nil
	}
	var out []string
	for _, unit := range args {
		if ctx.Err() != nil {
			break
		}
		status, e := s.Service(ctx, unit)
		if e == nil && status != "" {
			out = append(out, unit+" "+status)
		}
	}
	return out
}
