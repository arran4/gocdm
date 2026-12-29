package network

import (
	"context"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("network.link.v1", dashboard.Definition{Title: "Network", Validate: dashboard.NoArgs, Read: collect(false)}, "network")
	dashboard.MustRegister("network.ssid.v1", dashboard.Definition{Title: "Wi-Fi", Validate: dashboard.NoArgs, Read: collect(true)}, "ssid")
}

func collect(ssid bool) func(context.Context, dashboard.Source, []string) []string {
	return func(ctx context.Context, s dashboard.Source, _ []string) []string {
		if s.Network == nil {
			return nil
		}
		link, wifi, e := s.Network(ctx, ssid)
		if e != nil {
			return nil
		}
		if ssid {
			return []string{wifi}
		}
		return []string{link}
	}
}
