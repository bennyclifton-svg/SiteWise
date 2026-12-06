package markup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/signintech/gopdf"
)

// geometryCases are the pages the plan names: each rotation, and a crop box
// that does not start at zero (alone and rotated).
var geometryCases = []struct {
	name string
	page fpage
}{
	{"r0", fpage{w: 600, h: 400}},
	{"r90", fpage{w: 600, h: 400, rotate: 90}},
	{"r180", fpage{w: 600, h: 400, rotate: 180}},
	{"r270", fpage{w: 600, h: 400, rotate: 270}},
	{"crop", fpage{w: 1000, h: 800, crop: &[4]float64{100, 50, 900, 750}}},
	{"crop270", fpage{w: 1000, h: 800, rotate: 270, crop: &[4]float64{150, 100, 850, 600}}},
}

// TestCommentLandsWhereTheScreenPutIt builds a copy with a comment whose
// words are a token at a known displayed point, reads the token back with
// filing's extractor, maps its box onto the display with PDFium's own
// page-to-device transform, and compares.
func TestCommentLandsWhereTheScreenPutIt(t *testing.T) {
	for _, engine := range []engine{engineInPlace, engineTemplate, engineFlatten} {
		for _, c := range geometryCases {
			t.Run(fmt.Sprintf("%s/engine%d", c.name, engine), func(t *testing.T) {
				page := c.page
				page.words = []fword{{text: "ORIGINALWORDS", x: page.w / 2, y: page.h / 2}}
				original := makePDF(t, []fpage{page})
				info := pdfPages(t, original)[0]
				dw, dh := info.w, info.h
				if c.page.rotate%180 == 90 {
					if c.page.crop == nil && (dw != c.page.h || dh != c.page.w) {
						t.Fatalf("display size %vx%v, want the page turned", dw, dh)
					}
				}
				token := "TOKEN" + strings.ToUpper(c.name)
				at := []float64{0.3 * dw, 0.4 * dh}
				tip := []float64{0.1 * dw, 0.1 * dh}
				size := 12.0
				box := []float64{0.6 * dw, 0.6 * dh, 0.2 * dw, 0.2 * dh}
				marks := []Mark{
					commentMark(t, 1, 7, at, tip, []string{token}, size, dw, dh, "red"),
					rectMark(t, 1, "box", box, 2, dw, dh, "blue"),
				}
				out, err := build(context.Background(), original, marks, false, options{force: engine})
				if err != nil {
					t.Fatal(err)
				}
				// The extractor reads the number and the words as one line:
				// "7 TOKEN…". It starts at the number, centred in its square,
				// and ends where the words do.
				got := findRun(t, out, token)
				if !strings.HasPrefix(got.text, "7") {
					t.Errorf("the line reads %q, want the number first", got.text)
				}
				pad, lh := padding*size, lineHeight*size
				wantLeft := at[0] + pad + lh + pad
				wantBase := at[1] + pad + size
				within(t, "number left", got.left, at[0]+pad+(lh-measure("7", size))/2, 1.5)
				within(t, "words right", got.right, wantLeft+measure(token, size), 1.5)
				if !(got.top < wantBase && wantBase < got.bottom) {
					t.Errorf("baseline %.1f is not inside the token's box %.1f..%.1f", wantBase, got.top, got.bottom)
				}
				// Upright as displayed: wide, and mostly above its baseline.
				if got.right-got.left < 3*(got.bottom-got.top) {
					t.Errorf("token box %.1fx%.1f is not a line of words across the page", got.right-got.left, got.bottom-got.top)
				}
				if wantBase-got.top < 2*(got.bottom-wantBase) {
					t.Errorf("token box %.1f..%.1f is not above its baseline %.1f: upside down?", got.top, got.bottom, wantBase)
				}
				if engine != engineFlatten && !hasText(t, out, "ORIGINALWORDS") {
					t.Error("the page's own words are no longer text: the drawing did not stay vector")
				}
				// The box and the arrow, as PDFium renders the page as displayed.
				img := render(t, out, 0, 72)
				if b := img.Bounds(); math.Abs(float64(b.Dx())-dw) > 1 || math.Abs(float64(b.Dy())-dh) > 1 {
					t.Fatalf("rendered %v, want %vx%v", b, dw, dh)
				}
				if !near(img, box[0]+box[2]/2, box[1], 1, blue) || !near(img, box[0], box[1]+box[3]/2, 1, blue) {
					t.Error("the box's edges are not blue where it was drawn")
				}
				if near(img, box[0]+box[2]/2, box[1]+box[3]/2, 3, blue) {
					t.Error("the box is filled")
				}
				if !near(img, tip[0]+1, tip[1]+1, 2, red) {
					t.Error("no arrow head at the tip")
				}
			})
		}
	}
}

// TestEveryKindDraws checks each kind by the plan's rules, as rendered.
func TestEveryKindDraws(t *testing.T) {
	const w, h = 800.0, 600.0
	original := makePDF(t, []fpage{{w: w, h: h, words: []fword{{text: "SHEETTITLE", x: 600, y: 580}}}})
	chars := "Ø25 at 200 ° ² ³ × ’ “ ” – end"
	width := 2.0
	marks := []Mark{
		rectMark(t, 1, "box", []float64{50, 50, 100, 80}, width, w, h, "red"),
		rectMark(t, 1, "cloud", []float64{200, 50, 120, 72}, width, w, h, "blue"),
		pathMark(t, 1, "line", [][]float64{{400, 60}, {500, 60}, {500, 140}}, width, w, h, "red"),
		pathMark(t, 1, "pen", [][]float64{{550, 60}, {560, 70}, {575, 65}, {590, 90}}, width, w, h, "blue"),
		commentMark(t, 1, 12, []float64{100, 300}, []float64{60, 250}, []string{"First line", chars}, 13, w, h, "red"),
		commentMark(t, 1, 3, []float64{450, 300}, nil, []string{"Words alone"}, 13, w, h, "blue"),
	}
	out, err := Build(context.Background(), original, marks, false)
	if err != nil {
		t.Fatal(err)
	}
	img := render(t, out, 0, 144)
	// px looks at a displayed point on the render at two pixels a point.
	px := func(x, y float64, r int, c rgb) bool { return near(img, 2*x, 2*y, 2*r, c) }

	// box: outline only.
	if !px(100, 50, 1, red) || px(100, 90, 3, red) {
		t.Error("box: want an outline and no fill")
	}
	// cloud: the top side of 120 at width 2 takes round(120/12)=10 chords of
	// 12, so a scallop's crown stands 6 above the rect's edge, between two
	// scallops the line meets the edge, and the middle of the rect is empty.
	if !px(206, 44, 1, blue) {
		t.Error("cloud: no scallop crown above the top edge")
	}
	if !px(212, 50, 1, blue) {
		t.Error("cloud: scallops do not meet on the edge")
	}
	if px(260, 86, 3, blue) {
		t.Error("cloud: filled")
	}
	// line and pen: through their points.
	if !px(450, 60, 1, red) || !px(500, 100, 1, red) {
		t.Error("line: not through its points")
	}
	if !px(582, 77, 2, blue) {
		t.Error("pen: not through its points")
	}
	// comment: white ground, coloured square holding the number, border.
	size := 13.0
	pad, lh := padding*size, lineHeight*size
	sq := pt{100 + pad, 300 + pad}
	if !px(sq.x+1.5, sq.y+1.5, 0, red) {
		t.Error("comment: the number's square is not filled")
	}
	if !px(100, 320, 1, red) {
		t.Error("comment: no border on the block's left edge")
	}
	blockW := pad + lh + pad + math.Max(measure("First line", size), measure(chars, size)) + pad
	if !px(100+blockW-pad/2, 300+pad+lh+lh/2, 0, white) {
		t.Error("comment: the ground is not white")
	}
	if !px(100+blockW, 320, 1, red) {
		t.Errorf("comment: no border on the right edge at %.1f", 100+blockW)
	}
	// The arrow: from the block's corner nearest the tip to the tip.
	if !px(80, 275, 1, red) || !px(61, 251, 2, red) {
		t.Error("comment: no arrow to the tip")
	}

	// The characters drawings use print as text.
	text := ""
	for _, r := range runs(t, out).Runs {
		text += r.Text + "\n"
	}
	for _, c := range []string{"Ø", "°", "²", "³", "×", "’", "“", "”", "–"} {
		if !strings.Contains(text, c) {
			t.Errorf("%q does not print", c)
		}
	}
	for _, want := range []string{"12", "3", "First line", "Words alone", "SHEETTITLE"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in the copy's text", want)
		}
	}
}

func TestOnlyMarkedPagesKeepsThemInOrder(t *testing.T) {
	var pages []fpage
	for i := 1; i <= 4; i++ {
		pages = append(pages, fpage{w: 400, h: 300, words: []fword{{text: pageText(i), x: 50, y: 150}}})
	}
	original := makePDF(t, pages)
	marks := []Mark{
		rectMark(t, 3, "box", []float64{10, 10, 50, 50}, 2, 400, 300, "red"),
		{Page: 0, Kind: "comment", Body: "general", Shape: json.RawMessage(`{}`), Colour: "red", Number: 1},
		rectMark(t, 1, "cloud", []float64{10, 10, 50, 50}, 2, 400, 300, "red"),
		{Page: 2, Kind: "comment", Body: "on page two, no place", Shape: json.RawMessage(`{}`), Colour: "red", Number: 2},
	}
	only, err := Build(context.Background(), original, marks, true)
	if err != nil {
		t.Fatal(err)
	}
	got := runs(t, only)
	if got.PageCount != 3 {
		t.Fatalf("kept %d pages, want 3 (1, 2 and 3)", got.PageCount)
	}
	for i, want := range []string{pageText(1), pageText(2), pageText(3)} {
		f := findRun(t, only, want)
		if f.page != i+1 {
			t.Errorf("%s is on page %d, want %d", want, f.page, i+1)
		}
	}
	if hasText(t, only, pageText(4)) {
		t.Error("an unmarked page was kept")
	}
	all, err := Build(context.Background(), original, marks, false)
	if err != nil {
		t.Fatal(err)
	}
	if n := runs(t, all).PageCount; n != 4 {
		t.Errorf("entire pack kept %d pages, want 4", n)
	}
	if _, err := Build(context.Background(), original, marks[1:2], true); !errors.Is(err, ErrNoMarkedPages) {
		t.Errorf("a general comment alone, marked pages only: got %v, want ErrNoMarkedPages", err)
	}
}

func TestNoMarksReturnsTheOriginal(t *testing.T) {
	original := makePDF(t, []fpage{{w: 300, h: 300, words: []fword{{text: "UNTOUCHED", x: 20, y: 100}}}})
	for _, marks := range [][]Mark{nil, {{Page: 0, Kind: "comment", Body: "general", Shape: json.RawMessage(`{}`), Colour: "red"}}, {{Page: 1, Kind: "comment", Body: "no place", Shape: json.RawMessage(`{}`), Colour: "red", Number: 1}}} {
		out, err := Build(context.Background(), original, marks, false)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out, original) {
			t.Error("with nothing to draw the copy is not the original")
		}
	}
}

func TestRefusals(t *testing.T) {
	ctx := context.Background()
	good := makePDF(t, []fpage{{w: 300, h: 300}})
	box := rectMark(t, 1, "box", []float64{10, 10, 20, 20}, 2, 300, 300, "red")

	locked := gopdfDoc(t, []fpage{{w: 300, h: 300, words: []fword{{text: "LOCKED", x: 20, y: 100}}}}, &gopdf.PDFProtectionConfig{
		UseProtection: true, Permissions: gopdf.PermissionsPrint, UserPass: []byte("user"), OwnerPass: []byte("owner"),
	})
	for name, file := range map[string][]byte{
		"empty":     nil,
		"not a pdf": []byte("PK\x03\x04 a zip"),
		"corrupt":   []byte("%PDF-1.7\n1 0 obj << /Type /Catalog /Pages 2 0 R >> garbage"),
		"truncated": good[:len(good)/3],
		"password":  locked,
	} {
		_, err := Build(ctx, file, []Mark{box}, false)
		if !errors.Is(err, ErrCannotMarkUp) {
			t.Errorf("%s: got %v, want ErrCannotMarkUp", name, err)
		}
	}
	if !strings.Contains(Refusal("A-101 Plan.pdf"), "SiteWise could not mark up A-101 Plan.pdf; send the original and your comments separately.") {
		t.Error("refusal words")
	}

	past := rectMark(t, 5, "box", []float64{10, 10, 20, 20}, 2, 300, 300, "red")
	if _, err := Build(ctx, good, []Mark{past}, false); !errors.Is(err, ErrNoPage) || !strings.Contains(err.Error(), "page 5") {
		t.Errorf("a mark past the last page: got %v", err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Build(cancelled, good, []Mark{box}, false); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: got %v", err)
	}
}

// TestOwnerOnlyProtection: a file that opens without a password
// but carries an owner's restrictions is marked up, and keeps them.
func TestOwnerOnlyProtection(t *testing.T) {
	file := gopdfDoc(t, []fpage{{w: 300, h: 300, words: []fword{{text: "RESTRICTED", x: 20, y: 100}}}}, &gopdf.PDFProtectionConfig{
		UseProtection: true, Permissions: gopdf.PermissionsPrint, OwnerPass: []byte("owner"),
	})
	marks := []Mark{commentMark(t, 1, 1, []float64{20, 150}, nil, []string{"OWNERTOKEN"}, 12, 300, 300, "red")}
	out, err := Build(context.Background(), file, marks, false)
	if err != nil {
		t.Fatal(err)
	}
	if !hasText(t, out, "RESTRICTED") || !hasText(t, out, "OWNERTOKEN") {
		t.Error("the protected copy lost its words or the comment")
	}
	if !bytes.Contains(out, []byte("/Encrypt")) {
		t.Error("the copy dropped the owner's protection")
	}
}

func TestHostileShapes(t *testing.T) {
	original := makePDF(t, []fpage{{w: 300, h: 300}})
	bad := map[string]Mark{
		"unknown kind":   {Page: 1, Kind: "stamp", Colour: "red", Shape: json.RawMessage(`{"page_w":300,"page_h":300}`)},
		"unknown colour": {Page: 1, Kind: "box", Colour: "green", Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1,"page_w":300,"page_h":300}`)},
		"negative page":  {Page: -1, Kind: "box", Colour: "red", Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1,"page_w":300,"page_h":300}`)},
		"not json":       {Page: 1, Kind: "box", Colour: "red", Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":NaN}`)},
		"wrong types":    {Page: 1, Kind: "box", Colour: "red", Shape: json.RawMessage(`{"rect":"big","width":"2","page_w":300,"page_h":300}`)},
		"no page size":   {Page: 1, Kind: "box", Colour: "red", Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1}`)},
		"huge numbers":   {Page: 1, Kind: "box", Colour: "red", Shape: json.RawMessage(`{"rect":[1e308,1,1e308,2],"width":1,"page_w":300,"page_h":300}`)},
		"huge page":      {Page: 1, Kind: "box", Colour: "red", Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1,"page_w":1e300,"page_h":300}`)},
		"zero width":     {Page: 1, Kind: "line", Colour: "red", Shape: json.RawMessage(`{"points":[[1,1],[2,2]],"width":0,"page_w":300,"page_h":300}`)},
		"one point":      {Page: 1, Kind: "pen", Colour: "red", Shape: json.RawMessage(`{"points":[[1,1]],"width":1,"page_w":300,"page_h":300}`)},
		"three coords":   {Page: 1, Kind: "pen", Colour: "red", Shape: json.RawMessage(`{"points":[[1,1,1],[2,2,2]],"width":1,"page_w":300,"page_h":300}`)},
		"no at":          {Page: 1, Kind: "comment", Colour: "red", Shape: json.RawMessage(`{"lines":["x"],"size":12,"page_w":300,"page_h":300}`)},
		"zero size":      {Page: 1, Kind: "comment", Colour: "red", Shape: json.RawMessage(`{"at":[1,1],"lines":["x"],"size":0,"page_w":300,"page_h":300}`)},
		"bad tip":        {Page: 1, Kind: "comment", Colour: "red", Shape: json.RawMessage(`{"at":[1,1],"tip":[1],"lines":["x"],"size":12,"page_w":300,"page_h":300}`)},
		"off the page":   {Page: 1, Kind: "comment", Colour: "red", Shape: json.RawMessage(`{"at":[1,900],"lines":["x"],"size":12,"page_w":300,"page_h":300}`)},
		"another page":   {Page: 1, Kind: "box", Colour: "red", Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1,"page_w":300,"page_h":500}`)},
		"a box no shape": {Page: 1, Kind: "box", Colour: "red", Shape: json.RawMessage(`null`)},
	}
	for name, m := range bad {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: panic %v", name, r)
				}
			}()
			if _, err := Build(context.Background(), original, []Mark{m}, false); !errors.Is(err, ErrBadMark) {
				t.Errorf("%s: got %v, want ErrBadMark", name, err)
			}
		}()
	}

	// Allowed but extreme: drawn safely and quickly.
	extreme := []Mark{
		{Page: 1, Kind: "cloud", Colour: "red", Shape: json.RawMessage(`{"rect":[0,0,300,300],"width":1e-9,"page_w":300,"page_h":300}`)},
		{Page: 1, Kind: "cloud", Colour: "red", Shape: json.RawMessage(`{"rect":[10,10,0,0],"width":2,"page_w":300,"page_h":300}`)},
		{Page: 1, Kind: "comment", Colour: "red", Number: 123456, Shape: json.RawMessage(`{"at":[10,10],"tip":[10,10],"lines":["\u0000bell\u0007", "😀 emoji", "", "Ω"],"size":288,"page_w":300,"page_h":300}`)},
		{Page: 1, Kind: "comment", Colour: "blue", Shape: json.RawMessage(`{"at":[-29,-29],"lines":[],"size":0.001,"page_w":300,"page_h":300}`)},
	}
	start := time.Now()
	out, err := Build(context.Background(), original, extreme, false)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("extreme shapes took %v", took)
	}
	if len(runs(t, out).Runs) == 0 {
		t.Error("the extreme comment's words are not in the copy")
	}
}

func TestTwoThousandMarks(t *testing.T) {
	const w, h = 2384.0, 1684.0 // A1
	original := makePDF(t, []fpage{{w: w, h: h, words: []fword{{text: "BIGSHEET", x: 100, y: 100}}}})
	var marks []Mark
	for i := 0; i < 2000; i++ {
		x, y := float64(20+(i%40)*58), float64(20+(i/40)*32)
		switch i % 5 {
		case 0:
			marks = append(marks, commentMark(t, 1, i+1, []float64{x, y}, []float64{x + 5, y + 25}, []string{fmt.Sprintf("note %d", i)}, 8, w, h, "red"))
		case 1:
			marks = append(marks, rectMark(t, 1, "box", []float64{x, y, 40, 20}, 1, w, h, "blue"))
		case 2:
			marks = append(marks, rectMark(t, 1, "cloud", []float64{x, y, 40, 20}, 1, w, h, "red"))
		case 3:
			marks = append(marks, pathMark(t, 1, "line", [][]float64{{x, y}, {x + 40, y + 20}}, 1, w, h, "red"))
		default:
			pts := make([][]float64, 20)
			for j := range pts {
				pts[j] = []float64{x + float64(j)*2, y + 10*math.Sin(float64(j))}
			}
			marks = append(marks, pathMark(t, 1, "pen", pts, 1, w, h, "blue"))
		}
	}
	start := time.Now()
	out, err := Build(context.Background(), original, marks, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("2,000 marks on an A1 page: %v, %d KB", time.Since(start).Round(time.Millisecond), len(out)>>10)
	if !hasText(t, out, "BIGSHEET") || !hasText(t, out, "note 1995") {
		t.Error("the copy lost the sheet's words or the last comment")
	}
}

func TestEveryPathClosesWhatItOpens(t *testing.T) {
	// One instance serves filing and the copy. If a build left a document
	// or the instance held, the next would hang or fail; run many, mixed
	// with failures, under a deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	good := makePDF(t, []fpage{{w: 300, h: 300}})
	box := rectMark(t, 1, "box", []float64{10, 10, 20, 20}, 2, 300, 300, "red")
	bad := Mark{Page: 1, Kind: "box", Colour: "red", Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1,"page_w":300,"page_h":500}`)}
	for i := 0; i < 30; i++ {
		var err error
		switch i % 3 {
		case 0:
			_, err = Build(ctx, good, []Mark{box}, i%2 == 0)
		case 1:
			_, err = Build(ctx, good, []Mark{bad}, false)
		default:
			_, err = Build(ctx, []byte("%PDF-1.4 nothing"), []Mark{box}, false)
		}
		if ctx.Err() != nil {
			t.Fatalf("build %d did not return: %v", i, err)
		}
	}
}

// TestCommentKeepsTheScreensWidthAndColour: the copy draws a comment with the
// width the screen saved (half of it round the block, all of it on the arrow)
// and its words in the mark's colour, as the screen does; a comment saved
// without a width falls back to the zoom rule.
func TestCommentKeepsTheScreensWidthAndColour(t *testing.T) {
	s := &shapeJSON{At: []float64{100, 100}, Tip: []float64{40, 40}, Lines: []string{"words"}, Size: 13, Width: 3.5, PageW: 800, PageH: 600}
	ops := drawComment(4, s, blue)
	var ground, shaft, words *op
	for i := range ops {
		o := &ops[i]
		switch {
		case o.text == "words":
			words = o
		case o.fill != nil && *o.fill == white:
			ground = o
		case o.stroke != nil && o.fill == nil:
			shaft = o
		}
	}
	if ground == nil || shaft == nil || words == nil {
		t.Fatalf("missing ground, arrow or words in %d ops", len(ops))
	}
	if ground.width != 1.75 || shaft.width != 3.5 {
		t.Errorf("border %.2f and arrow %.2f, want 1.75 and 3.5 from the saved width", ground.width, shaft.width)
	}
	if words.colour != blue {
		t.Errorf("words drawn in %v, want the mark's blue", words.colour)
	}
	s.Width = 0
	if got := commentWidth(s.Width, s.Size, s.PageW); got != 2 {
		t.Errorf("fallback width %.2f, want 13 * 2 / 13 = 2", got)
	}
	if _, err := parseShape("comment", json.RawMessage(`{"at":[1,1],"lines":["a"],"size":10,"width":-1,"page_w":300,"page_h":300}`)); err == nil {
		t.Error("a negative width was taken")
	}
}

// TestPolygonIsClosed: a polygon is saved as a line whose last point is its
// first; the copy closes the path (as the screen's SVG does) instead of
// drawing back to the start, so the first corner joins like the others. An
// open line, and a pen stroke, are drawn as they always were.
func TestPolygonIsClosed(t *testing.T) {
	polygon := &shapeJSON{Points: [][]float64{{10, 10}, {100, 10}, {100, 60}, {10, 10}}, Width: 2, PageW: 300, PageH: 300}
	ops := draw(Mark{Kind: "line"}, polygon, red)
	if len(ops) != 1 {
		t.Fatalf("%d ops, want 1", len(ops))
	}
	var got []byte
	for _, s := range ops[0].segs {
		got = append(got, s.op)
	}
	if string(got) != "MLLZ" {
		t.Errorf("polygon path %q, want MLLZ", got)
	}
	if last := ops[0].segs[2].p[0]; last != (pt{100, 60}) {
		t.Errorf("last corner %v, want {100 60}", last)
	}

	open := &shapeJSON{Points: [][]float64{{10, 10}, {100, 10}, {100, 60}}, Width: 2, PageW: 300, PageH: 300}
	got = got[:0]
	for _, s := range draw(Mark{Kind: "line"}, open, red)[0].segs {
		got = append(got, s.op)
	}
	if string(got) != "MLL" {
		t.Errorf("open line path %q, want MLL", got)
	}
	// Two points on the same spot are a line with no corner, not a polygon.
	back := &shapeJSON{Points: [][]float64{{10, 10}, {10, 10}}, Width: 2, PageW: 300, PageH: 300}
	if segs := draw(Mark{Kind: "line"}, back, red)[0].segs; len(segs) != 2 || segs[1].op != 'L' {
		t.Errorf("a two-point line came out %v", segs)
	}

	// And it reaches a real copy through PDFium.
	original := makePDF(t, []fpage{{w: 300, h: 300}})
	mark := pathMark(t, 1, "line", [][]float64{{10, 10}, {100, 10}, {100, 60}, {10, 10}}, 2, 300, 300, "red")
	if _, err := Build(context.Background(), original, []Mark{mark}, false); err != nil {
		t.Fatal(err)
	}
}

// TestCommentWrapAndScale: a comment may carry the width its words broke at
// and its text scale (the screen's Narrow, Normal, Wide and Small, Normal,
// Large). The copy draws the saved lines at the saved size either way, and
// refuses either out of the store's bounds.
func TestCommentWrapAndScale(t *testing.T) {
	ok := `{"at":[10,10],"lines":["a","b"],"size":7,"wrap":12,"scale":0.7,"page_w":300,"page_h":300}`
	s, err := parseShape("comment", json.RawMessage(ok))
	if err != nil {
		t.Fatal(err)
	}
	var sizes []float64
	for _, o := range drawComment(1, s, red) {
		if o.text == "a" || o.text == "b" {
			sizes = append(sizes, o.size)
		}
	}
	if len(sizes) != 2 || sizes[0] != 7 || sizes[1] != 7 {
		t.Errorf("lines drawn at %v, want both at the saved 7", sizes)
	}
	for _, bad := range []string{
		`{"at":[10,10],"lines":["a"],"size":7,"wrap":-1,"page_w":300,"page_h":300}`,
		`{"at":[10,10],"lines":["a"],"size":7,"wrap":2,"page_w":300,"page_h":300}`,
		`{"at":[10,10],"lines":["a"],"size":7,"wrap":500,"page_w":300,"page_h":300}`,
		`{"at":[10,10],"lines":["a"],"size":7,"scale":0.1,"page_w":300,"page_h":300}`,
		`{"at":[10,10],"lines":["a"],"size":7,"scale":9,"page_w":300,"page_h":300}`,
		`{"at":[10,10],"lines":["a"],"size":7,"scale":"big","page_w":300,"page_h":300}`,
	} {
		if _, err := parseShape("comment", json.RawMessage(bad)); err == nil {
			t.Errorf("took %s", bad)
		}
	}
}
