package config

import (
	"testing"

	"tash.dev/tash/internal/geo"
)

func TestValidateNormalizesLocations(t *testing.T) {
	c := Default()
	c.Locations = map[string]geo.Location{
		"Atlas":                {Lat: 51.5074, Lon: -0.1278, City: "London"},
		"kite.example.ts.net.": {Lat: 35.6762, Lon: 139.6503, City: "Tokyo"},
		"zero":                 {},
		"bad":                  {Lat: 200, Lon: 10},
		"  spaced.example.  ":  {Lat: -33.8688, Lon: 151.2093, City: "Sydney"},
		"":                     {Lat: 1, Lon: 2},
	}
	c.Validate()

	if _, ok := c.Locations["zero"]; ok {
		t.Error("zero location should be dropped")
	}
	if _, ok := c.Locations["bad"]; ok {
		t.Error("invalid location should be dropped")
	}
	if _, ok := c.Locations[""]; ok {
		t.Error("empty key should be dropped")
	}
	if len(c.Locations) != 3 {
		t.Fatalf("expected 3 normalized locations, got %d: %#v", len(c.Locations), c.Locations)
	}
	if loc, ok := c.FindLocation("ATLAS"); !ok || loc.City != "London" {
		t.Errorf("expected case-insensitive lookup for atlas, got %#v ok=%v", loc, ok)
	}
	if loc, ok := c.FindLocation("KITE.EXAMPLE.TS.NET."); !ok || loc.City != "Tokyo" {
		t.Errorf("expected trailing-dot lookup for kite, got %#v ok=%v", loc, ok)
	}
	if loc, ok := c.FindLocation("spaced.example"); !ok || loc.City != "Sydney" {
		t.Errorf("expected trimmed lookup for spaced, got %#v ok=%v", loc, ok)
	}
}

func TestValidateClampsAndRepairs(t *testing.T) {
	c := Config{
		Version:        0,
		Theme:          "neon",
		RefreshSeconds: 1,
		Deck:           Deck{Order: []string{"docker", "docker", "bogus", "system"}},
		Network:        Network{ProbeTimeoutMS: 1, DiscoveryTTLSeconds: 9999, PingTimeoutSeconds: 1},
		Tashnet:        Tashnet{Port: 80},
		Plugins:        Plugins{TimeoutSeconds: 999},
	}
	c.Validate()

	if c.Version != SchemaVersion {
		t.Errorf("version = %d, want %d", c.Version, SchemaVersion)
	}
	if c.Theme != "aurora" {
		t.Errorf("theme = %q, want aurora", c.Theme)
	}
	if c.RefreshSeconds != 2 {
		t.Errorf("refresh = %d, want 2", c.RefreshSeconds)
	}
	if c.Network.ProbeTimeoutMS != 200 || c.Network.DiscoveryTTLSeconds != 600 || c.Network.PingTimeoutSeconds != 2 {
		t.Errorf("network clamps wrong: %+v", c.Network)
	}
	if c.Tashnet.Port != 1024 {
		t.Errorf("tashnet port = %d, want 1024", c.Tashnet.Port)
	}
	if c.Plugins.TimeoutSeconds != 120 {
		t.Errorf("plugins timeout = %d, want 120", c.Plugins.TimeoutSeconds)
	}
	if c.Tashnet.AgentID == "" {
		t.Error("agent id should be generated")
	}
	if c.Tashnet.Name == "" {
		t.Error("device name should fall back to hostname")
	}
	if len(c.Deck.Order) != len(deckCards) {
		t.Fatalf("deck order = %v, want all %d cards", c.Deck.Order, len(deckCards))
	}
	if c.Deck.Order[0] != "docker" || c.Deck.Order[1] != "system" {
		t.Errorf("deck order should keep valid entries first: %v", c.Deck.Order)
	}
}
