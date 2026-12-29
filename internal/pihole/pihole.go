// Package pihole queries a Pi-hole server (v6 password API with automatic
// fallback to the legacy v5 token API) for DNS blocking statistics and lets
// the dashboard toggle blocking.
package pihole

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tash.dev/tash/internal/config"
)

// Status is the snapshot of one Pi-hole server shown on the Pi-hole page.
type Status struct {
	Configured     bool      `json:"configured"`
	URL            string    `json:"url,omitempty"`
	Reachable      bool      `json:"reachable"`
	Version        string    `json:"version,omitempty"`
	APIVersion     int       `json:"api_version,omitempty"`
	QueryTotal     int64     `json:"query_total"`
	Blocked        int64     `json:"blocked"`
	BlockedPercent float64   `json:"blocked_percent"`
	DomainsBlocked int64     `json:"domains_blocked"`
	UniqueClients  int64     `json:"unique_clients"`
	Forwarded      int64     `json:"forwarded"`
	Cached         int64     `json:"cached"`
	Blocking       bool      `json:"blocking"`
	BlockingKnown  bool      `json:"blocking_known"`
	LatencyMS      int64     `json:"latency_ms"`
	TopDomains     []TopItem    `json:"top_domains,omitempty"`
	TopClients     []TopItem    `json:"top_clients,omitempty"`
	RecentQueries  []QueryRecord `json:"recent_queries,omitempty"`
	Err            string    `json:"err,omitempty"`
	Updated        time.Time `json:"updated,omitempty"`
}

// Flexible JSON number/string decoding used by the two Pi-hole APIs, which
// mix integer, float and quoted numeric values between versions.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == `""` {
		*f = 0
		return nil
	}
	s = strings.Trim(s, `"`)
	if s == "" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexFloat(v)
	return nil
}

type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	var ff flexFloat
	if err := ff.UnmarshalJSON(b); err != nil {
		return err
	}
	*f = flexInt(ff)
	return nil
}

type client struct {
	base     string
	token    string
	password string
	hc       *http.Client
}

// Collect queries Pi-hole and returns a Status. Network or authentication
// failures are reported in Status.Err instead of being returned as errors so
// the rest of the dashboard snapshot is unaffected.
func Collect(ctx context.Context, cfg config.Config) Status {
	st := Status{URL: strings.TrimSpace(cfg.PiHole.URL), Updated: time.Now()}
	if st.URL == "" {
		return st
	}
	st.Configured = true
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := time.Duration(cfg.PiHole.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	cl := &client{
		base:     strings.TrimRight(st.URL, "/"),
		token:    strings.TrimSpace(cfg.PiHole.APIToken),
		password: strings.TrimSpace(cfg.PiHole.Password),
		hc:       &http.Client{},
	}

	var err error
	// A configured v6 password prefers the modern API; otherwise the legacy
	// token path is used directly. With neither configured we still try v6
	// because Pi-hole can be configured without a password on a trusted LAN.
	if cl.password != "" {
		err = cl.collectV6(ctx, &st)
		if err != nil && cl.token != "" {
			if verr := cl.collectV5(ctx, &st); verr == nil {
				err = nil
			}
		}
	} else if cl.token != "" {
		err = cl.collectV5(ctx, &st)
	} else {
		err = cl.collectV6(ctx, &st)
	}
	st.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		st.Reachable = false
		st.Err = err.Error()
	}
	return st
}

func (cl *client) collectV6(ctx context.Context, st *Status) error {
	sid, err := cl.authV6(ctx)
	if err != nil {
		return err
	}
	var summary struct {
		Queries struct {
			Total          flexInt   `json:"total"`
			Blocked        flexInt   `json:"blocked"`
			PercentBlocked flexFloat `json:"percent_blocked"`
			Forwarded      flexInt   `json:"forwarded"`
			Cached         flexInt   `json:"cached"`
		} `json:"queries"`
		Clients struct {
			Active flexInt `json:"active"`
			Total  flexInt `json:"total"`
		} `json:"clients"`
		Gravity struct {
			DomainsBeingBlocked flexInt `json:"domains_being_blocked"`
			Blocked              flexInt `json:"blocked"`
		} `json:"gravity"`
	}
	if err := cl.getJSON(ctx, "/api/stats/summary", sid, &summary); err != nil {
		return err
	}
	st.APIVersion = 6
	st.QueryTotal = int64(summary.Queries.Total)
	st.Blocked = int64(summary.Queries.Blocked)
	st.BlockedPercent = float64(summary.Queries.PercentBlocked)
	if st.BlockedPercent <= 0 && st.QueryTotal > 0 && st.Blocked > 0 {
		st.BlockedPercent = float64(st.Blocked) / float64(st.QueryTotal) * 100
	}
	st.Forwarded = int64(summary.Queries.Forwarded)
	st.Cached = int64(summary.Queries.Cached)
	st.DomainsBlocked = int64(summary.Gravity.DomainsBeingBlocked)
	if st.DomainsBlocked == 0 {
		st.DomainsBlocked = int64(summary.Gravity.Blocked)
	}
	st.UniqueClients = int64(summary.Clients.Active)
	if st.UniqueClients == 0 {
		st.UniqueClients = int64(summary.Clients.Total)
	}
	// Blocking state is best-effort; older v6 builds phrase it differently.
	var blocking struct {
		Blocking json.RawMessage `json:"blocking"`
	}
	if err := cl.getJSON(ctx, "/api/dns/blocking", sid, &blocking); err == nil {
		if b, ok := rawBool(blocking.Blocking); ok {
			st.Blocking = b
			st.BlockingKnown = true
		}
	}
	// Version is optional information.
	var ver map[string]any
	if err := cl.getJSON(ctx, "/api/info/version", sid, &ver); err == nil {
		st.Version = extractVersion(ver)
	}
	// Rich details (top domains/clients and recent queries) are best effort;
	// the summary above is still useful if a detail endpoint is unavailable.
	cl.collectDetailsV6(ctx, sid, st)
	st.Reachable = true
	return nil
}

func (cl *client) collectV5(ctx context.Context, st *Status) error {
	var summary struct {
		DomainsBeingBlocked flexInt   `json:"domains_being_blocked"`
		DNSQueriesToday     flexInt   `json:"dns_queries_today"`
		AdsBlockedToday     flexInt   `json:"ads_blocked_today"`
		AdsPercentageToday  flexFloat `json:"ads_percentage_today"`
		UniqueClients       flexInt   `json:"unique_clients"`
		QueriesForwarded    flexInt   `json:"queries_forwarded"`
		QueriesCached       flexInt   `json:"queries_cached"`
		Status              string    `json:"status"`
	}
	path := "/admin/api.php?summaryRaw&auth=" + url.QueryEscape(cl.token)
	if err := cl.getJSON(ctx, path, "", &summary); err != nil {
		return err
	}
	st.APIVersion = 5
	st.QueryTotal = int64(summary.DNSQueriesToday)
	st.Blocked = int64(summary.AdsBlockedToday)
	st.BlockedPercent = float64(summary.AdsPercentageToday)
	st.DomainsBlocked = int64(summary.DomainsBeingBlocked)
	st.UniqueClients = int64(summary.UniqueClients)
	st.Forwarded = int64(summary.QueriesForwarded)
	st.Cached = int64(summary.QueriesCached)
	if status := strings.ToLower(strings.TrimSpace(summary.Status)); status != "" {
		if b, ok := parseBlockingString(status); ok {
			st.Blocking = b
			st.BlockingKnown = true
		}
	}
	if !st.BlockingKnown {
		var raw json.RawMessage
		spath := "/admin/api.php?status&auth=" + url.QueryEscape(cl.token)
		if err := cl.getJSON(ctx, spath, "", &raw); err == nil {
			var obj struct {
				Status json.RawMessage `json:"status"`
			}
			if json.Unmarshal(raw, &obj) == nil {
				if s := rawString(obj.Status); s != "" {
					if b, ok := parseBlockingString(s); ok {
						st.Blocking = b
						st.BlockingKnown = true
					}
				}
			}
		}
	}
	cl.collectDetailsV5(ctx, st)
	st.Reachable = true
	return nil
}

func (cl *client) authV6(ctx context.Context) (string, error) {
	body, _ := json.Marshal(map[string]string{"password": cl.password})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cl.base+"/api/auth", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := cl.hc.Do(req)
	if err != nil {
		return "", friendlyErr(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", errors.New("Pi-hole authentication failed — check the password in Settings")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Pi-hole auth: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Session struct {
			SID   string `json:"sid"`
			Valid bool   `json:"valid"`
		} `json:"session"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("Pi-hole auth: %v", err)
	}
	if out.Session.SID == "" {
		return "", errors.New("Pi-hole did not return a session")
	}
	if !out.Session.Valid && strings.Contains(strings.ToLower(string(raw)), `"valid":false`) {
		return "", errors.New("Pi-hole authentication failed — check the password in Settings")
	}
	return out.Session.SID, nil
}

func (cl *client) getJSON(ctx context.Context, path, sid string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cl.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if sid != "" {
		req.Header.Set("X-FCSID", sid)
		req.AddCookie(&http.Cookie{Name: "sid", Value: sid})
	}
	resp, err := cl.hc.Do(req)
	if err != nil {
		return friendlyErr(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return friendlyErr(err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("Pi-hole authentication failed — check the credentials in Settings")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Pi-hole: HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("Pi-hole returned an unexpected response")
	}
	return nil
}

func friendlyErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("Pi-hole request timed out")
	}
	if errors.Is(err, context.Canceled) {
		return errors.New("Pi-hole request cancelled")
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return errors.New("Pi-hole request timed out")
		}
		return errors.New("could not reach Pi-hole — check the URL and network")
	}
	return err
}

func parseBlockingString(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "enabled", "true", "on", "1":
		return true, true
	case "disabled", "false", "off", "0":
		return false, true
	}
	return false, false
}

func rawBool(raw json.RawMessage) (bool, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return false, false
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b, true
	}
	if b, ok := parseBlockingString(rawString(raw)); ok {
		return b, true
	}
	return false, false
}

func rawString(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	var out string
	if json.Unmarshal(raw, &out) == nil {
		return strings.TrimSpace(out)
	}
	return strings.Trim(s, `"`)
}

func extractVersion(m map[string]any) string {
	if v, ok := m["version"].(map[string]any); ok {
		if core, ok := v["core"].(map[string]any); ok {
			if local, ok := core["local"].(map[string]any); ok {
				if s, ok := local["version"].(string); ok && s != "" {
					return s
				}
			}
		}
	}
	if s, ok := m["version"].(string); ok {
		return s
	}
	return ""
}

// SetBlocking enables or disables DNS blocking on the configured Pi-hole.
func SetBlocking(ctx context.Context, cfg config.Config, enabled bool) error {
	if strings.TrimSpace(cfg.PiHole.URL) == "" {
		return errors.New("Pi-hole URL is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := time.Duration(cfg.PiHole.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cl := &client{
		base:     strings.TrimRight(strings.TrimSpace(cfg.PiHole.URL), "/"),
		token:    strings.TrimSpace(cfg.PiHole.APIToken),
		password: strings.TrimSpace(cfg.PiHole.Password),
		hc:       &http.Client{},
	}
	if cl.password != "" {
		if err := cl.setBlockingV6(ctx, enabled); err == nil {
			return nil
		} else if cl.token == "" {
			return err
		}
		return cl.setBlockingV5(ctx, enabled)
	}
	if cl.token != "" {
		return cl.setBlockingV5(ctx, enabled)
	}
	return cl.setBlockingV6(ctx, enabled)
}

func (cl *client) setBlockingV6(ctx context.Context, enabled bool) error {
	sid, err := cl.authV6(ctx)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]bool{"blocking": enabled})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cl.base+"/api/dns/blocking", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-FCSID", sid)
	req.AddCookie(&http.Cookie{Name: "sid", Value: sid})
	resp, err := cl.hc.Do(req)
	if err != nil {
		return friendlyErr(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("Pi-hole authentication failed — check the credentials in Settings")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Pi-hole blocking toggle failed: HTTP %d", resp.StatusCode)
	}
	return nil
}

func (cl *client) setBlockingV5(ctx context.Context, enabled bool) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	path := "/admin/api.php?" + action + "&auth=" + url.QueryEscape(cl.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cl.base+path, nil)
	if err != nil {
		return err
	}
	resp, err := cl.hc.Do(req)
	if err != nil {
		return friendlyErr(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("Pi-hole authentication failed — check the token in Settings")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Pi-hole blocking toggle failed: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(raw, &out) == nil && strings.Contains(strings.ToLower(out.Status), "unauthorized") {
		return errors.New("Pi-hole authentication failed — check the token in Settings")
	}
	return nil
}

// AdminURL returns the Pi-hole web admin URL for an input URL.
func AdminURL(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(raw), "/admin") {
		return raw
	}
	if u, err := url.Parse(raw); err == nil && strings.HasSuffix(strings.ToLower(strings.TrimRight(u.Path, "/")), "/admin") {
		return strings.TrimRight(u.String(), "/")
	}
	return raw + "/admin"
}
