package tashnet

import (
	"time"

	"tash.dev/tash/internal/geo"
)

// Hello is the public, unauthenticated identity returned by /v1/hello.
// It intentionally contains no secrets.
type Hello struct {
	Protocol  int           `json:"protocol"`
	App       string        `json:"app"`
	Version   string        `json:"version"`
	AgentID   string        `json:"agent_id"`
	NetworkID string        `json:"network_id"`
	Name      string        `json:"name"`
	Hostname  string        `json:"hostname"`
	OS        string        `json:"os"`
	Arch      string        `json:"arch"`
	Port      int           `json:"port"`
	Location  *geo.Location `json:"location,omitempty"`
	// SSH reports whether this agent accepts authenticated remote commands.
	SSH  bool      `json:"ssh,omitempty"`
	Time time.Time `json:"time"`
}

// Stats is the authenticated response from /v1/stats.
type Stats struct {
	Hello
	Uptime     uint64  `json:"uptime"`
	CPUPercent float64 `json:"cpu_percent"`
	MemPercent float64 `json:"mem_percent"`
	MemUsed    uint64  `json:"mem_used"`
	MemTotal   uint64  `json:"mem_total"`
}

// Message is a short note delivered to a peer's inbox feed.
type Message struct {
	ID     string    `json:"id"`
	From   string    `json:"from"`
	FromID string    `json:"from_id,omitempty"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
}

// SendMessageRequest is the body of POST /v1/msg.
type SendMessageRequest struct {
	From   string `json:"from"`
	FromID string `json:"from_id,omitempty"`
	Text   string `json:"text"`
}

// FileResponse is returned by PUT /v1/files/{name}.
type FileResponse struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// PingResponse is returned by GET /v1/ping.
type PingResponse struct {
	Time time.Time `json:"time"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

// Peer is a Tailscale device that answered as a Tash agent.
type Peer struct {
	Host        string        `json:"host"`
	DNS         string        `json:"dns,omitempty"`
	IP          string        `json:"ip"`
	Port        int           `json:"port"`
	OS          string        `json:"os,omitempty"`
	Version     string        `json:"version,omitempty"`
	Name        string        `json:"name,omitempty"`
	AgentID     string        `json:"agent_id,omitempty"`
	NetworkID   string        `json:"network_id,omitempty"`
	SameNetwork bool          `json:"same_network"`
	LatencyMS   int64         `json:"latency_ms"`
	Location    *geo.Location `json:"location,omitempty"`
	SSH         bool          `json:"ssh,omitempty"`
}

// SSHRequest is the body of POST /v1/ssh. Command is run through the host
// shell on the peer when that peer has explicitly enabled SSH access.
type SSHRequest struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

// SSHResponse is returned by POST /v1/ssh.
type SSHResponse struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
	Duration int64  `json:"duration_ms"`
}

// Status is Tashnet's contribution to the dashboard snapshot.
type Status struct {
	KeySet       bool      `json:"key_set"`
	NetworkID    string    `json:"network_id,omitempty"`
	AgentRunning bool      `json:"agent_running"`
	AgentAddr    string    `json:"agent_addr,omitempty"`
	Port         int       `json:"port"`
	Peers        []Peer    `json:"peers,omitempty"`
	Messages     []Message `json:"messages,omitempty"`
	Err          string    `json:"err,omitempty"`
}

func (s Status) SameNetworkPeers() int {
	n := 0
	for _, p := range s.Peers {
		if p.SameNetwork {
			n++
		}
	}
	return n
}
