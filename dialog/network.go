package dialog

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

// NetworkStatus represents locally observed link state, not internet reachability.
type NetworkStatus struct {
	Link string
	SSID string
}

// NetworkStatusOption supplies a read-only provider for the login status panel.
// The second argument is true only if the administrator explicitly enables SSID.
type NetworkStatusOption struct {
	Read func(context.Context, bool) (NetworkStatus, error)
}

func localNetworkStatus(ctx context.Context, includeSSID bool) (NetworkStatus, error) {
	return readNetworkStatus(ctx, os.DirFS("/"), includeSSID, currentSSID)
}

func readNetworkStatus(ctx context.Context, root fs.FS, includeSSID bool, ssid func(context.Context, string) string) (NetworkStatus, error) {
	const netDir = "sys/class/net"
	entries, err := fs.ReadDir(root, netDir)
	if err != nil {
		return NetworkStatus{}, err
	}
	levels := wirelessSignal(root)
	var wifi, wifiUnknown, wired, other, unknown bool
	var connectedWiFi string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return NetworkStatus{}, err
		}
		if entry.Name() == "lo" {
			continue
		}
		dir := path.Join(netDir, entry.Name())
		_, hasSignal := levels[entry.Name()]
		_, wirelessErr := fs.Stat(root, path.Join(dir, "wireless"))
		_, phyErr := fs.Stat(root, path.Join(dir, "phy80211"))
		isWiFi := hasSignal || wirelessErr == nil || phyErr == nil
		wifi = wifi || isWiFi

		state, _ := fs.ReadFile(root, path.Join(dir, "operstate"))
		carrier, carrierErr := fs.ReadFile(root, path.Join(dir, "carrier"))
		switch strings.TrimSpace(string(state)) {
		case "down", "lowerlayerdown", "notpresent", "dormant", "testing":
			continue
		case "up":
			// An explicit loss of carrier overrides a stale operstate.
			if carrierErr == nil && strings.TrimSpace(string(carrier)) == "0" {
				continue
			}
		default:
			if carrierErr != nil || (strings.TrimSpace(string(carrier)) != "1" && strings.TrimSpace(string(carrier)) != "0") {
				unknown = true
				wifiUnknown = wifiUnknown || isWiFi
				continue
			}
			if strings.TrimSpace(string(carrier)) == "0" {
				continue
			}
		}

		if isWiFi {
			if connectedWiFi == "" {
				connectedWiFi = entry.Name()
			}
			continue
		}
		kind, _ := fs.ReadFile(root, path.Join(dir, "type"))
		_, deviceErr := fs.Stat(root, path.Join(dir, "device"))
		if strings.TrimSpace(string(kind)) == "1" && deviceErr == nil {
			wired = true
		} else {
			other = true
		}
	}
	var result NetworkStatus
	if connectedWiFi != "" {
		result.Link = "Wi-Fi connected"
		if level := levels[connectedWiFi]; level < 0 {
			result.Link += fmt.Sprintf(" (%d dBm)", level)
		}
		if wired {
			result.Link += ", wired connected"
		}
		if includeSSID && ssid != nil {
			result.SSID = ssid(ctx, connectedWiFi)
		}
		return result, nil
	}
	var parts []string
	if wired {
		parts = append(parts, "Wired connected")
	} else if other {
		parts = append(parts, "Network link up")
	}
	if wifiUnknown {
		parts = append(parts, "Wi-Fi unavailable")
	} else if wifi {
		parts = append(parts, "Wi-Fi disconnected")
	}
	if len(parts) == 0 {
		if unknown {
			parts = append(parts, "Network unavailable")
		} else {
			parts = append(parts, "No network link")
		}
	}
	result.Link = strings.Join(parts, ", ")
	return result, nil
}

// Some Linux drivers expose the current signal level in dBm here. Do not
// interpret a relative driver-specific value as either dBm or a percentage.
func wirelessSignal(root fs.FS) map[string]int {
	levels := map[string]int{}
	data, err := fs.ReadFile(root, "proc/net/wireless")
	if err != nil {
		return levels
	}
	for _, line := range strings.Split(string(data), "\n") {
		name, raw, ok := strings.Cut(line, ":")
		fields := strings.Fields(raw)
		if !ok || len(fields) < 3 || strings.TrimSpace(name) == "" {
			continue
		}
		name = strings.TrimSpace(name)
		levels[name] = 0 // Recognize wireless interfaces even without a signal.
		if value, err := strconv.Atoi(strings.TrimSuffix(fields[2], ".")); err == nil && value >= -127 && value < 0 {
			levels[name] = value
		}
	}
	return levels
}

// iw is optional; query only an associated interface and only on explicit opt-in.
// Absolute system paths avoid relying on a caller's PATH during login.
func currentSSID(ctx context.Context, iface string) string {
	ctx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	for _, binary := range []string{"/usr/sbin/iw", "/usr/bin/iw", "/sbin/iw", "/bin/iw"} {
		if _, err := os.Stat(binary); err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, binary, "dev", iface, "link")
		cmd.WaitDelay = 100 * time.Millisecond
		data, err := cmd.Output()
		if err != nil {
			return ""
		}
		return parseSSID(string(data))
	}
	return ""
}

func parseSSID(output string) string {
	if !strings.HasPrefix(output, "Connected to ") {
		return ""
	}
	for _, line := range strings.Split(output, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "SSID:"); ok {
			return safeStatusLabel(value)
		}
	}
	return ""
}
