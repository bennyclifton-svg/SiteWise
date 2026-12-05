// Package markup makes the marked-up copy of a document that goes out at
// Send (docs/plans/2026-12-05-document-comments.md, section 8, "The copy").
// It draws a document's comments and shapes onto its pages and returns a new
// PDF; the original is never changed, and the drawing underneath stays
// vector. Nothing here calls Jev or the model.
package markup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
)

// Mark is one saved mark (internal/store DocumentMark) as the copy needs it.
// Page is 1-based; 0 is a general comment, which is not drawn. Shape is the
// saved shape JSON; Number is 0 for a mark without words.
type Mark struct {
	Page   int
	Kind   string
	Shape  json.RawMessage
	Body   string
	Colour string
	Number int
}

var (
	// ErrCannotMarkUp is a document no engine could mark up: a corrupt file,
	// one that needs a password, or one no engine could write. The caller
	// turns it into Refusal's words.
	ErrCannotMarkUp = errors.New("could not mark up the document")
	// ErrNoPage is a mark on a page past the document's last.
	ErrNoPage = errors.New("a comment is on a page the document does not have")
	// ErrBadMark is a mark whose shape cannot be drawn.
	ErrBadMark = errors.New("a comment cannot be drawn")
	// ErrNoMarkedPages is a copy of marked pages only when no page has a
	// mark: the caller leaves the document out.
	ErrNoMarkedPages = errors.New("no page of the document has a comment")
)

// Refusal is the plan's words for a document that could not be marked up.
func Refusal(file string) string {
	return "SiteWise could not mark up " + file + "; send the original and your comments separately."
}

// The largest original taken. Send's own cap on a message is 10 MB; this
// only bounds the work.
const maxOriginal = 256 << 20

// Build returns original with marks drawn on its pages. With onlyMarkedPages
// it keeps only the pages that have a mark, in page order; otherwise every
// page. Marks are drawn in the order given (the order made). With no mark
// on any page and every page kept, it returns the original bytes as they
// are.
func Build(ctx context.Context, original []byte, marks []Mark, onlyMarkedPages bool) ([]byte, error) {
	return build(ctx, original, marks, onlyMarkedPages, options{})
}

// options are the engine choices a test forces.
type options struct {
	// force sends every marked page down a fallback: engineTemplate or
	// engineFlatten. Zero tries PDFium in place first.
	force engine
}

type engine int

const (
	engineInPlace engine = iota
	engineTemplate
	engineFlatten
)

// pageMarks is one page's checked marks, before the page's size is known.
type pageMarks struct {
	page  int // 1-based
	marks []checkedMark
	// drawn says whether anything on the page is drawn; a comment with no
	// place still keeps its page in a marked-pages copy.
	drawn bool
}

type checkedMark struct {
	mark   Mark
	shape  *shapeJSON
	colour rgb
}

// sortMarks checks every mark and groups the placed ones by page, in page
// order, keeping each page's marks in the order given.
func sortMarks(marks []Mark) ([]pageMarks, error) {
	byPage := map[int]*pageMarks{}
	for i, m := range marks {
		if m.Page == 0 {
			continue // a general comment goes in the cover note, not on a page
		}
		if m.Page < 0 {
			return nil, fmt.Errorf("%w: mark %d has page %d", ErrBadMark, i+1, m.Page)
		}
		colour, err := colourOf(m.Colour)
		if err != nil {
			return nil, fmt.Errorf("%w: mark %d on page %d: %v", ErrBadMark, i+1, m.Page, err)
		}
		shape, err := parseShape(m.Kind, m.Shape)
		if err != nil {
			return nil, fmt.Errorf("%w: mark %d on page %d: %v", ErrBadMark, i+1, m.Page, err)
		}
		pm := byPage[m.Page]
		if pm == nil {
			pm = &pageMarks{page: m.Page}
			byPage[m.Page] = pm
		}
		pm.marks = append(pm.marks, checkedMark{mark: m, shape: shape, colour: colour})
		pm.drawn = pm.drawn || shape != nil
	}
	out := make([]pageMarks, 0, len(byPage))
	for _, pm := range byPage {
		out = append(out, *pm)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].page < out[j].page })
	return out, nil
}

// pageGeometry is a page as PDFium has it: the visible box (crop box within
// media box, which is PDF.js's view) in default user space, and /Rotate.
type pageGeometry struct {
	x0, y0, x1, y1 float64
	rotate         int // 0, 90, 180 or 270, clockwise
}

// displaySize is the page as displayed, after its rotation.
func (g pageGeometry) displaySize() (float64, float64) {
	w, h := g.x1-g.x0, g.y1-g.y0
	if g.rotate == 90 || g.rotate == 270 {
		return h, w
	}
	return w, h
}

// affine is a PDF matrix [a b c d e f]: x' = a x + c y + e, y' = b x + d y + f.
type affine struct{ a, b, c, d, e, f float64 }

func (m affine) apply(p pt) pt {
	return pt{m.a*p.x + m.c*p.y + m.e, m.b*p.x + m.d*p.y + m.f}
}

// then is m followed by n.
func (m affine) then(n affine) affine {
	return affine{
		a: n.a*m.a + n.c*m.b, b: n.b*m.a + n.d*m.b,
		c: n.a*m.c + n.c*m.d, d: n.b*m.c + n.d*m.d,
		e: n.a*m.e + n.c*m.f + n.e, f: n.b*m.e + n.d*m.f + n.f,
	}
}

// toUser maps the displayed page (origin top left, y down, after rotation:
// PDF.js's viewport at scale 1) onto default user space. It is the inverse
// of PDF.js's viewport transform for each /Rotate.
func (g pageGeometry) toUser() affine {
	switch g.rotate {
	case 90:
		return affine{a: 0, b: 1, c: 1, d: 0, e: g.x0, f: g.y0}
	case 180:
		return affine{a: -1, b: 0, c: 0, d: 1, e: g.x1, f: g.y0}
	case 270:
		return affine{a: 0, b: -1, c: -1, d: 0, e: g.x1, f: g.y1}
	default:
		return affine{a: 1, b: 0, c: 0, d: -1, e: g.x0, f: g.y1}
	}
}

// scaleFor maps a shape saved on a page of shapeW by shapeH onto the page
// as displayed now. The two should agree; a page of another shape (more
// than 2 percent off) means the marks were made on something else.
func (g pageGeometry) scaleFor(shapeW, shapeH float64) (sx, sy float64, err error) {
	w, h := g.displaySize()
	if w <= 0 || h <= 0 || !finite(w) || !finite(h) {
		return 0, 0, fmt.Errorf("the page has no size")
	}
	sx, sy = w/shapeW, h/shapeH
	if math.Abs(sx/sy-1) > 0.02 {
		return 0, 0, fmt.Errorf("it was made on a page of %.0f by %.0f points; this page is %.0f by %.0f", shapeW, shapeH, w, h)
	}
	return sx, sy, nil
}

// layout draws one page's marks and places them on the page: the ops come
// back in default user space with the matrix each text line is set by.
type placed struct {
	op
	m affine // text: glyph space at op.size onto user space
}

func layout(pm pageMarks, g pageGeometry) ([]placed, error) {
	toUser := g.toUser()
	var out []placed
	for i, cm := range pm.marks {
		if cm.shape == nil {
			continue
		}
		sx, sy, err := g.scaleFor(cm.shape.PageW, cm.shape.PageH)
		if err != nil {
			return nil, fmt.Errorf("%w: mark %d on page %d: %v", ErrBadMark, i+1, pm.page, err)
		}
		k := math.Sqrt(sx * sy)
		m := affine{a: sx, d: sy}.then(toUser)
		for _, o := range draw(cm.mark, cm.shape, cm.colour) {
			p := placed{op: o}
			if o.isText() {
				// Glyph space is y up; the displayed page is y down.
				p.m = affine{a: 1, d: -1, e: o.at.x, f: o.at.y}.then(m)
			} else {
				p.width = o.width * k
				p.segs = make([]seg, len(o.segs))
				for j, s := range o.segs {
					p.segs[j] = seg{op: s.op, p: [3]pt{m.apply(s.p[0]), m.apply(s.p[1]), m.apply(s.p[2])}}
				}
			}
			out = append(out, p)
		}
	}
	return out, nil
}
