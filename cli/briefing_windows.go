//go:build windows

package cli

import "github.com/arran4/gocdm/config"

func previewLoginMOTD(config.AccountInfo, *config.Config, *string) motdPreview { return motdPreview{} }

func runLoginBriefing(userLaunchRequest) error { return nil }
