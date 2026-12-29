package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
)

const netUsage = `Usage: tash net <command> [flags]

Tashnet is Tash's encrypted device-to-device layer: peers that share one
network key find each other over Tailscale and exchange messages, stats and
files through a small authenticated agent.

Commands:
  status [--json]              Show key state, agent state, peers and messages
  key [--new] [--show] [--json] Show the network ID, or generate a new key
  webcode                      Print your login code for the website
  websync                      Upload this dashboard to your website account
  ping <host>                  Tailscale ping a device (--tashnet pings an agent)
  stats <ip>                   Fetch CPU/memory stats from a peer agent
  message <ip> <text...>       Send a message to a peer
  file <ip> <path>             Send a file to a peer's inbox
  ssh <ip> <command...>        Run a command on a peer that allows SSH
  agent [--ip ADDR]            Run the Tashnet agent in the foreground

Run "tash net <command> --help" for command flags.
`

func cmdNet(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, netUsage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(netUsage)
		return 0
	case "status", "ls":
		return netStatus(args[1:])
	case "key", "keys":
		return netKey(args[1:])
	case "websync":
		return netWebsync(args[1:])
	case "webcode":
		return netWebcode(args[1:])
	case "ping":
		return netPing(args[1:])
	case "stats":
		return netStats(args[1:])
	case "message", "msg", "send":
		return netMessage(args[1:])
	case "file", "sendfile":
		return netFile(args[1:])
	case "ssh", "exec":
		return netSSH(args[1:])
	case "agent", "serve":
		return netAgent(args[1:])
	}
	fmt.Fprintf(os.Stderr, "tash net: unknown command %q\n\n%s", args[0], netUsage)
	return 2
}

func netFail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "tash net: "+format+"\n", a...)
	return 1
}

func requireKey(cfgPath string, create bool) (string, string, error) {
	cfg, path, err := loadConfig(cfgPath, create)
	if err != nil {
		return cfg.Tashnet.Key, path, err
	}
	if !cfg.HasTashnetKey() {
		return "", path, errors.New("no Tashnet network key configured — run `tash net key --new` or set one in Settings")
	}
	if err := tashnet.ValidateKey(cfg.Tashnet.Key); err != nil {
		return "", path, fmt.Errorf("invalid Tashnet network key: %w", err)
	}
	return cfg.Tashnet.Key, path, nil
}

func netStatus(args []string) int {
	fs := flag.NewFlagSet("tash net status", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net status [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nShow Tashnet key state, agent state, discovered peers and recent messages.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ts := tailscale.Collect(ctx, &cfg)
	st := tashnet.Collect(ctx, cfg, ts, nil)
	if *asJSON {
		return printJSON(st)
	}

	fmt.Printf("Tashnet — %s\n", netHeadline(st))
	switch {
	case !st.KeySet:
		fmt.Println("  key      not set — run `tash net key --new` to create one")
	case cfg.HasTashnetKey():
		fmt.Printf("  key      set · network %s\n", tashnet.NetworkID(cfg.Tashnet.Key))
	default:
		fmt.Printf("  key      set · network %s\n", st.NetworkID)
	}
	if st.AgentRunning {
		fmt.Printf("  agent    running on %s\n", st.AgentAddr)
	} else {
		fmt.Println("  agent    not running locally (start with `tash net agent` or inside the TUI)")
	}
	fmt.Printf("  port     %d\n", st.Port)
	if st.Err != "" {
		fmt.Printf("  note     %s\n", st.Err)
	}
	fmt.Printf("  peers    %d (%d on this network)\n", len(st.Peers), st.SameNetworkPeers())
	if len(st.Peers) > 0 {
		rows := make([][]string, 0, len(st.Peers))
		for _, p := range st.Peers {
			netState := "different network"
			if p.SameNetwork {
				netState = "same network"
			}
			name := p.Name
			if name == "" {
				name = p.Host
			}
			rows = append(rows, []string{
				name, fmt.Sprintf("%s:%d", p.IP, p.Port), netState,
				fmt.Sprintf("%d ms", p.LatencyMS), p.Version,
			})
		}
		printTable([]string{"NAME", "ADDRESS", "TRUST", "LATENCY", "VERSION"}, rows)
	}
	if len(st.Messages) > 0 {
		fmt.Printf("  messages %d (newest first)\n", len(st.Messages))
		for i := len(st.Messages) - 1; i >= 0; i-- {
			m := st.Messages[i]
			when := m.At.Format("2006-01-02 15:04")
			fmt.Printf("    %s  %-14s %s\n", when, m.From, m.Text)
		}
	}
	return 0
}

func netHeadline(st tashnet.Status) string {
	switch {
	case !st.KeySet:
		return "no network key configured"
	case st.AgentRunning && st.AgentAddr != "":
		return "agent running on " + st.AgentAddr
	case st.NetworkID != "":
		return "network " + st.NetworkID
	}
	return "not connected"
}

func netKey(args []string) int {
	fs := flag.NewFlagSet("tash net key", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net key [--new] [--show] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nWithout flags this prints the network ID (a public fingerprint) of the")
		fmt.Fprintln(os.Stderr, "configured key. --show also prints the secret key itself. --new generates")
		fmt.Fprintln(os.Stderr, "a fresh key and saves it to the config file; every other device must then")
		fmt.Fprintln(os.Stderr, "be updated with the same key before it can reconnect.")
	}
	newKey := fs.Bool("new", false, "generate a fresh key and save it")
	show := fs.Bool("show", false, "print the full secret key")
	cfgPath := fs.String("config", "", "config file to update")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, path, err := loadConfig(*cfgPath, *newKey)
	if err != nil {
		return netFail("%v", err)
	}
	generated := false
	if *newKey {
		k, gerr := tashnet.NewKey()
		if gerr != nil {
			return netFail("%v", gerr)
		}
		cfg.Tashnet.Key = k
		if serr := saveConfig(path, cfg); serr != nil {
			return netFail("save config: %v", serr)
		}
		generated = true
	}
	key := strings.TrimSpace(cfg.Tashnet.Key)
	if key == "" {
		if *asJSON {
			return printJSON(map[string]any{"key_set": false})
		}
		fmt.Fprintln(os.Stderr, "No Tashnet network key is configured.")
		fmt.Fprintln(os.Stderr, "Create one with:  tash net key --new")
		return 1
	}
	if verr := tashnet.ValidateKey(key); verr != nil {
		return netFail("configured key is invalid: %v", verr)
	}
	id := tashnet.NetworkID(key)
	if *asJSON {
		out := map[string]any{"key_set": true, "network_id": id, "config": path, "generated": generated}
		if *show || generated {
			out["key"] = key
		}
		return printJSON(out)
	}
	if generated {
		fmt.Println("Generated a new Tashnet network key.")
		fmt.Printf("  Network ID: %s\n", id)
		fmt.Printf("  Key:        %s\n", key)
		fmt.Printf("  Saved to:   %s\n\n", path)
		fmt.Println("Share this key only with devices you own. Every device that joins this")
		fmt.Println("Tashnet needs the same key; the previous key no longer works.")
		return 0
	}
	fmt.Printf("Network ID: %s\n", id)
	if *show {
		fmt.Printf("Key:        %s\n", key)
	} else {
		fmt.Println("Key:        hidden (use --show to print it)")
	}
	fmt.Printf("Config:     %s\n", path)
	return 0
}

func netPing(args []string) int {
	fs := flag.NewFlagSet("tash net ping", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net ping <host-or-ip> [--tashnet] [--port N] [--timeout SECONDS] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nSend a Tailscale ping to a tailnet device. With --tashnet, send an")
		fmt.Fprintln(os.Stderr, "authenticated ping to a peer's Tashnet agent instead and report its round-trip latency.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	useTashnet := fs.Bool("tashnet", false, "ping the Tashnet agent on the device instead of Tailscale")
	asJSON := fs.Bool("json", false, "emit JSON")
	timeoutSec := fs.Int("timeout", 0, "timeout in seconds (default: config ping timeout)")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash net ping: provide exactly one host or IP")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	sec := *timeoutSec
	if sec <= 0 {
		sec = cfg.Network.PingTimeoutSeconds
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(sec+2)*time.Second)
	defer cancel()
	if *useTashnet {
		key, _, err := requireKey(*cfgPath, false)
		if err != nil {
			return netFail("%v", err)
		}
		p := *port
		if p <= 0 {
			p = cfg.Tashnet.Port
		}
		lat, perr := tashnet.PingAgent(ctx, fs.Arg(0), p, key, time.Duration(sec)*time.Second)
		if perr != nil {
			return netFail("Tashnet ping %s: %v", fs.Arg(0), perr)
		}
		if *asJSON {
			return printJSON(map[string]any{"host": fs.Arg(0), "port": p, "latency_ms": float64(lat.Microseconds()) / 1000.0})
		}
		fmt.Printf("%s:%d Tashnet agent replied in %.1f ms\n", fs.Arg(0), p, float64(lat.Microseconds())/1000.0)
		return 0
	}
	out, ms, perr := tailscale.Ping(ctx, fs.Arg(0), time.Duration(sec)*time.Second)
	if perr != nil {
		return netFail("ping %s: %v", fs.Arg(0), perr)
	}
	if strings.TrimSpace(out) != "" {
		fmt.Println(strings.TrimSpace(out))
	} else {
		fmt.Printf("%s replied in %.1f ms\n", fs.Arg(0), ms)
	}
	return 0
}

func netSSH(args []string) int {
	fs := flag.NewFlagSet("tash net ssh", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net ssh <ip> <command...> [--port N] [--timeout SECONDS] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nRun a shell command on a same-network Tashnet peer that has opted in to")
		fmt.Fprintln(os.Stderr, "SSH access (Settings → Tashnet → Allow SSH from peers).")
	}
	cfgPath := fs.String("config", "", "config file to use")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	timeoutSec := fs.Int("timeout", 30, "remote command timeout in seconds")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "tash net ssh: usage: tash net ssh <ip> <command...>")
		return 2
	}
	key, _, err := requireKey(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	cfg, _, _ := loadConfig(*cfgPath, false)
	p := *port
	if p <= 0 {
		p = cfg.Tashnet.Port
	}
	command := strings.Join(fs.Args()[1:], " ")
	to := *timeoutSec
	if to <= 0 {
		to = 30
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(to+5)*time.Second)
	defer cancel()
	resp, err := tashnet.SSH(ctx, fs.Arg(0), p, key, tashnet.SSHRequest{Command: command, Timeout: to}, time.Duration(to+5)*time.Second)
	if err != nil {
		return netFail("ssh %s: %v", fs.Arg(0), err)
	}
	if *asJSON {
		_ = printJSON(resp)
	} else {
		if resp.Stdout != "" {
			fmt.Print(resp.Stdout)
			if !strings.HasSuffix(resp.Stdout, "\n") {
				fmt.Println()
			}
		}
		if resp.Stderr != "" {
			fmt.Fprint(os.Stderr, resp.Stderr)
			if !strings.HasSuffix(resp.Stderr, "\n") {
				fmt.Fprintln(os.Stderr)
			}
		}
	}
	if resp.ExitCode != 0 {
		return resp.ExitCode
	}
	return 0
}

func netStats(args []string) int {
	fs := flag.NewFlagSet("tash net stats", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net stats <ip> [--port N] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nFetch CPU, memory and uptime from a peer's Tashnet agent.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash net stats: provide the peer IP")
		return 2
	}
	key, _, err := requireKey(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	cfg, _, _ := loadConfig(*cfgPath, false)
	p := *port
	if p <= 0 {
		p = cfg.Tashnet.Port
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	st, err := tashnet.FetchStats(ctx, fs.Arg(0), p, key, 6*time.Second)
	if err != nil {
		return netFail("stats from %s: %v", fs.Arg(0), err)
	}
	if *asJSON {
		return printJSON(st)
	}
	fmt.Printf("Peer %s (%s)\n", st.Name, st.Hostname)
	fmt.Printf("  address   %s:%d\n", fs.Arg(0), st.Port)
	fmt.Printf("  network   %s\n", st.NetworkID)
	fmt.Printf("  version   Tash %s on %s/%s\n", st.Version, st.OS, st.Arch)
	fmt.Printf("  uptime    %s\n", fmtUptime(st.Uptime))
	fmt.Printf("  cpu       %.1f%%\n", st.CPUPercent)
	fmt.Printf("  memory    %.1f%% · %s / %s\n", st.MemPercent, fmtBytes(st.MemUsed), fmtBytes(st.MemTotal))
	return 0
}

func netMessage(args []string) int {
	fs := flag.NewFlagSet("tash net message", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net message <ip> <text...> [--port N] [--from NAME] [--json]")
		fmt.Fprintln(os.Stderr, "\nDeliver a short message to a peer's Tashnet inbox feed.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	from := fs.String("from", "", "sender name (default: config device name)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "tash net message: usage: tash net message <ip> <text...>")
		return 2
	}
	key, _, err := requireKey(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	cfg, _, _ := loadConfig(*cfgPath, false)
	p := *port
	if p <= 0 {
		p = cfg.Tashnet.Port
	}
	sender := strings.TrimSpace(*from)
	if sender == "" {
		sender = cfg.Tashnet.Name
	}
	text := strings.Join(fs.Args()[1:], " ")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	msg, err := tashnet.SendMessage(ctx, fs.Arg(0), p, key, tashnet.SendMessageRequest{
		From: sender, FromID: cfg.Tashnet.AgentID, Text: text,
	}, 8*time.Second)
	if err != nil {
		return netFail("send message: %v", err)
	}
	if *asJSON {
		return printJSON(msg)
	}
	fmt.Printf("Delivered to %s:%d · id %s\n", fs.Arg(0), p, msg.ID)
	return 0
}

func netFile(args []string) int {
	fs := flag.NewFlagSet("tash net file", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net file <ip> <local-path> [--port N] [--json]")
		fmt.Fprintln(os.Stderr, "\nSend a local file into a peer's Tashnet inbox.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(os.Stderr, "tash net file: usage: tash net file <ip> <local-path>")
		return 2
	}
	key, _, err := requireKey(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	cfg, _, _ := loadConfig(*cfgPath, false)
	p := *port
	if p <= 0 {
		p = cfg.Tashnet.Port
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	res, err := tashnet.SendFile(ctx, fs.Arg(0), p, key, fs.Arg(1), 800*time.Millisecond)
	if err != nil {
		return netFail("send file: %v", err)
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("Sent %s (%s) to %s:%d\n", res.Name, fmtBytes(uint64(maxInt64(res.Bytes, 0))), fs.Arg(0), p)
	return 0
}

func netAgent(args []string) int {
	fs := flag.NewFlagSet("tash net agent", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net agent [--ip ADDR] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nRun the Tashnet agent in the foreground until Ctrl+C. It listens on")
		fmt.Fprintln(os.Stderr, "your Tailscale IP (or --ip) on the configured port and serves the")
		fmt.Fprintln(os.Stderr, "hello, stats, message and file endpoints to peers sharing your key.")
		fmt.Fprintln(os.Stderr, "\nThe dashboard starts and stops this agent automatically while it is open;")
		fmt.Fprintln(os.Stderr, "use this command when you want Tashnet on without the TUI.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	bindIP := fs.String("ip", "", "IP address to listen on (default: this device's Tailscale IPv4)")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	_, _, err := requireKey(*cfgPath, true)
	if err != nil {
		return netFail("%v", err)
	}
	cfg, _, _ := loadConfig(*cfgPath, true)
	ip := strings.TrimSpace(*bindIP)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if ip == "" {
		ipCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ip = tailscale.IP4(ipCtx)
		cancel()
		if ip == "" {
			return netFail("could not determine this device's Tailscale IP — is Tailscale connected? (or pass --ip)")
		}
	}
	ctrl := tashnet.NewController()
	if err := ctrl.Start(ctx, cfg, ip); err != nil {
		return netFail("start agent: %v", err)
	}
	fmt.Printf("Tashnet agent listening on %s\n", ctrl.Addr())
	fmt.Printf("Network ID: %s\n", tashnet.NetworkID(cfg.Tashnet.Key))
	fmt.Printf("Device:     %s\n", cfg.Tashnet.Name)
	fmt.Println("Press Ctrl+C to stop.")
	<-ctx.Done()
	stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := ctrl.Stop(stopCtx); err != nil {
		return netFail("stop agent: %v", err)
	}
	fmt.Println("Tashnet agent stopped.")
	return 0
}

func fmtBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for v := n / unit; v >= unit && exp < 5; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func fmtUptime(sec uint64) string {
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh %dm", d, h, m)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	default:
		return fmt.Sprintf("%dm %ds", m, sec%60)
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
