package dashboard

import (
	"context"
	"time"
)

func Collect(ctx context.Context, modules []Resolved, source Source) []Panel {
	if source.Now == nil {
		source.Now = time.Now
	}
	var out []Panel
	for _, m := range modules {
		if ctx.Err() != nil {
			break
		}
		if m.Definition.Read == nil || (m.Definition.AccountOnly && source.Account == "") {
			continue
		}
		var lines []string
		for _, line := range m.Definition.Read(ctx, source, m.Args) {
			if line = CleanLine(line); line != "" {
				lines = append(lines, line)
			}
			if len(lines) >= 8 {
				break
			}
		}
		if len(lines) == 0 {
			continue
		}
		width := max(12, len([]rune(m.Definition.Title))+4)
		for _, line := range lines {
			width = max(width, len([]rune(line))+4)
		}
		// Long sensor names stay intact by requiring more room, not clipping.
		if width > 100 {
			continue
		}
		key := m.PanelKey
		if key == "" {
			key = m.Name
		}
		out = append(out, Panel{Key: key, Title: m.Definition.Title, Lines: lines, Width: width, Height: len(lines) + 2})
	}
	return out
}
