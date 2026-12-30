package sysinfo

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// PortInfo describes a TCP or UDP socket listening on this machine.
type PortInfo struct {
	Port    int    `json:"port"`
	Proto   string `json:"proto"`
	Address string `json:"address,omitempty"`
	Process string `json:"process,omitempty"`
	PID     int32  `json:"pid,omitempty"`
}

// collectNetworkInfo gathers local non-loopback interface addresses and
// listening sockets. Both are best effort: permission errors or unsupported
// platforms simply return an empty slice.
func collectNetworkInfo(ctx context.Context) ([]string, []PortInfo) {
	var ips []string
	seenIP := map[string]bool{}
	addIP := func(s string) {
		s = strings.TrimSpace(strings.Trim(s, "[]"))
		if s == "" || strings.HasPrefix(s, "127.") || s == "::1" {
			return
		}
		if ip := net.ParseIP(s); ip != nil && ip.IsLoopback() {
			return
		}
		if seenIP[s] {
			return
		}
		seenIP[s] = true
		ips = append(ips, s)
	}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				var host string
				switch v := a.(type) {
				case *net.IPNet:
					host = v.IP.String()
				case *net.IPAddr:
					host = v.IP.String()
				}
				addIP(host)
			}
		}
	}

	var ports []PortInfo
	seen := map[string]bool{}
	if ctx == nil {
		ctx = context.Background()
	}
	nctx, cancel := context.WithTimeout(ctx, 900*time.Millisecond)
	defer cancel()
	for _, proto := range []string{"tcp", "udp"} {
		conns, err := gnet.ConnectionsWithContext(nctx, proto)
		if err != nil {
			continue
		}
		for _, c := range conns {
			if c.Status != "LISTEN" && proto == "udp" && c.Status != "" {
				// UDP sockets have no LISTEN state on most platforms.
				if c.Status != "NONE" {
					continue
				}
			}
			if c.Laddr.Port <= 0 {
				continue
			}
			key := proto + ":" + strconv.Itoa(int(c.Laddr.Port))
			if seen[key] {
				continue
			}
			seen[key] = true
			ports = append(ports, PortInfo{
				Port:    int(c.Laddr.Port),
				Proto:   strings.ToUpper(proto),
				Address: c.Laddr.IP,
				PID:     c.Pid,
			})
		}
	}
	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		return ports[i].Proto < ports[j].Proto
	})
	for i := range ports {
		if ports[i].PID > 0 {
			if p, err := process.NewProcess(ports[i].PID); err == nil {
				if name, err := p.Name(); err == nil {
					ports[i].Process = strings.TrimSuffix(strings.TrimSpace(name), ".exe")
				}
			}
		}
	}
	if len(ports) > 48 {
		ports = ports[:48]
	}
	sort.Strings(ips)
	return ips, ports
}
