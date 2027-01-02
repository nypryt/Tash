package tashnet

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/tailscale"
)

type probeCacheEntry struct {
	hello   Hello
	latency time.Duration
	stats   *Stats
	errText string
	at      time.Time
	// partial marks an entry whose authenticated stats were unavailable or
	// fell back to a quick summary without storage/NAS details yet. Those
	// entries expire quickly so discovery picks up the full snapshot soon.
	partial bool
}

var probeCache = struct {
	sync.Mutex
	m map[string]probeCacheEntry
}{m: map[string]probeCacheEntry{}}

const (
	probeCacheLimit = 512
	partialProbeTTL = 2 * time.Second
)

func cacheGet(key string, ttl time.Duration) (probeCacheEntry, bool) {
	probeCache.Lock()
	defer probeCache.Unlock()
	e, ok := probeCache.m[key]
	if !ok {
		return probeCacheEntry{}, false
	}
	age := time.Since(e.at)
	if e.errText != "" {
		if age < ttl/2 {
			return e, true
		}
		return probeCacheEntry{}, false
	}
	limit := ttl
	if e.partial && partialProbeTTL < limit {
		limit = partialProbeTTL
	}
	if age < limit {
		return e, true
	}
	return probeCacheEntry{}, false
}

func cacheStore(key string, e probeCacheEntry) {
	probeCache.Lock()
	defer probeCache.Unlock()
	if probeCache.m == nil {
		probeCache.m = map[string]probeCacheEntry{}
	}
	if _, exists := probeCache.m[key]; !exists && len(probeCache.m) >= probeCacheLimit {
		now := time.Now()
		for k, v := range probeCache.m {
			if now.Sub(v.at) > 10*time.Minute {
				delete(probeCache.m, k)
			}
		}
		for k := range probeCache.m {
			if len(probeCache.m) < probeCacheLimit {
				break
			}
			delete(probeCache.m, k)
		}
	}
	probeCache.m[key] = e
}

// ResetProbeCache clears discovery results (used by tests and after network
// settings change).
func ResetProbeCache() {
	probeCache.Lock()
	probeCache.m = map[string]probeCacheEntry{}
	probeCache.Unlock()
}

// Discover probes online Tailscale peers for Tash agents. Probes and results
// are cached for the configured discovery TTL.
func Discover(ctx context.Context, cfg config.Config, ts tailscale.Status) []Peer {
	if err := ValidateKey(cfg.Tashnet.Key); err != nil {
		return nil
	}
	port := cfg.Tashnet.Port
	if port <= 0 {
		port = DefaultPort
	}
	timeout := time.Duration(cfg.Network.ProbeTimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 800 * time.Millisecond
	}
	ttl := time.Duration(cfg.Network.DiscoveryTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 20 * time.Second
	}
	localID := NetworkID(cfg.Tashnet.Key)

	type target struct {
		dev tailscale.Device
		ip  string
		ck  string
	}
	var targets []target
	seen := map[string]bool{}
	for _, d := range ts.Devices {
		if d.Self || !d.Online {
			continue
		}
		ip := firstIPv4(d.IPs)
		if ip == "" {
			continue
		}
		ck := net.JoinHostPort(ip, strconv.Itoa(port)) + "|" + localID
		if seen[ck] {
			continue
		}
		seen[ck] = true
		targets = append(targets, target{dev: d, ip: ip, ck: ck})
	}
	if len(targets) == 0 {
		return nil
	}

	type outcome struct {
		hello   *Hello
		latency time.Duration
		stats   *Stats
		errText string
	}
	outcomes := make([]outcome, len(targets))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 12)
	statsTimeout := timeout * 3
	if statsTimeout < 1200*time.Millisecond {
		statsTimeout = 1200 * time.Millisecond
	}
	if statsTimeout > 4*time.Second {
		statsTimeout = 4 * time.Second
	}

	for i := range targets {
		t := targets[i]
		if e, ok := cacheGet(t.ck, ttl); ok {
			if e.errText != "" {
				outcomes[i] = outcome{errText: e.errText}
			} else {
				h := e.hello
				outcomes[i] = outcome{hello: &h, latency: e.latency, stats: e.stats}
			}
			continue
		}
		wg.Add(1)
		go func(i int, ip, ck string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				outcomes[i] = outcome{errText: ctx.Err().Error()}
				return
			}
			defer func() { <-sem }()
			h, lat, err := Probe(ctx, ip, port, timeout)
			if err != nil {
				cacheStore(ck, probeCacheEntry{errText: err.Error(), at: time.Now()})
				outcomes[i] = outcome{errText: err.Error()}
				return
			}
			// Same-network peers also share live performance, storage and NAS
			// usage through the authenticated stats endpoint. A stats failure
			// must never hide the peer itself.
			var stats *Stats
			partial := false
			if h.NetworkID == localID {
				if st, serr := FetchStats(ctx, ip, h.Port, cfg.Tashnet.Key, statsTimeout); serr == nil && st != nil {
					stats = st
					if len(st.Disks) == 0 || (cfg.Modules.NAS && st.NAS == nil) {
						partial = true
					}
				} else {
					partial = true
				}
			}
			cacheStore(ck, probeCacheEntry{hello: *h, latency: lat, stats: stats, at: time.Now(), partial: partial})
			outcomes[i] = outcome{hello: h, latency: lat, stats: stats}
		}(i, t.ip, t.ck)
	}
	wg.Wait()

	var peers []Peer
	for i, t := range targets {
		o := outcomes[i]
		if o.errText != "" || o.hello == nil {
			continue
		}
		h := o.hello
		p := Peer{
			Host:        t.dev.Host,
			DNS:         t.dev.DNS,
			IP:          t.ip,
			Port:        h.Port,
			OS:          t.dev.OS,
			Version:     h.Version,
			Name:        h.Name,
			AgentID:     h.AgentID,
			NetworkID:   h.NetworkID,
			SameNetwork: h.NetworkID == localID,
			LatencyMS:   o.latency.Milliseconds(),
			SSH:         h.SSH && h.NetworkID == localID,
		}
		if p.Port <= 0 {
			p.Port = port
		}
		if p.OS == "" {
			p.OS = h.OS
		}
		if strings.TrimSpace(p.Name) == "" {
			p.Name = t.dev.Host
		}
		if h.Location != nil && !h.Location.Zero() && h.Location.Valid() {
			loc := *h.Location
			p.Location = &loc
		}
		if o.stats != nil && p.SameNetwork {
			st := o.stats
			p.Performance = &Performance{
				Uptime: st.Uptime, CPUPercent: st.CPUPercent,
				CPUCores: st.CPUCores, CPUModel: st.CPUModel, Procs: st.Procs,
				MemPercent: st.MemPercent, MemUsed: st.MemUsed, MemTotal: st.MemTotal,
				SwapUsed: st.SwapUsed, SwapTotal: st.SwapTotal,
				Load1: st.Load1, Load5: st.Load5, Load15: st.Load15,
				LoadSupported: st.LoadSupported, NetRx: st.NetRx, NetTx: st.NetTx,
			}
			if len(st.Disks) > 0 {
				p.Storage = append([]DiskUsage(nil), st.Disks...)
			}
			if st.NAS != nil {
				nas := *st.NAS
				p.NAS = &nas
			}
		}
		peers = append(peers, p)
	}
	sort.SliceStable(peers, func(i, j int) bool {
		if peers[i].SameNetwork != peers[j].SameNetwork {
			return peers[i].SameNetwork
		}
		if peers[i].LatencyMS != peers[j].LatencyMS {
			return peers[i].LatencyMS < peers[j].LatencyMS
		}
		return strings.ToLower(peers[i].Name) < strings.ToLower(peers[j].Name)
	})
	return peers
}

func firstIPv4(ips []string) string {
	for _, s := range ips {
		if ip := net.ParseIP(s); ip != nil && ip.To4() != nil && !ip.IsLoopback() {
			return s
		}
	}
	for _, s := range ips {
		if ip := net.ParseIP(s); ip != nil && !ip.IsLoopback() {
			return s
		}
	}
	return ""
}

func localAgent(ctx context.Context, cfg config.Config, ts tailscale.Status, ctrl *Controller) (bool, string) {
	port := cfg.Tashnet.Port
	if port <= 0 {
		port = DefaultPort
	}
	if ctrl != nil && ctrl.Running() {
		return true, ctrl.Addr()
	}
	hosts := []string{"127.0.0.1"}
	if ip := ts.SelfIP(); ip != "" {
		hosts = append(hosts, ip)
	}
	for _, host := range hosts {
		if HealthCheck(ctx, host, port, 350*time.Millisecond) {
			return true, net.JoinHostPort(host, strconv.Itoa(port))
		}
	}
	return false, ""
}

// Collect builds Tashnet's dashboard status: local agent health, recent
// messages and discovered peers.
func Collect(ctx context.Context, cfg config.Config, ts tailscale.Status, ctrl *Controller) Status {
	port := cfg.Tashnet.Port
	if port <= 0 {
		port = DefaultPort
	}
	st := Status{Port: port}
	if err := ValidateKey(cfg.Tashnet.Key); err != nil {
		if strings.TrimSpace(cfg.Tashnet.Key) == "" {
			st.Err = "no network key configured"
		} else {
			st.Err = err.Error()
		}
		return st
	}
	st.KeySet = true
	st.NetworkID = NetworkID(cfg.Tashnet.Key)

	running, addr := localAgent(ctx, cfg, ts, ctrl)
	st.AgentRunning = running
	st.AgentAddr = addr
	if running {
		if ctrl != nil && ctrl.Running() {
			st.Messages = tailMessages(ctrl.Messages(), 30)
		} else if host, _, err := net.SplitHostPort(addr); err == nil {
			if msgs, err := FetchMessages(ctx, host, port, cfg.Tashnet.Key, 1200*time.Millisecond); err == nil {
				st.Messages = tailMessages(msgs, 30)
			}
		}
	}
	if cfg.Tashnet.AutoDiscover {
		st.Peers = Discover(ctx, cfg, ts)
	}
	return st
}

func tailMessages(in []Message, n int) []Message {
	if n > 0 && len(in) > n {
		in = in[len(in)-n:]
	}
	out := make([]Message, len(in))
	copy(out, in)
	return out
}
