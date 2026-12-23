package dialog

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// LoginStatusOption selects only machine-wide, unprivileged display fields.
// Empty selects the normal default; "none" hides the panel.
type LoginStatusOption struct{ Fields string }

const defaultLoginStatus = "clock os battery"

func loginStatusFields(options []any) []string {
	for i := len(options) - 1; i >= 0; i-- {
		if opt, ok := options[i].(LoginStatusOption); ok && opt.Fields != "" {
			return strings.Fields(opt.Fields)
		}
	}
	return strings.Fields(defaultLoginStatus)
}

func safeStatusLabel(value string) string {
	value = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, value))
	return value
}

func osLabel(root fs.FS) string {
	if data, err := fs.ReadFile(root, "etc/os-release"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if raw, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
				if quoted, err := strconv.Unquote(raw); err == nil {
					raw = quoted
				} else {
					raw = strings.Trim(raw, "'\"")
				}
				if v := safeStatusLabel(raw); v != "" {
					return v
				}
			}
		}
	}
	return runtime.GOOS
}

func batteryLabel(root fs.FS) string {
	const dir = "sys/class/power_supply"
	entries, err := fs.ReadDir(root, dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		name := path.Join(dir, entry.Name())
		kind, err := fs.ReadFile(root, path.Join(name, "type"))
		if err != nil || strings.TrimSpace(string(kind)) != "Battery" {
			continue
		}
		// A removable peripheral's battery is not a system power source.
		if scope, err := fs.ReadFile(root, path.Join(name, "scope")); err == nil && strings.TrimSpace(string(scope)) == "Device" {
			continue
		}
		raw, err := fs.ReadFile(root, path.Join(name, "capacity"))
		if err != nil {
			continue
		}
		value, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err == nil && value >= 0 && value <= 100 {
			return fmt.Sprintf("Battery %d%%", value)
		}
	}
	return ""
}

func uptimeLabel(root fs.FS) string {
	const maxUptimeLine = 128
	file, err := root.Open("proc/uptime")
	if err != nil {
		return ""
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxUptimeLine+1))
	if err != nil || len(data) > maxUptimeLine {
		return ""
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		return ""
	}
	whole, fraction, fractional := strings.Cut(fields[0], ".")
	if whole == "" || strings.Trim(whole, "0123456789") != "" ||
		(fractional && (fraction == "" || strings.Trim(fraction, "0123456789") != "")) {
		return ""
	}
	seconds, err := strconv.ParseUint(whole, 10, 64)
	if err != nil {
		return ""
	}
	if seconds < 60 {
		return "Up <1m"
	}
	minutes := seconds / 60
	var parts []string
	if days := minutes / 1440; days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours := minutes / 60 % 24; hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if remainder := minutes % 60; remainder > 0 {
		parts = append(parts, fmt.Sprintf("%dm", remainder))
	}
	return "Up " + strings.Join(parts, " ")
}

func loginStatusText(fields []string, width int, now time.Time, root fs.FS, network NetworkStatus) string {
	var items []string
	for _, field := range fields {
		var value string
		switch field {
		case "clock":
			value = now.Format("Mon 02 Jan 15:04 MST")
		case "os":
			value = osLabel(root)
		case "uptime":
			value = uptimeLabel(root)
		case "battery":
			value = batteryLabel(root)
		case "network":
			value = safeStatusLabel(network.Link)
		case "ssid":
			if ssid := safeStatusLabel(network.SSID); ssid != "" {
				value = "SSID " + ssid
			}
		}
		if value != "" {
			candidate := strings.Join(append(items, value), "  |  ")
			if tview.TaggedStringWidth(tview.Escape(candidate)) <= width {
				items = append(items, value)
			}
		}
	}
	return strings.Join(items, "  |  ")
}

// Draw on the event loop. A status line never touches user accounts or mail.
func addLoginStatus(ctx context.Context, app *tview.Application, root *tview.Flex, options []any) dialogRefresh {
	fields := loginStatusFields(options)
	if len(fields) == 0 || fields[0] == "none" {
		return dialogRefresh{}
	}
	line := tview.NewTextView().SetTextAlign(tview.AlignRight).SetTextColor(tcell.ColorSilver).SetWrap(false)
	line.SetBackgroundColor(root.GetBackgroundColor())
	root.AddItem(line, 0, 0, false)
	previous := app.GetBeforeDrawFunc()
	files := os.DirFS("/")
	lastText := ""
	lastHeight := -1
	lastWidth := -1
	var lastRead time.Time
	var readNetwork func(context.Context, bool) (NetworkStatus, error)
	includeSSID := false
	for _, field := range fields {
		if field == "network" || field == "ssid" {
			readNetwork = localNetworkStatus
		}
		includeSSID = includeSSID || field == "ssid"
	}
	refresh := dialogRefresh{interval: 15 * time.Second, invalidate: func() { lastRead = time.Time{} }}
	var snapshot NetworkStatus
	var results chan NetworkStatus
	var pending bool
	if readNetwork != nil {
		for _, option := range options {
			if provider, ok := option.(NetworkStatusOption); ok && provider.Read != nil {
				readNetwork = provider.Read
			}
		}
		ctx, refresh.stop = context.WithCancel(ctx)
		results = make(chan NetworkStatus, 1)
		refresh.ready = tcell.NewEventKey(tcell.KeyCtrlL, 0, tcell.ModNone)
		snapshot.Link = "Checking network"
	}
	app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		if previous != nil && previous(screen) {
			return true
		}
		w, h := screen.Size()
		text := ""
		networkChanged := false
		select {
		case snapshot = <-results:
			pending = false
			networkChanged = true
		default:
		}
		if h >= 20 && w >= 28 {
			now := time.Now()
			refreshDue := now.Sub(lastRead) >= refresh.interval
			if refreshDue {
				lastRead = now
				if readNetwork != nil && !pending {
					pending = true
					go func() {
						status, err := readNetwork(ctx, includeSSID)
						if err != nil {
							status = NetworkStatus{Link: "Network unavailable"}
						}
						if !includeSSID {
							status.SSID = ""
						}
						results <- status
						if ctx.Err() == nil {
							_ = screen.PostEvent(refresh.ready)
						}
					}()
				}
			}
			if refreshDue || networkChanged || w != lastWidth || lastHeight == 0 {
				text = loginStatusText(fields, w-2, now, files, snapshot)
			} else {
				text = lastText
			}
		}
		lastWidth = w
		rows := 0
		if text != "" {
			rows = 1
		}
		if rows != lastHeight {
			root.ResizeItem(line, rows, 0)
			lastHeight = rows
		}
		if text != lastText {
			line.SetText(text + " ")
			lastText = text
		}
		return false
	})
	return refresh
}
