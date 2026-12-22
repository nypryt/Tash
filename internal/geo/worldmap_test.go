package geo

import (
	"math"
	"testing"
)

func TestSpansKeepAspectRatio(t *testing.T) {
	cases := []struct {
		w, h   int
		aspect float64
	}{
		{100, 25, 2},
		{60, 30, 2},
		{120, 20, 2},
		{40, 40, 2},
		{80, 24, 2},
	}
	for _, tc := range cases {
		lon, lat := (View{Zoom: 1}).Spans(tc.w, tc.h, tc.aspect)
		if lon > 360+1e-9 || lat > 180+1e-9 {
			t.Errorf("%dx%d: spans %.2f×%.2f exceed the world", tc.w, tc.h, lon, lat)
		}
		// A degree of longitude must occupy the same physical distance as a
		// degree of latitude: (w/lon) columns == (h/lat)*aspect rows.
		px := float64(tc.w) / lon
		py := float64(tc.h) / lat * tc.aspect
		if math.Abs(px-py) > 1e-6 {
			t.Errorf("%dx%d aspect %v: horizontal %.3f vs vertical %.3f cells/degree", tc.w, tc.h, tc.aspect, px, py)
		}
	}
}

func TestSpansZoomScalesBothAxes(t *testing.T) {
	baseLon, baseLat := (View{Zoom: 1}).Spans(80, 24, 2)
	zLon, zLat := (View{Zoom: 2}).Spans(80, 24, 2)
	if math.Abs(zLon-baseLon/2) > 1e-9 || math.Abs(zLat-baseLat/2) > 1e-9 {
		t.Errorf("zoom 2 spans = %.2f×%.2f, want %.2f×%.2f", zLon, zLat, baseLon/2, baseLat/2)
	}
}

func TestProjectMatchesSpans(t *testing.T) {
	v := View{CenterLat: 0, CenterLon: 0, Zoom: 1}
	w, h := 80, 24
	lon, lat := v.Spans(w, h, 2)
	x0, y0, ok := ProjectAspect(v, w, h, 2, 0, 0)
	if !ok {
		t.Fatal("center not projected")
	}
	// Equal degree offsets on each axis must map to equal physical distances:
	// dx columns == dy rows * aspect.
	const d = 30.0
	x1, _, ok := ProjectAspect(v, w, h, 2, 0, d)
	if !ok {
		t.Fatalf("lon offset not projected (lonSpan=%v)", lon)
	}
	_, y2, ok := ProjectAspect(v, w, h, 2, d, 0)
	if !ok {
		t.Fatalf("lat offset not projected (latSpan=%v)", lat)
	}
	dx := math.Abs(float64(x1 - x0))
	dyPhys := math.Abs(float64(y2-y0)) * 2
	if dx == 0 || math.Abs(dx-dyPhys) > 1.01 {
		t.Errorf("lon delta %.2f cells vs lat delta %.2f cells — map is distorted", dx, dyPhys)
	}
}

func TestFitAspectContainsMarkers(t *testing.T) {
	markers := []Marker{
		{Lat: 51.51, Lon: -0.13, Glyph: 'X'},
		{Lat: 35.68, Lon: 139.69, Glyph: 'X'},
		{Lat: 40.71, Lon: -74.01, Glyph: 'X'},
	}
	for _, sz := range [][2]int{{80, 24}, {50, 30}, {120, 20}} {
		v := FitAspect(markers, sz[0], sz[1], 2)
		// On tall grids the widest undistorted zoom-1 window is narrower than
		// 360° of longitude, so wide marker sets may not all fit. Whenever the
		// view zooms in past the whole visible window, every marker must be
		// inside it.
		if v.Zoom <= 1 {
			continue
		}
		for _, m := range markers {
			if _, _, ok := ProjectAspect(v, sz[0], sz[1], 2, m.Lat, m.Lon); !ok {
				t.Errorf("%dx%d: marker %.2f,%.2f outside fitted view %+v", sz[0], sz[1], m.Lat, m.Lon, v)
			}
		}
	}
}

func TestRenderWorldHasLandAndOcean(t *testing.T) {
	grid := Render(RenderOpts{
		Width: 80, Height: 24, View: View{CenterLat: 15, CenterLon: 0, Zoom: 1},
		FontAspect: 2, LandRune: '#', OceanRune: '.',
	})
	if len(grid) != 24 || len(grid[0]) != 80 {
		t.Fatalf("grid is %dx%d, want 80x24", len(grid[0]), len(grid))
	}
	land, ocean := 0, 0
	for _, row := range grid {
		for _, c := range row {
			switch c.Kind {
			case CellLand:
				land++
			case CellOcean:
				ocean++
			}
		}
	}
	if land == 0 || ocean == 0 {
		t.Fatalf("expected both land (%d) and ocean (%d) cells", land, ocean)
	}
	if land < 100 || land > 80*24*85/100 {
		t.Errorf("land coverage looks wrong: %d of %d cells", land, 80*24)
	}
}
