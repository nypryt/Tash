// Package tailscale wraps the Tailscale CLI and normalizes its status output
// into the device/relay model used by Tash and Tashnet.
package tailscale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/execx"
	"tash.dev/tash/internal/geo"
	"tash.dev/tash/internal/platform"
)

type Device struct {
	ID             string        `json:"id"`
	Host           string        `json:"host"`
	DNS            string        `json:"dns,omitempty"`
	OS             string        `json:"os,omitempty"`
	IPs            []string      `json:"ips,omitempty"`
	Online         bool          `json:"online"`
	Self           bool          `json:"self,omitempty"`
	ExitNode       bool          `json:"exit_node,omitempty"`
	ExitNodeOption bool          `json:"exit_node_option,omitempty"`
	Relay          string        `json:"relay,omitempty"`
	RelayName      string        `json:"relay_name,omitempty"`
	LastSeen       time.Time     `json:"last_seen,omitempty"`
	RxBytes        int64         `json:"rx_bytes,omitempty"`
	TxBytes        int64         `json:"tx_bytes,omitempty"`
	Location       *geo.Location `json:"location,omitempty"`
	LocationSource string        `json:"location_source,omitempty"`
	Tags           []string      `json:"tags,omitempty"`
}

type Relay struct {
	Code     string       `json:"code"`
	Name     string       `json:"name"`
	Location geo.Location `json:"location"`
}

type Status struct {
	Installed    bool     `json:"installed"`
	Binary       string   `json:"binary,omitempty"`
	Running      bool     `json:"running"`
	BackendState string   `json:"backend_state,omitempty"`
	Version      string   `json:"version,omitempty"`
	Tailnet      string   `json:"tailnet,omitempty"`
	MagicDNS     string   `json:"magic_dns,omitempty"`
	Self         *Device  `json:"self,omitempty"`
	Devices      []Device `json:"devices,omitempty"`
	Relays       []Relay  `json:"relays,omitempty"`
	Health       []string `json:"health,omitempty"`
	Err          string   `json:"err,omitempty"`
}

func (s Status) OnlineCount() int {
	n := 0
	for _, d := range s.Devices {
		if d.Online {
			n++
		}
	}
	return n
}

func (s Status) DeviceCount() int {
	n := len(s.Devices)
	if s.Self != nil {
		n++
	}
	return n
}

func (s Status) StateLabel() string {
	if !s.Installed {
		return "Not installed"
	}
	if s.Running {
		return "Connected"
	}
	// When the CLI exits non-zero because the daemon is stopped or the node
	// is logged out, Collect still derives BackendState from that output. Keep
	// those actionable states ahead of the generic error fallback so the TUI
	// shows "Stopped"/"Needs login" instead of a bare "Offline".
	switch s.BackendState {
	case "Stopped":
		return "Stopped"
	case "NeedsLogin":
		return "Needs login"
	case "Starting":
		return "Starting"
	case "NoState":
		return "Unknown"
	case "Running", "":
		return "Offline"
	default:
		if s.Err != "" {
			return "Offline"
		}
		return s.BackendState
	}
}

func (s Status) SelfIP() string {
	if s.Self == nil {
		return ""
	}
	for _, ip := range s.Self.IPs {
		if strings.Contains(ip, ".") {
			return ip
		}
	}
	if len(s.Self.IPs) > 0 {
		return s.Self.IPs[0]
	}
	return ""
}

func (s Status) ByHost(host string) (Device, bool) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return Device{}, false
	}
	match := func(d Device) bool {
		return strings.ToLower(strings.TrimSuffix(d.Host, ".")) == host ||
			strings.ToLower(strings.TrimSuffix(d.DNS, ".")) == host ||
			strings.ToLower(strings.TrimSuffix(shortDNS(d.DNS), ".")) == host
	}
	for _, d := range s.Devices {
		if match(d) {
			return d, true
		}
	}
	if s.Self != nil && match(*s.Self) {
		return *s.Self, true
	}
	return Device{}, false
}

// findBinaryDefault looks up the Tailscale CLI across supported platforms.
// findBinary and runExec are seams used by tests to simulate a missing or
// disappearing binary and stalled/failing commands without a real tailnet.
var (
	findBinary = findBinaryDefault
	runExec    = execx.Run
)

func findBinaryDefault() string {
	candidates := []string{"tailscale"}
	switch platform.Current() {
	case "windows":
		candidates = append(candidates,
			`C:\Program Files\Tailscale\tailscale.exe`,
			`C:\Program Files (x86)\Tailscale\tailscale.exe`,
			"tailscale.exe")
	case "darwin":
		candidates = append(candidates,
			"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
			"/usr/local/bin/tailscale",
			"/opt/homebrew/bin/tailscale")
	default:
		candidates = append(candidates,
			"/usr/bin/tailscale",
			"/usr/local/bin/tailscale",
			"/snap/bin/tailscale")
	}
	return platform.Which(candidates...)
}

// FindBinary locates the Tailscale CLI across supported platforms.
func FindBinary() string { return findBinary() }

func normalizeCtx(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func relayCode(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// Collect runs `tailscale status --json` and enriches it with DERP locations
// and user overrides.
func Collect(ctx context.Context, cfg *config.Config) Status {
	ctx = normalizeCtx(ctx)
	bin := findBinary()
	st := Status{Binary: bin, Installed: bin != ""}
	if bin == "" {
		st.Err = "tailscale is not installed"
		return st
	}
	res := runExec(ctx, 5*time.Second, bin, "status", "--json")
	if !res.OK() {
		// The binary can be removed between discovery and execution (for
		// example during an uninstall or upgrade). Never keep reporting a
		// stale "installed" state if it is gone now.
		if findBinary() == "" {
			return Status{Err: "tailscale is not installed"}
		}
		st.Err = res.Summary()
		st.BackendState = guessState(res.Output())
		return st
	}
	raw, err := parseStatus(res.Stdout)
	if err != nil {
		st.Err = "parse status: " + err.Error()
		return st
	}
	st.Version = raw.Version
	st.BackendState = raw.BackendState
	st.Running = raw.BackendState == "Running"
	// CurrentTailnet is null whenever Tailscale is stopped or signed out, so
	// every nested field must be guarded before dereferencing.
	if raw.CurrentTailnet != nil {
		st.Tailnet = strings.TrimSuffix(strings.TrimSpace(raw.CurrentTailnet.Name), ".")
		if st.Tailnet == "" {
			st.Tailnet = strings.TrimSuffix(strings.TrimSpace(raw.CurrentTailnet.MagicDNSSuffix), ".")
		}
	}
	if st.Tailnet == "" {
		st.Tailnet = strings.TrimSuffix(strings.TrimSpace(raw.MagicDNSSuffix), ".")
	}
	if st.Tailnet == "" {
		st.Tailnet = "tailnet"
	}
	st.MagicDNS = raw.MagicDNSSuffix
	if st.MagicDNS == "" && raw.CurrentTailnet != nil {
		st.MagicDNS = raw.CurrentTailnet.MagicDNSSuffix
	}
	st.Health = raw.Health

	derp := loadDerp(ctx, bin)
	relayByCode := map[string]Relay{}
	used := map[string]bool{}
	if raw.Self != nil {
		if code := relayCode(raw.Self.Relay); code != "" {
			used[code] = true
		}
	}
	for _, p := range raw.Peer {
		if p == nil {
			continue
		}
		if code := relayCode(p.Relay); code != "" {
			used[code] = true
		}
	}
	for code := range used {
		if info, ok := derp[code]; ok {
			relayByCode[code] = Relay{
				Code: info.Code,
				Name: info.Name,
				Location: geo.Location{
					Lat: info.Lat, Lon: info.Lon, City: info.Name,
				},
			}
		}
	}
	relayCodes := make([]string, 0, len(relayByCode))
	for code := range relayByCode {
		relayCodes = append(relayCodes, code)
	}
	sort.Strings(relayCodes)
	for _, code := range relayCodes {
		st.Relays = append(st.Relays, relayByCode[code])
	}

	resolve := func(p *rawPeer, self bool) *Device {
		if p == nil {
			return nil
		}
		d := &Device{
			ID:             p.ID,
			Host:           p.HostName,
			DNS:            strings.TrimSuffix(p.DNSName, "."),
			OS:             p.OS,
			IPs:            append([]string{}, p.TailscaleIPs...),
			Online:         p.Online,
			Self:           self,
			ExitNode:       p.ExitNode,
			ExitNodeOption: p.ExitNodeOption,
			Relay:          relayCode(p.Relay),
			RxBytes:        p.RxBytes,
			TxBytes:        p.TxBytes,
			Tags:           append([]string{}, p.Tags...),
		}
		if d.Host == "" {
			d.Host = shortDNS(d.DNS)
		}
		if d.Host == "" {
			d.Host = "unknown"
		}
		if t, err := time.Parse(time.RFC3339Nano, p.LastSeen); err == nil && t.Year() > 1970 {
			d.LastSeen = t
		}
		if info, ok := relayByCode[d.Relay]; ok {
			d.RelayName = info.Name
		} else if d.Relay != "" {
			d.RelayName = d.Relay
		}
		names := []string{d.Host, d.DNS, shortDNS(d.DNS), d.ID}
		names = append(names, d.IPs...)
		if cfg != nil {
			if loc, ok := cfg.FindLocation(names...); ok {
				l := loc
				d.Location = &l
				d.LocationSource = "manual"
				return d
			}
		}
		if p.Location != nil {
			if loc, ok := p.Location.toGeo(); ok {
				d.Location = &loc
				d.LocationSource = "shared"
				return d
			}
		}
		if info, ok := relayByCode[d.Relay]; ok {
			loc := info.Location
			d.Location = &loc
			d.LocationSource = "relay:" + d.Relay
		}
		return d
	}

	st.Self = resolve(raw.Self, true)
	seen := map[string]bool{}
	for _, p := range raw.Peer {
		d := resolve(p, false)
		if d == nil {
			continue
		}
		key := d.ID
		if key == "" {
			key = d.Host
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		st.Devices = append(st.Devices, *d)
	}
	sort.SliceStable(st.Devices, func(i, j int) bool {
		if st.Devices[i].Online != st.Devices[j].Online {
			return st.Devices[i].Online
		}
		return strings.ToLower(st.Devices[i].Host) < strings.ToLower(st.Devices[j].Host)
	})
	return st
}

type rawStatus struct {
	Version        string              `json:"Version"`
	BackendState   string              `json:"BackendState"`
	Self           *rawPeer            `json:"Self"`
	Peer           map[string]*rawPeer `json:"Peer"`
	CurrentTailnet *rawTailnet         `json:"CurrentTailnet"`
	MagicDNSSuffix string              `json:"MagicDNSSuffix"`
	Health         []string            `json:"Health"`
}

type rawTailnet struct {
	Name            string `json:"Name"`
	MagicDNSSuffix  string `json:"MagicDNSSuffix"`
	MagicDNSEnabled bool   `json:"MagicDNSEnabled"`
}

type rawPeer struct {
	ID             string       `json:"ID"`
	HostName       string       `json:"HostName"`
	DNSName        string       `json:"DNSName"`
	OS             string       `json:"OS"`
	TailscaleIPs   []string     `json:"TailscaleIPs"`
	Online         bool         `json:"Online"`
	ExitNode       bool         `json:"ExitNode"`
	ExitNodeOption bool         `json:"ExitNodeOption"`
	LastSeen       string       `json:"LastSeen"`
	RxBytes        int64        `json:"RxBytes"`
	TxBytes        int64        `json:"TxBytes"`
	Relay          string       `json:"Relay"`
	Location       *rawLocation `json:"Location"`
	Tags           []string     `json:"Tags"`
}

type rawLocation struct {
	Latitude    float64 `json:"Latitude"`
	Longitude   float64 `json:"Longitude"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	City        string  `json:"City"`
	CityCode    string  `json:"CityCode"`
	Country     string  `json:"Country"`
	CountryCode string  `json:"CountryCode"`
}

func (l *rawLocation) toGeo() (geo.Location, bool) {
	if l == nil {
		return geo.Location{}, false
	}
	lat, lon := l.Latitude, l.Longitude
	if lat == 0 && lon == 0 {
		lat, lon = l.Lat, l.Lon
	}
	loc := geo.Location{Lat: lat, Lon: lon, City: l.City, Country: l.Country}
	if loc.Zero() || !loc.Valid() {
		return geo.Location{}, false
	}
	if loc.City == "" {
		loc.City = l.CityCode
	}
	if loc.Country == "" {
		loc.Country = l.CountryCode
	}
	return loc, true
}

func parseStatus(s string) (*rawStatus, error) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))
	if s == "" {
		return nil, errors.New("empty status output")
	}
	// json.Unmarshal silently accepts a bare null and leaves a zero value,
	// which would otherwise masquerade as a valid empty tailnet.
	if s == "null" {
		return nil, errors.New("empty status document")
	}
	var raw rawStatus
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, err
	}
	return &raw, nil
}

func shortDNS(dns string) string {
	dns = strings.TrimSuffix(dns, ".")
	if i := strings.IndexByte(dns, '.'); i > 0 {
		return dns[:i]
	}
	return dns
}

func guessState(out string) string {
	l := strings.ToLower(out)
	switch {
	case strings.Contains(l, "logged out"), strings.Contains(l, "needs login"), strings.Contains(l, "not logged in"):
		return "NeedsLogin"
	case strings.Contains(l, "stopped"):
		return "Stopped"
	case strings.Contains(l, "not running"),
		strings.Contains(l, "isn't running"),
		strings.Contains(l, "doesn't appear to be running"),
		strings.Contains(l, "failed to connect to local tailscaled"),
		strings.Contains(l, "tailscaled"):
		return "Stopped"
	default:
		return "Offline"
	}
}

type derpRegion struct {
	Code string
	Name string
	Lat  float64
	Lon  float64
}

var (
	derpMu    sync.Mutex
	derpAt    time.Time
	derpBin   string
	derpCache map[string]derpRegion
)

// loadDerp fetches relay coordinates from `tailscale debug derp-map`, falling
// back to a built-in table. Results are cached for ten minutes.
func loadDerp(ctx context.Context, bin string) map[string]derpRegion {
	ctx = normalizeCtx(ctx)
	derpMu.Lock()
	if derpCache != nil && time.Since(derpAt) < 10*time.Minute && derpBin == bin {
		c := derpCache
		derpMu.Unlock()
		return c
	}
	derpMu.Unlock()

	merged := builtinDerp()
	res := runExec(ctx, 5*time.Second, bin, "debug", "derp-map")
	if res.OK() {
		var raw struct {
			Regions map[string]struct {
				RegionID   int     `json:"RegionID"`
				RegionCode string  `json:"RegionCode"`
				RegionName string  `json:"RegionName"`
				Latitude   float64 `json:"Latitude"`
				Longitude  float64 `json:"Longitude"`
			} `json:"Regions"`
		}
		if json.Unmarshal([]byte(res.Stdout), &raw) == nil {
			for _, r := range raw.Regions {
				code := strings.ToLower(strings.TrimSpace(r.RegionCode))
				if code == "" && r.RegionID > 0 {
					code = strconv.Itoa(r.RegionID)
				}
				if code == "" || (r.Latitude == 0 && r.Longitude == 0) {
					continue
				}
				if r.Latitude < -90 || r.Latitude > 90 || r.Longitude < -180 || r.Longitude > 180 {
					continue
				}
				name := r.RegionName
				if name == "" {
					name = code
				}
				merged[code] = derpRegion{Code: code, Name: name, Lat: r.Latitude, Lon: r.Longitude}
			}
		}
	}

	derpMu.Lock()
	derpCache = merged
	derpAt = time.Now()
	derpBin = bin
	derpMu.Unlock()
	return merged
}

var pingRe = regexp.MustCompile(`(?i)\bin\s+([0-9.]+)\s*ms`)

// Ping pings a peer through Tailscale and extracts the latency.
func Ping(ctx context.Context, host string, timeout time.Duration) (string, float64, error) {
	ctx = normalizeCtx(ctx)
	bin := findBinary()
	if bin == "" {
		return "", 0, fmt.Errorf("tailscale is not installed")
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	secs := int(timeout.Seconds())
	if secs < 1 {
		secs = 1
	}
	res := runExec(ctx, timeout+3*time.Second, bin, "ping", "--timeout", fmt.Sprintf("%ds", secs), "--c", "1", host)
	out := strings.TrimSpace(res.Output())
	if !res.OK() {
		if out == "" {
			out = res.Summary()
		}
		return out, 0, fmt.Errorf("%s", res.Summary())
	}
	lat := 0.0
	if m := pingRe.FindStringSubmatch(out); len(m) == 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			lat = v
		}
	}
	return out, lat, nil
}

// IP4 returns the first Tailscale IPv4 address of this node.
func IP4(ctx context.Context) string {
	ctx = normalizeCtx(ctx)
	bin := findBinary()
	if bin == "" {
		return ""
	}
	res := runExec(ctx, 3*time.Second, bin, "ip", "-4")
	if !res.OK() {
		return ""
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if ip := net.ParseIP(line); ip != nil && ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}

// Version returns the installed Tailscale version string.
func Version(ctx context.Context) string {
	ctx = normalizeCtx(ctx)
	bin := findBinary()
	if bin == "" {
		return ""
	}
	res := runExec(ctx, 3*time.Second, bin, "version")
	if !res.OK() {
		return ""
	}
	line := strings.TrimSpace(strings.Split(strings.TrimSpace(res.Stdout), "\n")[0])
	return line
}

// InstallHint returns a platform-appropriate install command for display.
func InstallHint() string {
	switch platform.Current() {
	case "windows":
		return "winget install -e --id Tailscale.Tailscale"
	case "darwin":
		return "brew install --cask tailscale"
	default:
		return "curl -fsSL https://tailscale.com/install.sh | sh"
	}
}
