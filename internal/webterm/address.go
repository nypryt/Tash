// Package webterm implements Tash's optional browser terminal: an HTTP server
// with an xterm.js page and a token-authenticated WebSocket-to-PTY bridge.
package webterm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/tailscale"
)

// Options configures a web terminal server. The zero value binds to the
// machine's Tailscale IPv4 address on config.DefaultWebTermPort and fails
// closed when Tailscale is unavailable.
type Options struct {
	// Addr is an optional host or host:port override. A bare host inherits
	// Port; a host:port value overrides Port. An empty host (":9090") still
	// uses the default Tailscale (or loopback fallback) host selection.
	Addr string
	Port int

	// LoopbackOnly forces the listener onto 127.0.0.1. It cannot be combined
	// with an explicit non-loopback Addr.
	LoopbackOnly bool
	// AllowNonTailscale permits binding a non-loopback address other than the
	// machine's Tailscale IPv4 address. Without it, non-Tailscale hosts are
	// rejected and the default fallback is loopback only, never 0.0.0.0.
	AllowNonTailscale bool

	// MaxSessions caps concurrent WebSocket terminal sessions. Default 4.
	MaxSessions int

	// Token overrides the per-start random token. It exists for tests; normal
	// callers leave it empty.
	Token string
	// NewSession overrides PTY creation. It exists for tests.
	NewSession func(cols, rows int) (Session, error)
	// ResolveTailscaleIP overrides Tailscale IPv4 discovery. It exists for tests.
	ResolveTailscaleIP func(context.Context) string
}

// ListenTarget is the concrete address selected for the HTTP listener.
type ListenTarget struct {
	Host      string
	Port      int
	Addr      string
	Loopback  bool
	Tailscale bool
}

func resolveTailscaleIP(ctx context.Context, opts Options) string {
	if opts.ResolveTailscaleIP != nil {
		return opts.ResolveTailscaleIP(ctx)
	}
	return tailscale.IP4(ctx)
}

// ResolveListenTarget chooses the bind address. The rules are deliberately
// fail-closed:
//   - loopback-only always binds 127.0.0.1;
//   - an explicit loopback host is allowed;
//   - an explicit non-loopback host must either match this machine's Tailscale
//     IPv4 address or be permitted with AllowNonTailscale;
//   - with no explicit host, the Tailscale IPv4 address is required. When it is
//     unavailable, AllowNonTailscale falls back to 127.0.0.1, never a public or
//     LAN wildcard interface.
func ResolveListenTarget(ctx context.Context, opts Options) (ListenTarget, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	port := opts.Port
	if port == 0 {
		port = config.DefaultWebTermPort
	}
	if port < 0 || port > 65535 {
		return ListenTarget{}, fmt.Errorf("invalid webterm port %d", port)
	}

	host := ""
	explicitHost := false
	addr := strings.TrimSpace(opts.Addr)
	if addr != "" {
		h, p, hasPort, err := splitHostPortLoose(addr)
		if err != nil {
			return ListenTarget{}, err
		}
		if hasPort {
			port = p
		}
		if h != "" {
			host = h
			explicitHost = true
		}
	}

	target := func(h string, loopback, ts bool) ListenTarget {
		return ListenTarget{
			Host:      h,
			Port:      port,
			Addr:      net.JoinHostPort(h, strconv.Itoa(port)),
			Loopback:  loopback,
			Tailscale: ts,
		}
	}

	if opts.LoopbackOnly {
		if explicitHost && !isLoopbackHost(host) {
			return ListenTarget{}, fmt.Errorf("webterm: --loopback cannot bind explicit host %q", host)
		}
		return target("127.0.0.1", true, false), nil
	}

	if explicitHost {
		if isLoopbackHost(host) {
			return target(host, true, false), nil
		}
		if isWildcardHost(host) {
			if !opts.AllowNonTailscale {
				return ListenTarget{}, fmt.Errorf("webterm: refusing to bind wildcard address %q; use --allow-non-tailscale to override", host)
			}
			return target(host, false, false), nil
		}
		if opts.AllowNonTailscale {
			return target(host, false, false), nil
		}
		tsIP := strings.TrimSpace(resolveTailscaleIP(ctx, opts))
		if tsIP != "" && sameIP(host, tsIP) {
			return target(host, false, true), nil
		}
		return ListenTarget{}, fmt.Errorf("webterm: refusing to bind non-Tailscale address %q; pass --allow-non-tailscale to override", host)
	}

	tsIP := strings.TrimSpace(resolveTailscaleIP(ctx, opts))
	if tsIP != "" {
		ip := net.ParseIP(tsIP)
		if ip == nil || ip.To4() == nil {
			return ListenTarget{}, fmt.Errorf("webterm: Tailscale returned an invalid IPv4 address %q", tsIP)
		}
		return target(ip.String(), false, true), nil
	}
	if opts.AllowNonTailscale {
		return target("127.0.0.1", true, false), nil
	}
	return ListenTarget{}, errors.New("webterm: Tailscale IPv4 address is unavailable; connect Tailscale, use --loopback, or pass --allow-non-tailscale")
}

func splitHostPortLoose(addr string) (host string, port int, hasPort bool, err error) {
	if h, p, serr := net.SplitHostPort(addr); serr == nil {
		n, perr := strconv.Atoi(p)
		if perr != nil || n < 0 || n > 65535 {
			return "", 0, false, fmt.Errorf("webterm: invalid port in address %q", addr)
		}
		return strings.Trim(h, "[]"), n, true, nil
	}
	// Bare IPv6 (possibly bracketed), bare IPv4 or hostname without a port.
	trimmed := strings.Trim(addr, "[]")
	if net.ParseIP(trimmed) != nil || !strings.Contains(addr, ":") {
		return trimmed, 0, false, nil
	}
	// Something like "host:" or "host:notaport".
	return "", 0, false, fmt.Errorf("webterm: invalid listen address %q (want host or host:port)", addr)
}

func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isWildcardHost(host string) bool {
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(host), "[]"))
	return ip != nil && ip.IsUnspecified()
}

func sameIP(a, b string) bool {
	ia := net.ParseIP(strings.Trim(strings.TrimSpace(a), "[]"))
	ib := net.ParseIP(strings.Trim(strings.TrimSpace(b), "[]"))
	if ia == nil || ib == nil {
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	return ia.Equal(ib)
}
