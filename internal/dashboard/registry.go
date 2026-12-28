package dashboard

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Source struct {
	Files         fs.FS
	Now           func() time.Time
	Wait          func(context.Context) bool
	Disk          func(string) (uint64, uint64, error)
	Service       func(context.Context, string) (string, error)
	Account, Home string
	History       func(context.Context, string, int) []string
	Journal       func(context.Context, bool) []string
	Network       func(context.Context, bool) (string, string, error)
}

// A module can later expose an optional focus contract without making every
// read-only panel focusable or changing the central control keyboard handling.
type Focusable interface{ CanFocus() bool }
type Definition struct {
	Title        string
	AccountOnly  bool
	Presentation string
	Validate     func([]string) error
	Read         func(context.Context, Source, []string) []string
}
type Registry map[string]Definition

func noArgs(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("takes no arguments")
	}
	return nil
}
func names(args []string) error {
	for _, a := range args {
		if len(a) > 128 || !namePattern.MatchString(a) {
			return fmt.Errorf("invalid selector %q", a)
		}
	}
	return nil
}
func paths(args []string) error {
	for _, a := range args {
		if !strings.HasPrefix(a, "/") || path.Clean(a) != a || len(a) > 128 {
			return fmt.Errorf("invalid absolute filesystem path %q", a)
		}
	}
	return nil
}
func Builtins() Registry {
	r := Registry{
		"clock.v1": {Title: "Clock", Validate: noArgs, Read: func(_ context.Context, s Source, _ []string) []string {
			return []string{s.Now().Format("Mon 02 Jan 15:04")}
		}},
		"os.v1": {Title: "System", Validate: noArgs, Read: func(_ context.Context, s Source, _ []string) []string {
			for _, line := range strings.Split(read(s.Files, "etc/os-release"), "\n") {
				if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
					return []string{strings.Trim(v, "\"'")}
				}
			}
			return []string{runtime.GOOS}
		}},
		"uptime.v1": {Title: "Uptime", Validate: noArgs, Read: func(_ context.Context, s Source, _ []string) []string {
			f := strings.Fields(read(s.Files, "proc/uptime"))
			if len(f) == 0 {
				return nil
			}
			seconds, e := strconv.ParseFloat(f[0], 64)
			if e != nil || seconds < 0 || seconds > 1e10 {
				return nil
			}
			return []string{fmt.Sprintf("%dd %dh %dm", int64(seconds)/86400, int64(seconds)/3600%24, int64(seconds)/60%60)}
		}},
		"load.numeric.v1": {Title: "Load 1/5/15m", Validate: noArgs, Read: func(_ context.Context, s Source, _ []string) []string {
			f := strings.Fields(read(s.Files, "proc/loadavg"))
			if len(f) < 3 {
				return nil
			}
			for _, v := range f[:3] {
				x, e := strconv.ParseFloat(v, 64)
				if e != nil || math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
					return nil
				}
			}
			return []string{strings.Join(f[:3], "  ")}
		}},
		"cpu.numeric.v1":         {Title: "CPU", Validate: noArgs, Read: cpu(false)},
		"cpu.chart.v1":           {Title: "CPU", Validate: noArgs, Read: cpu(true)},
		"temperature.numeric.v1": {Title: "Temperature", Validate: names, Read: temperatures},
		"disk.numeric.v1":        {Title: "Disk usage", Validate: paths, Read: disks},
		"mail.local.v1":          {Title: "Local mail", AccountOnly: true, Validate: noArgs, Read: localMail},
		"last-login.v1":          {Title: "Last login", AccountOnly: true, Validate: noArgs, Read: history(1)},
		"last-logins.v1":         {Title: "Recent logins", AccountOnly: true, Validate: noArgs, Read: history(5)},
		"journal.kernel.v1": {Title: "Kernel messages", AccountOnly: true, Validate: noArgs, Read: func(ctx context.Context, s Source, _ []string) []string {
			if s.Account == "" || s.Journal == nil {
				return nil
			}
			return s.Journal(ctx, true)
		}},
		"journal.system.v1": {Title: "System journal", AccountOnly: true, Validate: noArgs, Read: func(ctx context.Context, s Source, _ []string) []string {
			if s.Account == "" || s.Journal == nil {
				return nil
			}
			return s.Journal(ctx, false)
		}},
		"greeting.v1":     {Title: "Welcome", AccountOnly: true, Presentation: "greeting", Validate: noArgs},
		"session.v1":      {Title: "Session", AccountOnly: true, Presentation: "session", Validate: noArgs},
		"motd.v1":         {Title: "Message of the day", AccountOnly: true, Presentation: "motd", Validate: noArgs},
		"battery.v1":      {Title: "Battery", Validate: noArgs, Read: battery},
		"network.link.v1": {Title: "Network", Validate: noArgs, Read: network(false)},
		"network.ssid.v1": {Title: "Wi-Fi", Validate: noArgs, Read: network(true)},
		"service.status.v1": {Title: "Services", Validate: func(a []string) error {
			if len(a) == 0 {
				return fmt.Errorf("specify unit names")
			}
			return names(a)
		}, Read: services},
	}
	for alias, id := range map[string]string{"clock": "clock.v1", "os": "os.v1", "uptime": "uptime.v1", "load": "load.numeric.v1", "cpu": "cpu.numeric.v1", "temperature": "temperature.numeric.v1", "disk": "disk.numeric.v1", "services": "service.status.v1", "mail": "mail.local.v1", "last-login": "last-login.v1", "last-logins": "last-logins.v1", "journal": "journal.kernel.v1", "system-log": "journal.system.v1", "greeting": "greeting.v1", "session": "session.v1", "motd": "motd.v1", "battery": "battery.v1", "network": "network.link.v1", "ssid": "network.ssid.v1"} {
		r[alias] = r[id]
	}
	return r
}

func read(root fs.FS, name string) string {
	if root == nil {
		return ""
	}
	file, err := root.Open(name)
	if err != nil {
		return ""
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64*1024+1))
	if err != nil || len(data) > 64*1024 {
		return ""
	}
	return string(data)
}
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}
func cpuTotals(root fs.FS) (uint64, uint64, bool) {
	f := strings.Fields(strings.SplitN(read(root, "proc/stat"), "\n", 2)[0])
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	var total, idle uint64
	for i, v := range f[1:min(len(f), 9)] {
		n, e := strconv.ParseUint(v, 10, 64)
		if e != nil {
			return 0, 0, false
		}
		total += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	return total, idle, true
}
func cpu(chart bool) func(context.Context, Source, []string) []string {
	return func(ctx context.Context, s Source, _ []string) []string {
		t1, i1, ok := cpuTotals(s.Files)
		if !ok || s.Wait == nil || !s.Wait(ctx) {
			return nil
		}
		t2, i2, ok := cpuTotals(s.Files)
		if !ok || t2 <= t1 || i2 < i1 || i2-i1 > t2-t1 {
			return nil
		}
		pct := int(100*float64(t2-t1-(i2-i1))/float64(t2-t1) + 0.5)
		value := fmt.Sprintf("%d%%", pct)
		if chart {
			n := pct / 5
			return []string{value, "[" + strings.Repeat("#", n) + strings.Repeat(".", 20-n) + "]"}
		}
		return []string{value}
	}
}
func temperatures(_ context.Context, s Source, args []string) []string {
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
		chip := clean(read(s.Files, path.Join(base, "name")))
		if chip == "" {
			continue
		}
		children, _ := fs.ReadDir(s.Files, base)
		for _, f := range children {
			sensor, ok := strings.CutSuffix(f.Name(), "_input")
			if !ok || !strings.HasPrefix(sensor, "temp") {
				continue
			}
			if len(args) > 0 && !contains(args, chip) && !contains(args, sensor) && !contains(args, chip+"."+sensor) {
				continue
			}
			v, e := strconv.ParseInt(strings.TrimSpace(read(s.Files, path.Join(base, f.Name()))), 10, 64)
			if e != nil || v < -100000 || v > 250000 {
				continue
			}
			label := clean(read(s.Files, path.Join(base, sensor+"_label")))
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
func contains(a []string, v string) bool {
	for _, x := range a {
		if x == v {
			return true
		}
	}
	return false
}
func disks(_ context.Context, s Source, args []string) []string {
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
func services(ctx context.Context, s Source, args []string) []string {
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
			if line = clean(line); line != "" {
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
		out = append(out, Panel{Key: m.Name, Title: m.Definition.Title, Lines: lines, Width: width, Height: len(lines) + 2})
	}
	return out
}

func battery(_ context.Context, s Source, _ []string) []string {
	if s.Files == nil {
		return nil
	}
	dir := "sys/class/power_supply"
	entries, _ := fs.ReadDir(s.Files, dir)
	var out []string
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		if strings.TrimSpace(read(s.Files, path.Join(p, "type"))) != "Battery" || strings.TrimSpace(read(s.Files, path.Join(p, "scope"))) == "Device" {
			continue
		}
		v, err := strconv.Atoi(strings.TrimSpace(read(s.Files, path.Join(p, "capacity"))))
		if err == nil && v >= 0 && v <= 100 {
			out = append(out, fmt.Sprintf("%s %d%%", e.Name(), v))
		}
	}
	return out
}
func localMail(_ context.Context, s Source, _ []string) []string {
	if s.Files == nil || s.Account == "" || strings.ContainsAny(s.Account, "/\\") {
		return nil
	}
	if strings.HasPrefix(s.Home, "/") {
		p := strings.TrimPrefix(path.Join(s.Home, "Maildir/new"), "/")
		if entries, e := fs.ReadDir(s.Files, p); e == nil {
			count := 0
			for _, f := range entries {
				if !f.IsDir() && !strings.HasPrefix(f.Name(), ".") {
					count++
				}
			}
			return []string{fmt.Sprintf("%d new (Maildir)", count)}
		}
	}
	for _, dir := range []string{"var/mail", "var/spool/mail"} {
		if info, e := fs.Stat(s.Files, path.Join(dir, s.Account)); e == nil && info.Mode().IsRegular() {
			if info.Size() > 0 {
				return []string{"Local mailbox has mail"}
			}
			return []string{"Local mailbox empty"}
		}
	}
	return nil
}
func history(n int) func(context.Context, Source, []string) []string {
	return func(ctx context.Context, s Source, _ []string) []string {
		if s.Account == "" || s.History == nil {
			return nil
		}
		return s.History(ctx, s.Account, n)
	}
}

func network(ssid bool) func(context.Context, Source, []string) []string {
	return func(ctx context.Context, s Source, _ []string) []string {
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
