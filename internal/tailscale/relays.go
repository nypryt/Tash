package tailscale

import "strings"

// builtinDerp is a best-effort offline table of Tailscale DERP relay cities.
// `tailscale debug derp-map` supplies authoritative coordinates when available;
// this table keeps the map useful when the debug command is unavailable.
func builtinDerp() map[string]derpRegion {
	list := []derpRegion{
		{"nyc", "New York", 40.71, -74.01},
		{"iad", "Washington, D.C.", 38.91, -77.04},
		{"bos", "Boston", 42.36, -71.06},
		{"chi", "Chicago", 41.88, -87.63},
		{"ord", "Chicago", 41.88, -87.63},
		{"dal", "Dallas", 32.78, -96.80},
		{"dfw", "Dallas", 32.78, -96.80},
		{"den", "Denver", 39.74, -104.99},
		{"phx", "Phoenix", 33.45, -112.07},
		{"sea", "Seattle", 47.61, -122.33},
		{"sjc", "San Jose", 37.34, -121.89},
		{"lax", "Los Angeles", 34.05, -118.24},
		{"mia", "Miami", 25.76, -80.19},
		{"atl", "Atlanta", 33.75, -84.39},
		{"yyz", "Toronto", 43.65, -79.38},
		{"yvr", "Vancouver", 49.28, -123.12},
		{"yyc", "Calgary", 51.05, -114.07},
		{"mex", "Mexico City", 19.43, -99.13},
		{"sao", "São Paulo", -23.55, -46.63},
		{"gru", "São Paulo", -23.55, -46.63},
		{"scl", "Santiago", -33.45, -70.67},
		{"lim", "Lima", -12.05, -77.04},
		{"bog", "Bogotá", 4.71, -74.07},
		{"fra", "Frankfurt", 50.11, 8.68},
		{"dus", "Düsseldorf", 51.23, 6.78},
		{"ber", "Berlin", 52.52, 13.40},
		{"ams", "Amsterdam", 52.37, 4.90},
		{"lhr", "London", 51.51, -0.13},
		{"par", "Paris", 48.86, 2.35},
		{"mad", "Madrid", 40.42, -3.70},
		{"lis", "Lisbon", 38.72, -9.14},
		{"sto", "Stockholm", 59.33, 18.07},
		{"hel", "Helsinki", 60.17, 24.94},
		{"waw", "Warsaw", 52.23, 21.01},
		{"prg", "Prague", 50.08, 14.44},
		{"vie", "Vienna", 48.21, 16.37},
		{"mil", "Milan", 45.46, 9.19},
		{"zrh", "Zürich", 47.38, 8.54},
		{"ist", "Istanbul", 41.01, 28.98},
		{"tlv", "Tel Aviv", 32.09, 34.78},
		{"dxb", "Dubai", 25.20, 55.27},
		{"bom", "Mumbai", 19.08, 72.88},
		{"blr", "Bengaluru", 12.97, 77.59},
		{"sin", "Singapore", 1.35, 103.82},
		{"hkg", "Hong Kong", 22.32, 114.17},
		{"tpe", "Taipei", 25.03, 121.57},
		{"tok", "Tokyo", 35.68, 139.69},
		{"nrt", "Tokyo", 35.68, 139.69},
		{"osa", "Osaka", 34.69, 135.50},
		{"kix", "Osaka", 34.69, 135.50},
		{"sel", "Seoul", 37.57, 126.98},
		{"syd", "Sydney", -33.87, 151.21},
		{"mel", "Melbourne", -37.81, 144.96},
		{"akl", "Auckland", -36.85, 174.76},
		{"jnb", "Johannesburg", -26.20, 28.05},
		{"cpt", "Cape Town", -33.92, 18.42},
		{"nbo", "Nairobi", -1.29, 36.82},
		{"dkr", "Dakar", 14.72, -17.47},
		{"los", "Lagos", 6.52, 3.38},
	}
	out := make(map[string]derpRegion, len(list))
	for _, r := range list {
		r.Code = strings.ToLower(r.Code)
		out[r.Code] = r
	}
	return out
}
