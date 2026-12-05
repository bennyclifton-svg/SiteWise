package markup

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// The limits an independent review asked for (6 December 2026): a page too
// large to flatten within the pixel cap is refused rather than rendered past
// it, and a build stops inside a page, not only between pages, once its
// deadline passes.

func TestFlattenRefusesAPageTheCapCannotHold(t *testing.T) {
	// The largest page PDF allows, 200 inches a side: at the 50 dpi floor it
	// is 100 million pixels, four times flattenPixels.
	if !flattenTooLarge(14400, 14400) {
		t.Fatal("a 14400 pt page fits the cap at the floor")
	}
	// An A0 sheet still flattens, at 150 dpi or less.
	if flattenTooLarge(3370, 2384) {
		t.Fatal("an A0 sheet is refused")
	}
	if dpi := flattenDPIFor(3370, 2384); dpi < flattenMinDPI || (3370/72*float64(dpi))*(2384/72*float64(dpi)) > flattenPixels {
		t.Fatalf("A0 at %d dpi passes the cap", dpi)
	}

	const side = 14400.0
	original := makePDF(t, []fpage{{w: side, h: side}})
	box := rectMark(t, 1, "box", []float64{100, 100, 400, 200}, 4, side, side, "red")
	start := time.Now()
	_, err := build(context.Background(), original, []Mark{box}, false, options{force: engineFlatten})
	if !errors.Is(err, ErrCannotMarkUp) {
		t.Fatalf("a page past the cap flattened: %v", err)
	}
	// Refused before rendering: no 100-million-pixel image was made.
	if took := time.Since(start); took > 20*time.Second {
		t.Fatalf("the refusal took %v", took)
	}
}

// countingContext is a context whose Err turns to Canceled after a number
// of looks, so a test can stop a build part way through one page.
type countingContext struct {
	context.Context
	looks, after atomic.Int64
}

func (c *countingContext) Err() error {
	n := c.looks.Add(1)
	if a := c.after.Load(); a > 0 && n > a {
		return context.Canceled
	}
	return nil
}

func TestBuildStopsInsideAPage(t *testing.T) {
	const w, h = 2384.0, 1684.0 // A1
	original := makePDF(t, []fpage{{w: w, h: h}})
	var marks []Mark
	for i := 0; i < 1000; i++ {
		x, y := float64(20+(i%40)*58), float64(20+(i/40)*60)
		marks = append(marks, pathMark(t, 1, "pen", [][]float64{{x, y}, {x + 20, y + 10}, {x + 40, y}}, 1, w, h, "red"))
	}
	// One page: the build looks at its context a few times around the page
	// and once every checkEvery objects within it.
	count := &countingContext{Context: context.Background()}
	if _, err := Build(count, original, marks, false); err != nil {
		t.Fatal(err)
	}
	looks := count.looks.Load()
	if looks < int64(len(marks)/checkEvery) {
		t.Fatalf("%d looks at the context for %d marks on one page", looks, len(marks))
	}
	// Cancelled half way through, it stops with the context's error.
	stop := &countingContext{Context: context.Background()}
	stop.after.Store(looks / 2)
	if _, err := Build(stop, original, marks, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled inside the page: %v", err)
	}
	// It stopped inside the page: a handful of looks on the way out, never
	// the rest of the page's objects.
	if got := stop.looks.Load(); got > looks/2+4 || got >= looks {
		t.Fatalf("the build went on for %d looks after it was cancelled at %d (of %d)", got-looks/2, looks/2, looks)
	}
}
