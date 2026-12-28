package cli

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
	"github.com/arran4/gocdm/session"
)

// A menu preview is only display data from the authenticated helper. The
// launch helper reopens the actual state and validates content before using it.
type motdPreview struct {
	Text       string
	Digest     string
	StateHome  string
	CanDismiss bool
}

type briefingReceipt struct {
	Greeting, Session         bool
	MOTDDigest, MOTDStateHome string
	DismissMOTD               bool
}

func briefingStateHome(home, xdg string) string {
	if filepath.IsAbs(xdg) {
		return filepath.Clean(xdg)
	}
	return filepath.Join(home, ".local", "state")
}

func menuLoginBriefing(account config.AccountInfo, cfg *config.Config, sessions []session.Session, motd motdPreview) (dialog.MenuBriefingOption, *dialog.MenuBriefingResult) {
	result := &dialog.MenuBriefingResult{}
	if account.UID <= 0 || cfg == nil {
		return dialog.MenuBriefingOption{}, result
	}
	fields := strings.Fields(cfg.LoginBriefing)
	return dialog.MenuBriefingOption{
		Result:         result,
		CanDismissMOTD: motd.Text != "" && motd.CanDismiss,
		Text: func(index int) string {
			var lines []string
			for _, field := range fields {
				switch field {
				case "greeting":
					if name := strings.TrimSpace(safeMenuText(account.Username)); name != "" {
						lines = append(lines, "Signed in as "+name+".")
					}
				case "session":
					if index >= 0 && index < len(sessions) {
						if name := strings.TrimSpace(safeMenuText(sessions[index].Name)); name != "" {
							lines = append(lines, "Selected session: "+name)
						}
					}
				case "motd":
					if motd.Text != "" {
						lines = append(lines, "Message of the day\n"+motd.Text)
					}
				}
			}
			return strings.Join(lines, "\n\n")
		},
	}, result
}

func makeBriefingReceipt(cfg *config.Config, motd motdPreview, dismiss bool) briefingReceipt {
	fields := strings.Fields(cfg.LoginBriefing)
	return briefingReceipt{
		Greeting: slices.Contains(fields, "greeting"), Session: slices.Contains(fields, "session"),
		MOTDDigest: motd.Digest, MOTDStateHome: motd.StateHome,
		DismissMOTD: motd.CanDismiss && dismiss,
	}
}
