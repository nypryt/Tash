package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/webterm"
)

func cmdWebTerm(args []string) int {
	fs := flag.NewFlagSet("tash webterm", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash webterm [flags]")
		fmt.Fprintln(os.Stderr, "\nServes a browser terminal (xterm.js) over this machine's Tailscale IPv4")
		fmt.Fprintln(os.Stderr, "address on port 9090, or a port/address from config or flags. The page")
		fmt.Fprintln(os.Stderr, "uses keyboard and touch controls (Ctrl, Alt, Esc, Tab, arrows, paste).")
		fmt.Fprintln(os.Stderr, "\nFlags:")
		fmt.Fprintln(os.Stderr, "  --addr HOST[:PORT]      bind address or host (default: Tailscale IPv4, config web_term.addr)")
		fmt.Fprintln(os.Stderr, "  --port N                TCP port (default: config web_term.port, 9090)")
		fmt.Fprintln(os.Stderr, "  --loopback              bind 127.0.0.1 only (this machine)")
		fmt.Fprintln(os.Stderr, "  --allow-non-tailscale   allow binding a non-Tailscale address (falls back to 127.0.0.1)")
		fmt.Fprintln(os.Stderr, "  --no-open               do not open the URL in the local browser")
		fmt.Fprintln(os.Stderr, "  --config PATH           config file to read")
		fmt.Fprintln(os.Stderr, "\nThe printed URL contains a one-time random token. Anyone with the URL can")
		fmt.Fprintln(os.Stderr, "open a shell, so share it only over a trusted channel.")
	}
	addr := fs.String("addr", "", "bind host or host:port")
	port := fs.Int("port", 0, "TCP port (0 uses config or 9090)")
	loopback := fs.Bool("loopback", false, "bind loopback 127.0.0.1 only")
	allowNonTS := fs.Bool("allow-non-tailscale", false, "allow non-Tailscale bind addresses or loopback fallback")
	noOpen := fs.Bool("no-open", false, "do not open the browser automatically")
	cfgPath := fs.String("config", "", "config file to read")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "tash webterm: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tash webterm:", err)
		return 1
	}
	setPort, setAddr := false, false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "port":
			setPort = true
		case "addr":
			setAddr = true
		}
	})
	opts := webterm.Options{
		LoopbackOnly:      *loopback,
		AllowNonTailscale: *allowNonTS,
	}
	if setAddr && strings.TrimSpace(*addr) != "" {
		opts.Addr = strings.TrimSpace(*addr)
	} else if !setAddr {
		opts.Addr = strings.TrimSpace(cfg.WebTerm.Addr)
	}
	if setPort {
		opts.Port = *port
	} else if cfg.WebTerm.Port > 0 {
		opts.Port = cfg.WebTerm.Port
	}
	if opts.Port == 0 {
		opts.Port = config.DefaultWebTermPort
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	srv, err := webterm.Start(ctx, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tash webterm:", err)
		return 1
	}
	defer srv.Close()

	fmt.Printf("Tash WebTerm is running at:\n\n  %s\n\n", srv.URL())
	fmt.Printf("Listening on %s. The URL token is required for the page and websocket; anyone with it can open a shell.\n", srv.Addr())
	if !*noOpen {
		openWebTermBrowser(srv.URL())
	}
	wait := make(chan error, 1)
	go func() { wait <- srv.Wait() }()
	select {
	case <-ctx.Done():
		_ = srv.Close()
		fmt.Println("\nWebTerm stopped.")
		return 0
	case err := <-wait:
		if err != nil {
			fmt.Fprintln(os.Stderr, "tash webterm:", err)
			return 1
		}
		return 0
	}
}

func openWebTermBrowser(url string) {
	name, args := platform.BrowserCommand(url)
	if name == "" {
		return
	}
	if err := exec.Command(name, args...).Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Could not open browser (%v); open the URL above manually.\n", err)
	}
}
