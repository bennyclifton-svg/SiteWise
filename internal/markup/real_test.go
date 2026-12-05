package markup

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestRealSheets measures the copy on real drawings, which are never
// committed. Name them in SITEWISE_MARKUP_SHEETS (paths separated by ";");
// SITEWISE_MARKUP_OUT, if set, receives each copy and a picture of its
// first marked page to look at. Budget (plan section 4, comments_copy): one
// A1 sheet with 20 marks, p50 500 ms and p90 1 s; the copy no more than
// about 200 KB larger than the original.
func TestRealSheets(t *testing.T) {
	list := os.Getenv("SITEWISE_MARKUP_SHEETS")
	if list == "" {
		t.Skip("SITEWISE_MARKUP_SHEETS names no local drawings")
	}
	outDir := os.Getenv("SITEWISE_MARKUP_OUT")
	for _, path := range strings.Split(list, ";") {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			info := pdfPages(t, original)
			page := len(info) // the last sheet of a pack, to cover a page past the first
			if page > 3 {
				page = 3
			}
			marks := twentyMarks(t, page, info[page-1].w, info[page-1].h)
			// A first build warms the instance as filing's Warm does.
			if _, err := Build(context.Background(), original, marks, false); err != nil {
				t.Fatal(err)
			}
			var times []time.Duration
			var out []byte
			for i := 0; i < 15; i++ {
				start := time.Now()
				out, err = Build(context.Background(), original, marks, false)
				times = append(times, time.Since(start))
				if err != nil {
					t.Fatal(err)
				}
			}
			only, err := Build(context.Background(), original, marks, true)
			if err != nil {
				t.Fatal(err)
			}
			sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
			p50, p90 := times[len(times)/2], times[int(math.Ceil(0.9*float64(len(times))))-1]
			grew := len(out) - len(original)
			t.Logf("%d pages, page %d %.0fx%.0f pt: original %d KB, copy %d KB (%+d KB), marked page only %d KB; p50 %v p90 %v",
				len(info), page, info[page-1].w, info[page-1].h, len(original)>>10, len(out)>>10, grew>>10, len(only)>>10,
				p50.Round(time.Millisecond), p90.Round(time.Millisecond))
			if grew > 220<<10 {
				t.Errorf("the copy grew by %d KB", grew>>10)
			}
			if p50 > 500*time.Millisecond || p90 > time.Second {
				t.Errorf("p50 %v p90 %v, budget 500 ms / 1 s", p50, p90)
			}
			if len(runs(t, out).Runs) <= len(runs(t, original).Runs) {
				t.Error("the copy has no more text than the original")
			}
			// The fallbacks, for the record: they have no budget of their own.
			for _, e := range []engine{engineTemplate, engineFlatten} {
				start := time.Now()
				fb, err := build(context.Background(), original, marks, true, options{force: e})
				if err != nil {
					t.Errorf("engine %d: %v", e, err)
					continue
				}
				t.Logf("fallback engine %d, marked page only: %d KB in %v", e, len(fb)>>10, time.Since(start).Round(time.Millisecond))
				if outDir != "" && e == engineFlatten {
					name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
					if len(name) > 16 {
						name = name[:16]
					}
					full := render(t, fb, 0, 150)
					k := 150.0 / 72
					x, y := int(info[page-1].w*0.03*k), int(info[page-1].h*0.04*k)
					savePNG(t, full.SubImage(image.Rect(x, y, x+1100, y+700)), filepath.Join(outDir, name+"-flat-detail.png"))
				}
			}
			if outDir != "" {
				name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
				if len(name) > 16 {
					name = name[:16]
				}
				if err := os.WriteFile(filepath.Join(outDir, name+"-copy.pdf"), out, 0o644); err != nil {
					t.Fatal(err)
				}
				dpi := 72
				if info[page-1].w > 1800 || info[page-1].h > 1800 {
					dpi = 48
				}
				savePNG(t, render(t, out, page-1, dpi), filepath.Join(outDir, name+"-page.png"))
				// The first comment and its arrow, close up.
				full := render(t, out, page-1, 150)
				k := 150.0 / 72
				x, y := int(info[page-1].w*0.03*k), int(info[page-1].h*0.04*k)
				savePNG(t, full.SubImage(image.Rect(x, y, x+1100, y+700)), filepath.Join(outDir, name+"-detail.png"))
			}
		})
	}
}

// twentyMarks is a PM's review of one sheet: twelve comments (three with
// the characters drawings use), and two of each shape.
func twentyMarks(t *testing.T, page int, w, h float64) []Mark {
	size := math.Max(8, math.Min(13/0.5, w/40)) // made at 50 percent zoom
	width := math.Max(0.75, math.Min(2/0.5, w/300))
	var marks []Mark
	words := [][]string{
		{"Confirm fall to outlet", "min. 1:100 – see spec"},
		{"Ø100 DP missing"},
		{"Ceiling height 2.7 m?"},
		{"Fire rating 90/90/90", "to match “FRL” schedule"},
		{"Door swing clashes", "with bench"},
		{"Slab set-down 50 mm"},
		{"Add balustrade note"},
		{"Ramp 1:14 max", "(AS 1428.1)"},
		{"Window W12 ×2?"},
		{"Bearing 45° – check"},
		{"Area 23 m² not 32 m²"},
		{"Rev C’s grid line"},
	}
	for i, l := range words {
		col, row := float64(i%4), float64(i/4)
		at := []float64{w * (0.08 + 0.22*col), h * (0.12 + 0.28*row)}
		tip := []float64{at[0] - w*0.03, at[1] - h*0.05}
		colour := "red"
		if i%3 == 2 {
			colour = "blue"
		}
		marks = append(marks, commentMark(t, page, i+1, at, tip, l, size, w, h, colour))
	}
	for i := 0; i < 2; i++ {
		o := float64(i) * 0.4
		marks = append(marks,
			rectMark(t, page, "box", []float64{w * (0.05 + o), h * 0.82, w * 0.12, h * 0.1}, width, w, h, "red"),
			rectMark(t, page, "cloud", []float64{w * (0.22 + o), h * 0.8, w * 0.15, h * 0.12}, width, w, h, "red"),
			pathMark(t, page, "line", [][]float64{{w * (0.4 + o), h * 0.82}, {w * (0.45 + o), h * 0.9}, {w * (0.5 + o), h * 0.84}}, width, w, h, "blue"),
		)
		pts := make([][]float64, 120)
		for j := range pts {
			a := float64(j) / 119 * 2 * math.Pi
			pts[j] = []float64{w*(0.6+o/2) + w*0.03*math.Cos(a), h*0.5 + h*0.04*math.Sin(a)*(1+0.1*math.Sin(5*a))}
		}
		marks = append(marks, pathMark(t, page, "pen", pts, width, w, h, "red"))
	}
	if len(marks) != 20 {
		panic(fmt.Sprint(len(marks)))
	}
	return marks
}
