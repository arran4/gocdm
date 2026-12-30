package cli

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/arran4/gocdm/config"
	"github.com/arran4/gocdm/dialog"
	"github.com/arran4/gocdm/internal/dashboard"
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

// dashboardBriefings keeps each configured stage independent. In legacy
// loginbriefing mode, a presentation that could not fit in the menu retains
// its historical post-selection fallback.
func dashboardBriefings(legacy string, selectionConfigured bool, selection, overflow []dashboard.Resolved) (string, string) {
	presentations := func(fields []string, modules []dashboard.Resolved) []string {
		for _, module := range modules {
			if field := module.Definition.Presentation; field != "" && !slices.Contains(fields, field) {
				fields = append(fields, field)
			}
		}
		if len(fields) > 1 {
			fields = slices.DeleteFunc(fields, func(s string) bool { return s == "none" })
		}
		return fields
	}
	if selectionConfigured {
		return strings.Join(presentations(nil, selection), " "), strings.Join(presentations(nil, overflow), " ")
	}
	return legacy, strings.Join(presentations(strings.Fields(legacy), overflow), " ")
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
		Panels: func(index int) []dashboard.Panel {
			var panels []dashboard.Panel
			for _, field := range fields {
				var title, text string
				switch field {
				case "greeting":
					title = "Welcome"
					if name := strings.TrimSpace(safeMenuText(account.Username)); name != "" {
						text = "Signed in as " + name + "."
					}
				case "session":
					title = "Session"
					if index >= 0 && index < len(sessions) {
						text = strings.TrimSpace(safeMenuText(sessions[index].Name))
					}
				case "motd":
					title = "Message of the day"
					text = motd.Text
				}
				if text != "" {
					lines := strings.Split(text, "\n")
					width := max(16, len(title)+4)
					for _, line := range lines {
						width = max(width, len([]rune(line))+4)
					}
					panels = append(panels, dashboard.Panel{Key: "@" + field, Title: title, Lines: lines, Width: width, Height: len(lines) + 2})
				}
			}
			return panels
		},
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

func visibleBriefingReceipt(cfg *config.Config, motd motdPreview, result dialog.MenuBriefingResult) briefingReceipt {
	receipt := makeBriefingReceipt(cfg, motd, result.DismissMOTD)
	if result.Displayed != nil {
		receipt.Greeting = receipt.Greeting && result.Displayed["greeting"]
		receipt.Session = receipt.Session && result.Displayed["session"]
		if !result.Displayed["motd"] {
			receipt.MOTDDigest = ""
			receipt.MOTDStateHome = ""
			receipt.DismissMOTD = false
		}
	}
	return receipt
}
