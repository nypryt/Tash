// Package geo contains Tash's offline world map and device location helpers.
// No geolocation data leaves the machine: coordinates come from Tailscale
// status, DERP relay metadata or a user override.
package geo

import (
	"fmt"
	"math"
	"strings"
)

// Location is a point on Earth with optional human labels.
type Location struct {
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Country string  `json:"country,omitempty"`
	City    string  `json:"city,omitempty"`
}

func (l Location) Valid() bool {
	if math.IsNaN(l.Lat) || math.IsNaN(l.Lon) || math.IsInf(l.Lat, 0) || math.IsInf(l.Lon, 0) {
		return false
	}
	return l.Lat >= -90 && l.Lat <= 90 && l.Lon >= -180 && l.Lon <= 180
}

func (l Location) Zero() bool { return l.Lat == 0 && l.Lon == 0 && l.Country == "" && l.City == "" }

func (l Location) String() string {
	place := strings.Trim(strings.TrimSpace(l.City)+", "+strings.TrimSpace(l.Country), ", ")
	if place != "" {
		return fmt.Sprintf("%s (%.1f, %.1f)", place, l.Lat, l.Lon)
	}
	return fmt.Sprintf("%.2f, %.2f", l.Lat, l.Lon)
}

// Short returns just the place name, or coordinates.
func (l Location) Short() string {
	place := strings.Trim(strings.TrimSpace(l.City)+", "+strings.TrimSpace(l.Country), ", ")
	if place != "" {
		return place
	}
	return fmt.Sprintf("%.1f, %.1f", l.Lat, l.Lon)
}

func NormalizeLon(lon float64) float64 {
	for lon > 180 {
		lon -= 360
	}
	for lon < -180 {
		lon += 360
	}
	return lon
}

func ClampLat(lat float64) float64 {
	if lat > 89 {
		return 89
	}
	if lat < -89 {
		return -89
	}
	return lat
}
