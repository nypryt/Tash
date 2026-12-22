package geo

import (
	"math"
	"strings"
)

// Point is a lon/lat vertex of a rough continent outline. The literals in
// buildLand are written in (longitude, latitude) order.
type Point struct {
	Lon float64
	Lat float64
}

// View describes the visible window of the equirectangular projection.
type View struct {
	CenterLat float64
	CenterLon float64
	Zoom      float64 // 1 = whole world
}

func (v View) LonSpan() float64 {
	z := v.Zoom
	if z < 1 {
		z = 1
	}
	return 360 / z
}

func (v View) LatSpan() float64 {
	z := v.Zoom
	if z < 1 {
		z = 1
	}
	return 180 / z
}

// DefaultFontAspect is the usual terminal cell height/width ratio.
const DefaultFontAspect = 2.0

func fontAspect(a float64) float64 {
	if a < 0.25 || math.IsNaN(a) || math.IsInf(a, 0) {
		return DefaultFontAspect
	}
	return a
}

// Spans returns the visible longitude and latitude spans for a grid of w×h
// cells. The spans are chosen so that a degree of longitude and a degree of
// latitude cover the same physical distance on screen (cells are fontAspect
// times taller than they are wide), which keeps continents from being
// stretched or squashed on panels of any shape.
//
// At zoom 1 the entire 360°×180° world is always visible: whichever axis has
// room to spare becomes an ocean margin, so the map is letterboxed instead of
// cropping or distorting the planet. Higher zoom levels shrink both spans by
// the same factor.
func (v View) Spans(w, h int, aspect float64) (lonSpan, latSpan float64) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	aspect = fontAspect(aspect)
	z := v.Zoom
	if z < 1 {
		z = 1
	}
	// Physical width / height of the panel. A degree of longitude must use
	// 1/ratio as many cells as a degree of latitude.
	ratio := float64(w) / (float64(h) * aspect)
	// The world itself has a 360/180 = 2:1 physical aspect. Preserve it and
	// letterbox the axis that has extra room.
	lon, lat := 360.0, 180.0
	if ratio > 2 {
		lon = lat * ratio
	} else {
		lat = lon / ratio
	}
	return lon / z, lat / z
}

// viewForGrid normalizes a view for a w×h grid: zoom is at least 1, the
// center stays clamped so the visible window never leaves the world, and a
// fully visible axis is centered at zero.
func viewForGrid(view View, w, h int, aspect float64) (lonSpan, latSpan, centerLon, centerLat float64) {
	if view.Zoom < 1 || math.IsNaN(view.Zoom) || math.IsInf(view.Zoom, 0) {
		view.Zoom = 1
	}
	lonSpan, latSpan = view.Spans(w, h, aspect)
	centerLon = NormalizeLon(view.CenterLon)
	centerLat = ClampLat(view.CenterLat)
	if lonSpan >= 360-1e-9 {
		centerLon = 0
	}
	maxLat := 90 - latSpan/2
	if maxLat < 0 {
		maxLat = 0
	}
	if maxLat > 89 {
		maxLat = 89
	}
	if centerLat > maxLat {
		centerLat = maxLat
	}
	if centerLat < -maxLat {
		centerLat = -maxLat
	}
	return lonSpan, latSpan, centerLon, centerLat
}

// CellKind tells the renderer which color to use.
type CellKind int

const (
	CellOcean CellKind = iota
	CellLand
	CellGrid
	CellMarker
	CellLabel
)

type Cell struct {
	R     rune
	Kind  CellKind
	Color string
}

type MarkerKind int

const (
	MarkerRelay MarkerKind = iota
	MarkerOffline
	MarkerOnline
	MarkerSelf
	MarkerSelected
)

type Marker struct {
	Lat   float64
	Lon   float64
	Glyph rune
	Kind  MarkerKind
	Label string
	Color string
}

type RenderOpts struct {
	Width, Height int
	View          View
	Markers       []Marker
	ShowLabels    bool
	ShowGrid      bool
	LandRune      rune
	OceanRune     rune
	GridRune      rune
	// FontAspect is the visual height of one terminal row relative to a
	// column. Most fonts are ~2.0; values below 1.2 will look squashed.
	FontAspect float64
}

// Render produces a grid of cells for the visible map.
func Render(opts RenderOpts) [][]Cell {
	w, h := opts.Width, opts.Height
	if w < 4 {
		w = 4
	}
	if h < 3 {
		h = 3
	}
	view := opts.View
	if view.Zoom < 1 {
		view.Zoom = 1
	}
	aspect := fontAspect(opts.FontAspect)
	lonSpan, latSpan, centerLon, centerLat := viewForGrid(view, w, h, aspect)

	land := opts.LandRune
	if land == 0 {
		land = '█'
	}
	ocean := opts.OceanRune
	if ocean == 0 {
		ocean = '·'
	}
	gridRune := opts.GridRune
	if gridRune == 0 {
		gridRune = '·'
	}

	grid := make([][]Cell, h)
	for y := 0; y < h; y++ {
		row := make([]Cell, w)
		lat := centerLat + latSpan/2 - (float64(y)+0.5)/float64(h)*latSpan
		for x := 0; x < w; x++ {
			rawLon := centerLon - lonSpan/2 + (float64(x)+0.5)/float64(w)*lonSpan
			inWorld := lat >= -90 && lat <= 90
			lon := rawLon
			if lonSpan > 360+1e-9 {
				// When the panel is wider than the world, the extra columns
				// are ocean margins: do not repeat continents into them.
				if rawLon < -180 || rawLon > 180 {
					inWorld = false
				}
			} else {
				lon = NormalizeLon(rawLon)
			}
			if inWorld && isLand(lat, lon) {
				row[x] = Cell{R: land, Kind: CellLand}
			} else {
				row[x] = Cell{R: ocean, Kind: CellOcean}
			}
			if opts.ShowGrid && inWorld && onGrid(lat, lon) && row[x].Kind == CellOcean {
				row[x] = Cell{R: gridRune, Kind: CellGrid}
			}
		}
		grid[y] = row
	}

	// Markers first, so labels never cover a device.
	type placed struct {
		x, y  int
		label string
		color string
	}
	var labels []placed
	for _, m := range opts.Markers {
		if !validCoord(m.Lat, m.Lon) {
			continue
		}
		x, y, ok := project(view, w, h, fontAspect(opts.FontAspect), m.Lat, m.Lon)
		if !ok {
			continue
		}
		glyph := m.Glyph
		if glyph == 0 {
			glyph = '●'
		}
		grid[y][x] = Cell{R: glyph, Kind: CellMarker, Color: m.Color}
		if opts.ShowLabels && m.Label != "" {
			labels = append(labels, placed{x: x, y: y, label: m.Label, color: m.Color})
		}
	}
	for _, l := range labels {
		text := []rune(" " + l.label)
		start := l.x + 2
		if start+len(text) > w {
			start = l.x - 1 - len(text)
		}
		if start < 0 {
			text = text[:maxInt(0, w-2)]
			start = 2
		}
		for i, r := range text {
			x := start + i
			if x < 0 || x >= w {
				continue
			}
			if grid[l.y][x].Kind == CellMarker || grid[l.y][x].Kind == CellLabel {
				continue
			}
			grid[l.y][x] = Cell{R: r, Kind: CellLabel, Color: l.color}
		}
	}
	return grid
}

// Project converts a coordinate to cell coordinates in the view using the
// default font aspect (2.0). Use ProjectAspect when the renderer uses another.
func Project(view View, w, h int, lat, lon float64) (int, int, bool) {
	return project(view, w, h, DefaultFontAspect, lat, lon)
}

// ProjectAspect converts a coordinate to cell coordinates for a grid rendered
// with the given font aspect.
func ProjectAspect(view View, w, h int, aspect, lat, lon float64) (int, int, bool) {
	return project(view, w, h, aspect, lat, lon)
}

func project(view View, w, h int, aspect float64, lat, lon float64) (int, int, bool) {
	if view.Zoom < 1 || math.IsNaN(view.Zoom) || math.IsInf(view.Zoom, 0) {
		view.Zoom = 1
	}
	lonSpan, latSpan, centerLon, centerLat := viewForGrid(view, w, h, aspect)
	dLon := NormalizeLon(lon - centerLon)
	dLat := lat - centerLat
	if math.Abs(dLon) > lonSpan/2 || math.Abs(dLat) > latSpan/2 {
		return 0, 0, false
	}
	x := int((dLon/lonSpan + 0.5) * float64(w))
	y := int((0.5 - dLat/latSpan) * float64(h))
	if x < 0 || x >= w || y < 0 || y >= h {
		return 0, 0, false
	}
	return x, y, true
}

// Fit computes a view that contains every valid marker with a little padding
// using the default font aspect (2.0).
func Fit(markers []Marker, w, h int) View {
	return FitAspect(markers, w, h, DefaultFontAspect)
}

// FitAspect is Fit for a grid rendered with the given font aspect. Zoom is
// limited by whichever screen dimension is tighter so the view stays
// undistorted.
func FitAspect(markers []Marker, w, h int, aspect float64) View {
	minLat, maxLat := 90.0, -90.0
	minLon, maxLon := 180.0, -180.0
	count := 0
	for _, m := range markers {
		if !validCoord(m.Lat, m.Lon) {
			continue
		}
		count++
		minLat = math.Min(minLat, m.Lat)
		maxLat = math.Max(maxLat, m.Lat)
		minLon = math.Min(minLon, m.Lon)
		maxLon = math.Max(maxLon, m.Lon)
	}
	if count == 0 {
		return View{CenterLat: 15, CenterLon: 0, Zoom: 1}
	}
	centerLat := (minLat + maxLat) / 2
	centerLon := (minLon + maxLon) / 2
	needLat := math.Max(maxLat-minLat, 12)
	needLon := math.Max(maxLon-minLon, 12)
	baseLon, baseLat := (View{Zoom: 1}).Spans(w, h, aspect)
	zoom := math.Min(baseLon/needLon, baseLat/needLat) * 0.78
	if zoom < 1 || math.IsNaN(zoom) || math.IsInf(zoom, 0) {
		zoom = 1
	}
	if zoom > 9 {
		zoom = 9
	}
	latSpan := baseLat / zoom
	lonSpan := baseLon / zoom
	if lonSpan >= 360-1e-9 {
		centerLon = 0
	} else {
		centerLon = NormalizeLon(centerLon)
	}
	latLimit := 90 - latSpan/2
	if latLimit < 0 {
		latLimit = 0
	}
	if latLimit > 89 {
		latLimit = 89
	}
	centerLat = math.Max(-latLimit, math.Min(latLimit, centerLat))
	return View{CenterLat: ClampLat(centerLat), CenterLon: centerLon, Zoom: zoom}
}

func validCoord(lat, lon float64) bool {
	if math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) {
		return false
	}
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

func onGrid(lat, lon float64) bool {
	const eps = 0.35
	for _, v := range []float64{-150, -120, -90, -60, -30, 0, 30, 60, 90, 120, 150, 180} {
		if math.Abs(lon-v) < eps {
			return true
		}
	}
	for _, v := range []float64{-60, -30, 0, 30, 60} {
		if math.Abs(lat-v) < eps {
			return true
		}
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type polygon struct {
	points []Point
	minLat float64
	maxLat float64
	minLon float64
	maxLon float64
}

func newPolygon(points []Point) polygon {
	p := polygon{points: points, minLat: 90, maxLat: -90, minLon: 180, maxLon: -180}
	for _, pt := range points {
		p.minLat = math.Min(p.minLat, pt.Lat)
		p.maxLat = math.Max(p.maxLat, pt.Lat)
		p.minLon = math.Min(p.minLon, pt.Lon)
		p.maxLon = math.Max(p.maxLon, pt.Lon)
	}
	return p
}

func (p polygon) contains(lat, lon float64) bool {
	if lat < p.minLat-0.5 || lat > p.maxLat+0.5 || lon < p.minLon-0.5 || lon > p.maxLon+0.5 {
		return false
	}
	inside := false
	j := len(p.points) - 1
	for i := 0; i < len(p.points); i++ {
		yi, yj := p.points[i].Lat, p.points[j].Lat
		xi, xj := p.points[i].Lon, p.points[j].Lon
		if (yi > lat) != (yj > lat) && lon < (xj-xi)*(lat-yi)/(yj-yi)+xi {
			inside = !inside
		}
		j = i
	}
	return inside
}

func isLand(lat, lon float64) bool {
	// Test the longitude and its wrapped copies so the map stays continuous
	// around the antimeridian.
	for _, shift := range []float64{0, 360, -360} {
		l := lon + shift
		for _, p := range land {
			if p.contains(lat, l) {
				return true
			}
		}
	}
	return false
}

var land = buildLand()

func buildLand() []polygon {
	raw := [][]Point{
		// North America
		{
			{-168, 65}, {-166, 68}, {-156, 71}, {-140, 70}, {-128, 70}, {-115, 69},
			{-100, 70}, {-85, 70}, {-75, 68}, {-62, 60}, {-55, 52}, {-60, 47},
			{-66, 44}, {-70, 42}, {-75, 35}, {-81, 31}, {-80, 25}, {-83, 28},
			{-88, 30}, {-94, 29}, {-97, 26}, {-105, 22}, {-110, 24}, {-114, 30},
			{-120, 34}, {-124, 40}, {-124, 48}, {-130, 54}, {-138, 59}, {-150, 60},
			{-160, 58},
		},
		// Central America
		{{-92, 16}, {-88, 17}, {-83, 10}, {-77, 8}, {-79, 9}, {-84, 13}, {-88, 15}},
		// South America
		{
			{-81, 8}, {-76, 11}, {-70, 12}, {-60, 10}, {-52, 5}, {-50, 0},
			{-44, -2}, {-35, -6}, {-38, -13}, {-40, -20}, {-48, -25}, {-53, -34},
			{-58, -38}, {-62, -40}, {-65, -45}, {-68, -52}, {-70, -55}, {-75, -52},
			{-73, -45}, {-72, -38}, {-71, -30}, {-70, -20}, {-75, -15}, {-78, -8},
			{-81, -5},
		},
		// Africa
		{
			{-17, 15}, {-16, 21}, {-12, 28}, {-6, 35}, {0, 36}, {10, 37},
			{20, 32}, {25, 32}, {32, 31}, {35, 24}, {39, 16}, {43, 12},
			{48, 12}, {51, 11}, {45, 0}, {41, -8}, {40, -15}, {35, -22},
			{32, -29}, {27, -34}, {20, -35}, {15, -30}, {12, -22}, {9, -10},
			{9, 0}, {3, 6}, {-4, 5}, {-8, 4}, {-13, 8},
		},
		// Eurasia
		{
			{-10, 36}, {-9, 43}, {-2, 48}, {1, 50}, {4, 52}, {7, 54},
			{8, 57}, {5, 60}, {7, 63}, {12, 68}, {18, 70}, {28, 71},
			{40, 68}, {55, 70}, {70, 73}, {85, 75}, {100, 76}, {115, 74},
			{130, 72}, {145, 69}, {160, 67}, {170, 62}, {175, 58}, {168, 54},
			{158, 52}, {150, 48}, {142, 45}, {136, 42}, {130, 38}, {126, 35},
			{122, 31}, {118, 25}, {112, 21}, {108, 16}, {105, 10}, {102, 5},
			{98, 7}, {95, 15}, {90, 22}, {86, 21}, {82, 16}, {80, 9},
			{77, 8}, {73, 15}, {70, 22}, {66, 25}, {60, 25}, {57, 22},
			{52, 17}, {45, 13}, {43, 12}, {40, 20}, {35, 29}, {32, 30},
			{28, 36}, {25, 40}, {20, 40}, {16, 38}, {13, 37}, {18, 42},
			{15, 45}, {12, 45}, {6, 44}, {-1, 43}, {-5, 36},
		},
		// Greenland
		{{-45, 83}, {-25, 82}, {-20, 76}, {-22, 70}, {-42, 60}, {-52, 63}, {-58, 70}, {-55, 76}},
		// United Kingdom
		{{-5, 50}, {-1, 51}, {1, 53}, {0, 56}, {-3, 58}, {-6, 57}, {-5, 53}},
		// Ireland
		{{-10, 52}, {-6, 52}, {-6, 55}, {-10, 55}},
		// Iceland
		{{-24, 64}, {-14, 64}, {-13, 66}, {-22, 67}},
		// Japan
		{{130, 31}, {132, 34}, {136, 35}, {140, 38}, {142, 41}, {145, 44}, {142, 44}, {139, 40}, {136, 37}, {132, 33}},
		// Madagascar
		{{43, -12}, {50, -15}, {48, -25}, {44, -22}},
		// Australia
		{
			{114, -22}, {122, -18}, {130, -12}, {137, -12}, {142, -11}, {146, -19},
			{153, -25}, {150, -37}, {143, -39}, {135, -35}, {129, -32}, {115, -34},
		},
		// New Zealand
		{{166, -46}, {170, -44}, {174, -41}, {178, -38}, {174, -36}, {172, -40}, {168, -44}},
		// Indonesia
		{{95, 5}, {100, 2}, {105, -6}, {115, -8}, {120, -9}, {130, -8}, {140, -4}, {138, -8}, {128, -9}, {118, -9}, {108, -4}, {100, 3}},
		// New Guinea
		{{131, -1}, {141, -3}, {147, -6}, {150, -10}, {143, -9}, {136, -8}, {131, -4}},
		// Philippines
		{{120, 18}, {124, 16}, {126, 10}, {122, 6}, {120, 12}},
		// Cuba
		{{-85, 22}, {-77, 20}, {-74, 20}, {-80, 23}},
		// Sri Lanka
		{{80, 9}, {82, 8}, {81, 6}, {80, 7}},
		// Antarctica
		{
			{-180, -70}, {-150, -72}, {-120, -73}, {-90, -72}, {-60, -68}, {-30, -70},
			{0, -72}, {30, -70}, {60, -68}, {90, -70}, {120, -72}, {150, -70},
			{180, -70}, {180, -90}, {-180, -90},
		},
	}
	out := make([]polygon, 0, len(raw))
	for _, pts := range raw {
		out = append(out, newPolygon(pts))
	}
	return out
}

// LandmassCount is exposed for tests and the About screen.
func LandmassCount() int { return len(land) }

// PlaceLabel is a small helper used by the map sidebar.
func PlaceLabel(s string, w int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= w {
		return s
	}
	r := []rune(s)
	if w <= 1 {
		return string(r[:w])
	}
	return string(r[:w-1]) + "…"
}
