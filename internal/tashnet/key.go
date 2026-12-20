// Package tashnet implements Tash's peer layer on top of Tailscale:
// encrypted transport (WireGuard via Tailscale), a tiny authenticated agent
// API, peer discovery, messages and file drops.
package tashnet

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	KeyPrefix   = "tsk_"
	KeyBytes    = 32
	DefaultPort = 47821
	Protocol    = 1
	AppID       = "tash"
)

// NewKey generates a fresh Tashnet network key. Share it only with devices
// that should join the same Tashnet.
func NewKey() (string, error) {
	b := make([]byte, KeyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate network key: %w", err)
	}
	return KeyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// ValidateKey checks the format of a network key.
func ValidateKey(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("no network key configured")
	}
	if !strings.HasPrefix(key, KeyPrefix) {
		return fmt.Errorf("network key must start with %q", KeyPrefix)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(key, KeyPrefix))
	if err != nil || len(raw) != KeyBytes {
		return errors.New("network key is malformed (expected 32 random bytes)")
	}
	return nil
}

// NetworkID is the public identifier of a network. It is derived from the key
// but cannot be used to recover it.
func NetworkID(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("tashnet-network-v1|" + key))
	return "tn-" + hex.EncodeToString(sum[:6])
}

// AuthToken derives the bearer token used between agents on the same network.
func AuthToken(key string) string {
	sum := sha256.Sum256([]byte("tashnet-auth-v1|" + key))
	return hex.EncodeToString(sum[:])
}

// NewMessageID returns a short random identifier for a message.
func NewMessageID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "msg"
	}
	return hex.EncodeToString(b)
}
