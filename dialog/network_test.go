package dialog

import (
	"context"
	_ "embed"
	"errors"
	"io/fs"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arran4/gocdm/auth"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

//go:embed testdata/network/wireless.txt
var wirelessFixture []byte

//go:embed testdata/network/iw-connected.txt
var iwFixture string

type deniedNetworkFS struct{}

func (deniedNetworkFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }

func TestNetworkLinkStatus(t *testing.T) {
	t.Parallel()
	wifi := func(state, carrier string) fstest.MapFS {
		files := fstest.MapFS{
			"sys/class/net/wlan0/phy80211":  {Mode: fs.ModeDir},
			"sys/class/net/wlan0/operstate": {Data: []byte(state)},
			"proc/net/wireless":             {Data: wirelessFixture},
		}
		if carrier != "" {
			files["sys/class/net/wlan0/carrier"] = &fstest.MapFile{Data: []byte(carrier)}
		}
		return files
	}
	wired := func() fstest.MapFS {
		return fstest.MapFS{
			"sys/class/net/enp0s2/device":    {Mode: fs.ModeDir},
			"sys/class/net/enp0s2/type":      {Data: []byte("1")},
			"sys/class/net/enp0s2/operstate": {Data: []byte("up")},
			"sys/class/net/enp0s2/carrier":   {Data: []byte("1")},
		}
	}
	both := wifi("down", "")
	for k, v := range wired() {
		both[k] = v
	}
	unknownSignal := wifi("up", "1")
	unknownSignal["proc/net/wireless"] = &fstest.MapFile{Data: []byte("wlan0: 0000 80. 45. 3.")}
	for _, tt := range []struct {
		name               string
		files              fstest.MapFS
		showSSID           bool
		wantLink, wantSSID string
		wantCalls          int
		wantErr            bool
	}{
		{"wifi", wifi("up", "1"), false, "Wi-Fi connected (-42 dBm)", "", 0, false},
		{"explicit SSID", wifi("up", "1"), true, "Wi-Fi connected (-42 dBm)", "Conference [guest]", 1, false},
		{"relative signal omitted", unknownSignal, false, "Wi-Fi connected", "", 0, false},
		{"carrier lost", wifi("up", "0"), true, "Wi-Fi disconnected", "", 0, false},
		{"wifi down", wifi("down", ""), true, "Wi-Fi disconnected", "", 0, false},
		{"wifi dormant", wifi("dormant", "1"), true, "Wi-Fi disconnected", "", 0, false},
		{"wifi unavailable", wifi("unknown", ""), true, "Wi-Fi unavailable", "", 0, false},
		{"wired", wired(), false, "Wired connected", "", 0, false},
		{"wired with wifi down", both, true, "Wired connected, Wi-Fi disconnected", "", 0, false},
		{"no interfaces", fstest.MapFS{"sys/class/net/lo": {Mode: fs.ModeDir}}, true, "No network link", "", 0, false},
		{"virtual link", fstest.MapFS{"sys/class/net/veth0/operstate": {Data: []byte("up")}}, false, "Network link up", "", 0, false},
		{"unavailable metadata", fstest.MapFS{}, true, "", "", 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			got, err := readNetworkStatus(context.Background(), tt.files, tt.showSSID, func(_ context.Context, name string) string {
				calls++
				if name != "wlan0" {
					t.Fatalf("unexpected interface %q", name)
				}
				return parseSSID(iwFixture)
			})
			if got.Link != tt.wantLink || got.SSID != tt.wantSSID || calls != tt.wantCalls || (err != nil) != tt.wantErr {
				t.Fatalf("status=%+v calls=%d err=%v", got, calls, err)
			}
		})
	}
	if _, err := readNetworkStatus(context.Background(), deniedNetworkFS{}, true, nil); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("permission failure lost: %v", err)
	}
	if ssid := parseSSID("Not connected.\nSSID: should not appear"); ssid != "" {
		t.Fatalf("unassociated SSID disclosed: %q", ssid)
	}
}

func TestNetworkStatusDisplayFields(t *testing.T) {
	now := time.Time{}
	files := fstest.MapFS{}
	status := NetworkStatus{Link: "Wi-Fi connected", SSID: "Conference\x1b[guest]"}
	for _, tt := range []struct{ fields, want string }{
		{"network", "Wi-Fi connected"},
		{"network ssid", "Wi-Fi connected  |  SSID Conference[guest]"},
		{"ssid", "SSID Conference[guest]"},
		{"none", ""},
	} {
		got := loginStatusText(strings.Fields(tt.fields), 80, now, files, status)
		if got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.fields, got, tt.want)
		}
	}
}

// Drive the simulated terminal from actual draws rather than sleeping for redraws.
type networkScreen struct {
	tcell.SimulationScreen
	onFrame func(string)
}

func (screen *networkScreen) Show() {
	screen.SimulationScreen.Show()
	cells, _, _ := screen.GetContents()
	var text strings.Builder
	for _, cell := range cells {
		text.WriteString(string(cell.Runes))
	}
	screen.onFrame(text.String())
}

func TestNetworkStatusCtrlLRefreshesLoginWithoutDisclosingSSID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var calls atomic.Int32
	var first, second bool
	screen := &networkScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8")}
	screen.onFrame = func(frame string) {
		if strings.Contains(frame, "Private SSID") {
			t.Error("SSID appeared without opt-in")
		}
		if !first && strings.Contains(frame, "Wi-Fi connected") {
			first = true
			_ = screen.PostEvent(tcell.NewEventKey(tcell.KeyRune, 'u', tcell.ModNone))
			_ = screen.PostEvent(tcell.NewEventKey(tcell.KeyCtrlL, 0, tcell.ModNone))
		}
		if first && !second && strings.Contains(frame, "Wi-Fi disconnected") {
			second = true
			_ = screen.PostEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		}
	}
	provider := NetworkStatusOption{Read: func(_ context.Context, includeSSID bool) (NetworkStatus, error) {
		if includeSSID {
			t.Error("SSID requested without opt-in")
		}
		if calls.Add(1) == 1 {
			return NetworkStatus{Link: "Wi-Fi connected", SSID: "Private SSID"}, nil
		}
		return NetworkStatus{Link: "Wi-Fi disconnected"}, nil
	}}
	conversation := NewConversation("Login", "", "dev", ScreenOption{Screen: screen}, ContextOption{Context: ctx}, LoginStatusOption{Fields: "network"}, provider)
	response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptVisible, Text: "Username"})
	if err != nil || response != "u" || !first || !second || calls.Load() != 2 {
		t.Fatalf("response=%q calls=%d first=%v second=%v err=%v", response, calls.Load(), first, second, err)
	}
}

func TestNetworkStatusPeriodicRedraw(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var calls atomic.Int32
	var second bool
	screen := &networkScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8")}
	screen.onFrame = func(frame string) {
		if !second && strings.Contains(frame, "Network unavailable") {
			second = true
			_ = screen.PostEvent(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone))
		}
	}
	provider := NetworkStatusOption{Read: func(_ context.Context, includeSSID bool) (NetworkStatus, error) {
		if !includeSSID {
			t.Error("SSID opt-in was lost")
		}
		if calls.Add(1) == 1 {
			return NetworkStatus{Link: "Wi-Fi connected", SSID: "Guest"}, nil
		}
		return NetworkStatus{}, errors.New("metadata unavailable")
	}}
	options := []any{ScreenOption{Screen: screen}, ContextOption{Context: ctx}, LoginStatusOption{Fields: "network ssid"}, provider}
	app, _, _, err := newDialog("", options)
	if err != nil {
		t.Fatal(err)
	}
	root := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(tview.NewBox(), 0, 1, false)
	refresh := addLoginStatus(ctx, app, root, options)
	if refresh.interval != 15*time.Second {
		t.Fatalf("unexpected production refresh %v", refresh.interval)
	}
	refresh.interval = 10 * time.Millisecond
	if err := runDialog(app, root, ctx, refresh); err != nil || calls.Load() < 2 || !second {
		t.Fatalf("periodic provider calls=%d second=%v err=%v", calls.Load(), second, err)
	}
}

func TestNetworkStatusIsOptionalAndDoesNotBlockLogin(t *testing.T) {
	for _, fields := range []string{"", "none", "network"} {
		t.Run(fields, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			called := make(chan struct{}, 1)
			finished := make(chan struct{})
			provider := NetworkStatusOption{Read: func(ctx context.Context, _ bool) (NetworkStatus, error) {
				called <- struct{}{}
				<-ctx.Done()
				close(finished)
				return NetworkStatus{}, ctx.Err()
			}}
			screen := &promptScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), input: "Ω", visible: true}
			conversation := NewConversation("Login", "", "dev", ScreenOption{Screen: screen}, ContextOption{Context: ctx}, LoginStatusOption{Fields: fields}, provider)
			response, err := conversation.Prompt(auth.Prompt{Style: auth.PromptVisible, Text: "Username"})
			if err != nil || response != "Ω" || screen.error != nil {
				t.Fatalf("response=%q err=%v screen=%v", response, err, screen.error)
			}
			if fields != "network" {
				select {
				case <-called:
					t.Fatal("disabled network field called provider")
				default:
				}
				return
			}
			select {
			case <-finished:
			case <-ctx.Done():
				t.Fatal("network provider was not cancelled at dialog exit")
			}
		})
	}
}
