package pihole

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TopItem is one ranked entry from Pi-hole's top-domains or top-clients lists.
type TopItem struct {
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	Count  int64  `json:"count"`
}

// QueryRecord is one recent DNS query as reported by Pi-hole.
type QueryRecord struct {
	Domain string    `json:"domain"`
	Client string    `json:"client,omitempty"`
	Type   string    `json:"type,omitempty"`
	Status string    `json:"status,omitempty"`
	Time   time.Time `json:"time,omitempty"`
}

func sortTop(items []TopItem) []TopItem {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Count == items[j].Count {
			return items[i].Name < items[j].Name
		}
		return items[i].Count > items[j].Count
	})
	return items
}

func (cl *client) collectDetailsV6(ctx context.Context, sid string, st *Status) {
	var domains struct {
		Domains []struct {
			Domain string  `json:"domain"`
			Count  flexInt `json:"count"`
		} `json:"domains"`
		TopDomains []struct {
			Domain string  `json:"domain"`
			Count  flexInt `json:"count"`
		} `json:"top_domains"`
	}
	if err := cl.getJSON(ctx, "/api/stats/top_domains?count=6", sid, &domains); err == nil {
		rows := domains.Domains
		if len(rows) == 0 {
			rows = domains.TopDomains
		}
		for _, d := range rows {
			if strings.TrimSpace(d.Domain) == "" {
				continue
			}
			st.TopDomains = append(st.TopDomains, TopItem{Name: d.Domain, Count: int64(d.Count)})
		}
		st.TopDomains = sortTop(st.TopDomains)
	}

	var clients struct {
		Clients []struct {
			Client json.RawMessage `json:"client"`
			Name   string          `json:"name"`
			Count  flexInt         `json:"count"`
		} `json:"clients"`
	}
	if err := cl.getJSON(ctx, "/api/stats/top_clients?count=6", sid, &clients); err == nil {
		for _, c := range clients.Clients {
			clientName, clientDetail := decodeV6Client(c.Client)
			if clientName == "" {
				clientName = strings.TrimSpace(c.Name)
			}
			if clientName == "" {
				continue
			}
			detail := clientDetail
			if strings.TrimSpace(c.Name) != "" && c.Name != clientName {
				detail = c.Name
			}
			st.TopClients = append(st.TopClients, TopItem{Name: clientName, Detail: detail, Count: int64(c.Count)})
		}
		st.TopClients = sortTop(st.TopClients)
	}

	var queries struct {
		Queries []struct {
			Time   flexFloat       `json:"time"`
			Type   string          `json:"type"`
			Domain string          `json:"domain"`
			Status json.RawMessage `json:"status"`
			Client json.RawMessage `json:"client"`
		} `json:"queries"`
	}
	if err := cl.getJSON(ctx, "/api/queries?length=10", sid, &queries); err == nil {
		for _, q := range queries.Queries {
			if strings.TrimSpace(q.Domain) == "" {
				continue
			}
			clientName, _ := decodeV6Client(q.Client)
			rec := QueryRecord{
				Domain: q.Domain,
				Client: clientName,
				Type:   strings.ToUpper(strings.TrimSpace(q.Type)),
				Status: queryStatusText(q.Status),
			}
			if q.Time > 0 {
				sec := float64(q.Time)
				// v6 uses seconds; tolerate millisecond timestamps too.
				if sec > 1e12 {
					sec /= 1000
				}
				rec.Time = time.Unix(int64(sec), int64((sec-float64(int64(sec)))*1e9))
			}
			st.RecentQueries = append(st.RecentQueries, rec)
			if len(st.RecentQueries) >= 10 {
				break
			}
		}
	}
}

func decodeV6Client(raw json.RawMessage) (name, detail string) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return "", ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return strings.TrimSpace(str), ""
	}
	var obj struct {
		IP   string `json:"ip"`
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		ip := strings.TrimSpace(obj.IP)
		nm := strings.TrimSpace(obj.Name)
		if nm != "" && nm != ip {
			if ip != "" {
				return nm, ip
			}
			return nm, ""
		}
		return ip, ""
	}
	var num flexFloat
	if json.Unmarshal(raw, &num) == nil && num > 0 {
		return strconv.FormatInt(int64(num), 10), ""
	}
	return "", ""
}

func queryStatusText(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return normalizeQueryStatus(str)
	}
	var num flexInt
	if json.Unmarshal(raw, &num) == nil {
		// Legacy v5 numeric reply codes: 1 = blocked (grabbed), 2 = forwarded,
		// 3 = cache, 4 = regex, 5 = external block, 0/other = unknown.
		switch int64(num) {
		case 1:
			return "BLOCKED"
		case 2:
			return "FORWARDED"
		case 3:
			return "CACHE"
		case 4:
			return "REGEX"
		case 5:
			return "EXTERNAL"
		}
	}
	return strings.ToUpper(s)
}

func normalizeQueryStatus(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	switch s {
	case "GRAVITY", "DENYLIST", "REGEX", "BLOCKED":
		return "BLOCKED"
	case "CACHE", "CACHED":
		return "CACHE"
	case "FORWARDED":
		return "FORWARDED"
	}
	return s
}

func (cl *client) collectDetailsV5(ctx context.Context, st *Status) {
	auth := url.QueryEscape(cl.token)
	var top struct {
		TopQueries map[string]flexInt `json:"top_queries"`
		TopAds     map[string]flexInt `json:"top_ads"`
	}
	if err := cl.getJSON(ctx, "/admin/api.php?topItems=6&auth="+auth, "", &top); err == nil {
		for name, count := range top.TopQueries {
			if strings.TrimSpace(name) == "" {
				continue
			}
			st.TopDomains = append(st.TopDomains, TopItem{Name: name, Count: int64(count)})
		}
		st.TopDomains = sortTop(st.TopDomains)
	}
	var clients struct {
		TopSources map[string]flexInt `json:"top_sources"`
	}
	if err := cl.getJSON(ctx, "/admin/api.php?topClients=6&auth="+auth, "", &clients); err == nil {
		for key, count := range clients.TopSources {
			if strings.TrimSpace(key) == "" {
				continue
			}
			name, detail := key, ""
			if i := strings.LastIndex(key, "|"); i >= 0 {
				ip, alias := strings.TrimSpace(key[:i]), strings.TrimSpace(key[i+1:])
				if alias != "" {
					name, detail = alias, ip
				} else {
					name = ip
				}
			}
			st.TopClients = append(st.TopClients, TopItem{Name: name, Detail: detail, Count: int64(count)})
		}
		st.TopClients = sortTop(st.TopClients)
	}
	var logResp struct {
		Data [][]json.RawMessage `json:"data"`
	}
	if err := cl.getJSON(ctx, "/admin/api.php?getQueryLog=10&auth="+auth, "", &logResp); err == nil {
		for _, row := range logResp.Data {
			if len(row) < 4 {
				continue
			}
			rec := QueryRecord{}
			var ts flexFloat
			if json.Unmarshal(row[0], &ts) == nil && ts > 0 {
				sec := float64(ts)
				if sec > 1e12 {
					sec /= 1000
				}
				rec.Time = time.Unix(int64(sec), 0)
			}
			rec.Type = strings.TrimSpace(rawString(row[1]))
			rec.Domain = strings.TrimSpace(rawString(row[2]))
			rec.Client = strings.TrimSpace(rawString(row[3]))
			if len(row) >= 5 {
				rec.Status = queryStatusText(row[4])
			}
			if rec.Domain == "" {
				continue
			}
			st.RecentQueries = append(st.RecentQueries, rec)
			if len(st.RecentQueries) >= 10 {
				break
			}
		}
	}
}
