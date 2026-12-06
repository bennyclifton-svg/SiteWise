package markup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The drawing rules of docs/plans/2026-12-05-document-comments.md section 7
// ("How a mark is drawn, on screen and in the copy"). The screen's SVG draws
// from the same saved numbers by the same rules; a change here is a change
// there.
//
// Everything in this file works in the page as displayed: points, origin top
// left, y down, after the page's rotation, at the size the shape was saved
// on (page_w by page_h). The engines map it onto the page.

type rgb struct{ r, g, b uint8 }

var (
	red   = rgb{0xD3, 0x2F, 0x2F}
	blue  = rgb{0x15, 0x65, 0xC0}
	white = rgb{0xFF, 0xFF, 0xFF}
)

const (
	lineHeight = 1.3  // of size
	padding    = 0.35 // of size, inside the block and between square and words
	headLength = 5.0  // of width
	headHalf   = 25.0 // degrees
	// A side of a cloud never takes more scallops than this, so a hostile
	// width cannot make millions of curves. Any width the screen saves
	// (at least 0.75 pt) on any real page stays under it.
	maxScallops = 1000
	// bezierArc is the control length of a quarter circle of radius 1.
	bezierArc = 0.5522847498
)

type pt struct{ x, y float64 }

// seg is one step of a path: 'M' move, 'L' line, 'C' cubic (p[0], p[1]
// control points, p[2] end), 'Z' close.
type seg struct {
	op byte
	p  [3]pt
}

// op is one thing drawn: a path (filled, stroked or both) or one line of
// words. Words sit on their baseline at (x, y).
type op struct {
	segs   []seg
	fill   *rgb
	stroke *rgb
	width  float64

	text   string
	at     pt
	size   float64
	colour rgb
}

func (o op) isText() bool { return o.text != "" }

// drawing is one page's marks, ready for an engine, at the shape's page size.
type drawing struct {
	pageW, pageH float64
	ops          []op
}

// The saved shapes (internal/store/document_marks.go), decoded loosely: a
// field the store would have refused is refused here by check, not by the
// decoder, so a hostile shape gets a plain error rather than a panic.
type shapeJSON struct {
	Tip    []float64   `json:"tip"`
	At     []float64   `json:"at"`
	Lines  []string    `json:"lines"`
	Size   float64     `json:"size"`
	Rect   []float64   `json:"rect"`
	Points [][]float64 `json:"points"`
	Width  float64     `json:"width"`
	Wrap   float64     `json:"wrap"`  // a comment's: checked, not drawn from
	Scale  float64     `json:"scale"` // a comment's: checked, not drawn from
	PageW  float64     `json:"page_w"`
	PageH  float64     `json:"page_h"`
}

// The limits the store checks at save, repeated so a copy never trusts a
// row it is handed.
const (
	pageSideMax = 14400
	pointsMax   = 2000
	linesMax    = 200
	bodyMax     = 4000
	widthMax    = 72
	sizeMax     = 288
	// A comment's optional wrap (in text sizes) and scale; the store holds
	// them to the same bounds.
	wrapMin, wrapMax   = 4.0, 80.0
	scaleMin, scaleMax = 0.25, 4.0
)

// optionalIn says whether an optional number is absent (0) or within [lo, hi].
func optionalIn(v, lo, hi float64) bool {
	return finite(v) && (v == 0 || (v >= lo && v <= hi))
}

func colourOf(name string) (rgb, error) {
	switch name {
	case "red", "":
		return red, nil
	case "blue":
		return blue, nil
	}
	return rgb{}, fmt.Errorf("colour %q is not red or blue", name)
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// parseShape decodes and checks a shape. It returns nil for a comment with
// no place on the page ({} or null): words with nothing to draw.
func parseShape(kind string, raw json.RawMessage) (*shapeJSON, error) {
	raw = bytes.TrimSpace(raw)
	empty := len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte("{}"))
	if empty {
		if kind == "comment" {
			return nil, nil
		}
		return nil, fmt.Errorf("a %s needs its shape", kind)
	}
	if len(raw) > 64<<10 {
		return nil, fmt.Errorf("the shape is larger than 64 KB")
	}
	var s shapeJSON
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("the shape is not in the form a %s takes", kind)
	}
	if !finite(s.PageW) || !finite(s.PageH) || s.PageW <= 0 || s.PageH <= 0 || s.PageW > pageSideMax || s.PageH > pageSideMax {
		return nil, fmt.Errorf("the page size in the shape is not a page")
	}
	var points [][]float64
	switch kind {
	case "comment":
		if len(s.At) != 2 || (s.Tip != nil && len(s.Tip) != 2) {
			return nil, fmt.Errorf("a comment needs at, and a tip of two numbers or none")
		}
		if !finite(s.Size) || s.Size <= 0 || s.Size > sizeMax {
			return nil, fmt.Errorf("the size is not between 0 and %d", sizeMax)
		}
		// A saved width is optional on a comment; when there it is a width.
		if !finite(s.Width) || s.Width < 0 || s.Width > widthMax {
			return nil, fmt.Errorf("a comment's width is not between 0 and %d", widthMax)
		}
		if !optionalIn(s.Wrap, wrapMin, wrapMax) || !optionalIn(s.Scale, scaleMin, scaleMax) {
			return nil, fmt.Errorf("a comment's wrap or scale is out of bounds")
		}
		if len(s.Lines) > linesMax {
			return nil, fmt.Errorf("a comment has more than %d lines", linesMax)
		}
		n := 0
		for _, l := range s.Lines {
			if !utf8.ValidString(l) {
				return nil, fmt.Errorf("the words are not text")
			}
			n += utf8.RuneCountInString(l)
		}
		if n > bodyMax {
			return nil, fmt.Errorf("the words are longer than %d characters", bodyMax)
		}
		points = [][]float64{s.At}
		if s.Tip != nil {
			points = append(points, s.Tip)
		}
	case "box", "cloud":
		if len(s.Rect) != 4 || !finite(s.Width) || s.Width <= 0 || s.Width > widthMax {
			return nil, fmt.Errorf("a %s needs rect of four numbers and a width", kind)
		}
		if !finite(s.Rect[2]) || !finite(s.Rect[3]) || s.Rect[2] < 0 || s.Rect[3] < 0 {
			return nil, fmt.Errorf("a %s has a negative size", kind)
		}
		points = [][]float64{{s.Rect[0], s.Rect[1]}, {s.Rect[0] + s.Rect[2], s.Rect[1] + s.Rect[3]}}
	case "line", "pen":
		if !finite(s.Width) || s.Width <= 0 || s.Width > widthMax {
			return nil, fmt.Errorf("a %s needs a width", kind)
		}
		if len(s.Points) < 2 || len(s.Points) > pointsMax {
			return nil, fmt.Errorf("a %s has 2 to %d points", kind, pointsMax)
		}
		for _, p := range s.Points {
			if len(p) != 2 {
				return nil, fmt.Errorf("a point is two numbers")
			}
		}
		points = s.Points
	default:
		return nil, fmt.Errorf("kind %q is not comment, box, cloud, line or pen", kind)
	}
	for _, p := range points {
		if !finite(p[0]) || !finite(p[1]) || p[0] < -0.1*s.PageW || p[0] > 1.1*s.PageW || p[1] < -0.1*s.PageH || p[1] > 1.1*s.PageH {
			return nil, fmt.Errorf("the shape lies outside the page")
		}
	}
	return &s, nil
}

// draw turns one checked mark into what is drawn, in its own shape's page.
func draw(m Mark, s *shapeJSON, colour rgb) []op {
	switch m.Kind {
	case "box":
		return []op{{segs: rectPath(s.Rect[0], s.Rect[1], s.Rect[2], s.Rect[3]), stroke: &colour, width: s.Width}}
	case "cloud":
		return []op{{segs: cloudPath(s.Rect[0], s.Rect[1], s.Rect[2], s.Rect[3], s.Width), stroke: &colour, width: s.Width}}
	case "line", "pen":
		return []op{{segs: polyline(s.Points), stroke: &colour, width: s.Width}}
	case "comment":
		return drawComment(m.Number, s, colour)
	}
	return nil
}

// polyline runs through the points. One that ends exactly where it began,
// with a corner between (a polygon, saved as a line), is closed instead of
// drawn back to its start, so its first corner joins as the others do
// (web/src/marks/geometry.ts polylinePath).
func polyline(points [][]float64) []seg {
	n := len(points)
	closed := n >= 3 && points[0][0] == points[n-1][0] && points[0][1] == points[n-1][1]
	if closed {
		n--
	}
	segs := make([]seg, 0, n+1)
	for i, p := range points[:n] {
		o := byte('L')
		if i == 0 {
			o = 'M'
		}
		segs = append(segs, seg{op: o, p: [3]pt{{p[0], p[1]}}})
	}
	if closed {
		segs = append(segs, seg{op: 'Z'})
	}
	return segs
}

func rectPath(x, y, w, h float64) []seg {
	return []seg{
		{op: 'M', p: [3]pt{{x, y}}},
		{op: 'L', p: [3]pt{{x + w, y}}},
		{op: 'L', p: [3]pt{{x + w, y + h}}},
		{op: 'L', p: [3]pt{{x, y + h}}},
		{op: 'Z'},
	}
}

// cloudPath is rect with scallops: each side of length L is cut into
// n = max(2, round(L / (6 * width))) chords, each a semicircle bulging
// outward. Sides run clockwise as displayed (top left to right first).
func cloudPath(x, y, w, h, width float64) []seg {
	corners := []pt{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	var segs []seg
	for i := range corners {
		a, b := corners[i], corners[(i+1)%4]
		length := math.Hypot(b.x-a.x, b.y-a.y)
		if length == 0 {
			continue
		}
		n := int(math.Max(2, math.Round(length/(6*width))))
		if n > maxScallops {
			n = maxScallops
		}
		t := pt{(b.x - a.x) / length, (b.y - a.y) / length}
		out := pt{t.y, -t.x} // outward for a clockwise run with y down
		r := length / float64(n) / 2
		k := r * bezierArc
		for j := 0; j < n; j++ {
			s := pt{a.x + t.x*2*r*float64(j), a.y + t.y*2*r*float64(j)}
			e := pt{s.x + t.x*2*r, s.y + t.y*2*r}
			apex := pt{s.x + t.x*r + out.x*r, s.y + t.y*r + out.y*r}
			// Each side starts where the last ended, at a corner.
			if len(segs) == 0 {
				segs = append(segs, seg{op: 'M', p: [3]pt{s}})
			}
			segs = append(segs,
				seg{op: 'C', p: [3]pt{{s.x + out.x*k, s.y + out.y*k}, {apex.x - t.x*k, apex.y - t.y*k}, apex}},
				seg{op: 'C', p: [3]pt{{apex.x + t.x*k, apex.y + t.y*k}, {e.x + out.x*k, e.y + out.y*k}, e}},
			)
		}
	}
	if len(segs) > 0 {
		segs = append(segs, seg{op: 'Z'})
	}
	return segs
}

// commentWidth is the stroke a comment is drawn with: the width the screen
// saved with it (web/src/marks/geometry.ts commentWidth). A comment saved
// before the screen kept a width falls back to the same zoom's rule (width =
// 2 / scale, size = 13 / scale), so width is size * 2 / 13, held within
// [0.75, page_w / 300] as the screen holds a drawn mark's width.
func commentWidth(saved, size, pageW float64) float64 {
	if saved > 0 {
		return saved
	}
	return math.Max(0.75, math.Min(size*2/13, pageW/300))
}

// drawComment lays a comment out: an opaque white block with a border of half
// width, holding a filled square of one line height with the number in
// white, then the lines; and, when tip is set, a straight line from the
// block's border nearest tip to tip, ending in a filled head.
func drawComment(number int, s *shapeJSON, colour rgb) []op {
	size := s.Size
	lh := lineHeight * size
	pad := padding * size
	width := commentWidth(s.Width, size, s.PageW)
	x, y := s.At[0], s.At[1]

	textW := 0.0
	for _, l := range s.Lines {
		textW = math.Max(textW, measure(l, size))
	}
	n := len(s.Lines)
	if n == 0 {
		n = 1
	}
	blockW := pad + lh + pad + pad
	if textW > 0 {
		blockW = pad + lh + pad + textW + pad
	}
	blockH := pad + float64(n)*lh + pad

	var ops []op
	if s.Tip != nil {
		ops = append(ops, arrow(pt{x, y}, pt{x + blockW, y + blockH}, pt{s.Tip[0], s.Tip[1]}, width, colour)...)
	}
	w := white
	ops = append(ops,
		op{segs: rectPath(x, y, blockW, blockH), fill: &w, stroke: &colour, width: width / 2},
		op{segs: rectPath(x+pad, y+pad, lh, lh), fill: &colour},
	)
	if number > 0 {
		label := strconv.Itoa(number)
		ns := size
		if lw := measure(label, ns); lw > 0.8*lh {
			ns *= 0.8 * lh / lw
		}
		lw := measure(label, ns)
		ops = append(ops, op{text: label, at: pt{x + pad + (lh-lw)/2, baseline(y+pad, lh, ns)}, size: ns, colour: white})
	}
	tx := x + pad + lh + pad
	for i, l := range s.Lines {
		l = printable(l)
		if l == "" {
			continue
		}
		ops = append(ops, op{text: l, at: pt{tx, baseline(y+pad+float64(i)*lh, lh, size)}, size: size, colour: colour})
	}
	return ops
}

// baseline puts words of the given size in a line box whose top is top:
// capitals (about 0.7 of the size high) are centred in the box, so with the
// comment's own size the baseline is top + size.
func baseline(top, lh, size float64) float64 {
	return top + lh/2 + 0.35*size
}

// arrow runs from the point of the block [a, b] nearest tip to tip. The shaft
// stops at the head's base so its round cap does not show past the point.
// A tip inside the block draws nothing.
func arrow(a, b, tip pt, width float64, colour rgb) []op {
	from := pt{math.Max(a.x, math.Min(tip.x, b.x)), math.Max(a.y, math.Min(tip.y, b.y))}
	dx, dy := tip.x-from.x, tip.y-from.y
	length := math.Hypot(dx, dy)
	if length < 1e-6 {
		return nil
	}
	u := pt{dx / length, dy / length}
	head := headLength * width
	half := head * math.Tan(headHalf*math.Pi/180)
	base := pt{tip.x - u.x*head, tip.y - u.y*head}
	var ops []op
	if length > head {
		ops = append(ops, op{segs: []seg{{op: 'M', p: [3]pt{from}}, {op: 'L', p: [3]pt{base}}}, stroke: &colour, width: width})
	}
	c := colour
	ops = append(ops, op{segs: []seg{
		{op: 'M', p: [3]pt{tip}},
		{op: 'L', p: [3]pt{{base.x - u.y*half, base.y + u.x*half}}},
		{op: 'L', p: [3]pt{{base.x + u.y*half, base.y - u.x*half}}},
		{op: 'Z'},
	}, fill: &c})
	return ops
}

// The copy's typeface: Go Regular (golang.org/x/image, BSD), already in the
// build. It covers WGL4, so the characters drawings use (° ² ³ × Ø ’ “ ” –)
// print, and it is embedded whole once per copy.
var (
	faceOnce sync.Once
	face     *sfnt.Font
	faceErr  error
)

func goFont() (*sfnt.Font, error) {
	faceOnce.Do(func() { face, faceErr = sfnt.Parse(goregular.TTF) })
	return face, faceErr
}

// printable replaces what the font cannot draw (and control characters)
// with "?", so a word never prints as an empty box or vanishes.
func printable(s string) string {
	f, err := goFont()
	if err != nil {
		return s
	}
	var buf sfnt.Buffer
	var b bytes.Buffer
	for _, r := range s {
		if r == '\t' {
			r = ' '
		}
		if r < ' ' || r == utf8.RuneError {
			b.WriteByte('?')
			continue
		}
		if g, err := f.GlyphIndex(&buf, r); err != nil || g == 0 {
			b.WriteByte('?')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// measure is the advance of s at size, without kerning (the copy's text
// objects are not kerned either).
func measure(s string, size float64) float64 {
	f, err := goFont()
	if err != nil {
		return 0
	}
	s = printable(s)
	var buf sfnt.Buffer
	upem := fixed.I(int(f.UnitsPerEm()))
	total := 0.0
	for _, r := range s {
		g, err := f.GlyphIndex(&buf, r)
		if err != nil {
			continue
		}
		adv, err := f.GlyphAdvance(&buf, g, upem, font.HintingNone)
		if err != nil {
			continue
		}
		total += float64(adv) / 64
	}
	return total / float64(f.UnitsPerEm()) * size
}
