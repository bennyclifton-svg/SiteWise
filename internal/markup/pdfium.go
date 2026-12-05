package markup

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	pdfiumerrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"
	"golang.org/x/image/font/gofont/goregular"

	"sitewise/internal/identity"
)

// The engine is PDFium's page-editing API through go-pdfium, the engine
// filing reads with, on filing's own pool (identity.PDFium). One build takes
// one instance and returns it before Build returns; every document and page
// it opens is closed on every path, and closing the instance closes anything
// left.

func build(ctx context.Context, original []byte, marks []Mark, onlyMarked bool, opt options) (_ []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(original) < 5 || string(original[:5]) != "%PDF-" {
		return nil, fmt.Errorf("%w: the file is not a PDF", ErrCannotMarkUp)
	}
	if len(original) > maxOriginal {
		return nil, fmt.Errorf("%w: the file is larger than %d MB", ErrCannotMarkUp, maxOriginal>>20)
	}
	pages, err := sortMarks(marks)
	if err != nil {
		return nil, err
	}
	pool, err := identity.PDFium()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCannotMarkUp, err)
	}
	inst, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		return nil, err
	}
	defer inst.Close()
	// go-pdfium recovers PDFium's own panics into errors; this catches one
	// in this package's handling of what comes back.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%w: %v", ErrCannotMarkUp, r)
		}
	}()

	file := original
	src, err := inst.OpenDocument(&requests.OpenDocument{File: &file})
	if err != nil {
		if errors.Is(err, pdfiumerrors.ErrPassword) || errors.Is(err, pdfiumerrors.ErrSecurity) {
			return nil, fmt.Errorf("%w: the file needs a password", ErrCannotMarkUp)
		}
		return nil, fmt.Errorf("%w: %v", ErrCannotMarkUp, err)
	}
	defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: src.Document})
	count, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: src.Document})
	if err != nil || count.PageCount < 1 {
		return nil, fmt.Errorf("%w: the file has no pages", ErrCannotMarkUp)
	}
	for _, pm := range pages {
		if pm.page > count.PageCount {
			return nil, fmt.Errorf("%w: page %d; the document has %d", ErrNoPage, pm.page, count.PageCount)
		}
	}
	if len(pages) == 0 && onlyMarked {
		return nil, ErrNoMarkedPages
	}
	drawn := false
	for _, pm := range pages {
		drawn = drawn || pm.drawn
	}
	if !drawn && !onlyMarked {
		// Nothing to draw and every page kept: the copy is the original.
		return bytes.Clone(original), nil
	}

	// The copy is made in the original itself when every page is kept, so
	// its outline, metadata and security stay. Marked pages only are copied
	// out into a new document first, so the pages left out are not carried.
	target := src.Document
	at := make([]int, len(pages)) // each marked page's index in target
	if onlyMarked {
		made, err := inst.FPDF_CreateNewDocument(&requests.FPDF_CreateNewDocument{})
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCannotMarkUp, err)
		}
		defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: made.Document})
		indices := make([]int, len(pages))
		for i, pm := range pages {
			indices[i] = pm.page - 1
			at[i] = i
		}
		if _, err := inst.FPDF_ImportPagesByIndex(&requests.FPDF_ImportPagesByIndex{
			Source: src.Document, Destination: made.Document, PageIndices: indices,
		}); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCannotMarkUp, err)
		}
		target = made.Document
	} else {
		for i, pm := range pages {
			at[i] = pm.page - 1
		}
	}

	fonts := &fontCache{inst: inst}
	defer fonts.close()
	for i, pm := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !pm.drawn {
			continue
		}
		var drawErr error
		if opt.force == engineInPlace {
			drawErr = drawOnPage(ctx, inst, fonts, target, at[i], pm)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if drawErr == nil {
				continue
			}
			if errors.Is(drawErr, ErrBadMark) {
				return nil, drawErr
			}
		}
		if err := replaceWithFallback(ctx, inst, src.Document, target, at[i], pm, opt.force); err != nil {
			if errors.Is(err, ErrBadMark) || ctx.Err() != nil {
				return nil, err
			}
			if drawErr != nil {
				err = fmt.Errorf("in place: %v; then: %v", drawErr, err)
			}
			return nil, fmt.Errorf("%w: page %d: %v", ErrCannotMarkUp, pm.page, err)
		}
	}
	var out bytes.Buffer
	if _, err := inst.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{
		Document: target, Flags: requests.SaveFlagNoIncremental, FileWriter: &out,
	}); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCannotMarkUp, err)
	}
	return out.Bytes(), ctx.Err()
}

// fontCache loads the copy's typeface once per document it draws words on.
type fontCache struct {
	inst  pdfium.Pdfium
	fonts map[references.FPDF_DOCUMENT]references.FPDF_FONT
}

func (c *fontCache) get(doc references.FPDF_DOCUMENT) (references.FPDF_FONT, error) {
	if f, ok := c.fonts[doc]; ok {
		return f, nil
	}
	loaded, err := c.inst.FPDFText_LoadFont(&requests.FPDFText_LoadFont{
		Document: doc, Data: goregular.TTF, FontType: enums.FPDF_FONT_TRUETYPE, CID: true,
	})
	if err != nil {
		return "", err
	}
	if loaded.Font == "" {
		return "", errors.New("the typeface did not load")
	}
	if c.fonts == nil {
		c.fonts = map[references.FPDF_DOCUMENT]references.FPDF_FONT{}
	}
	c.fonts[doc] = loaded.Font
	return loaded.Font, nil
}

// forget drops a document's font before the document closes.
func (c *fontCache) forget(doc references.FPDF_DOCUMENT) {
	if f, ok := c.fonts[doc]; ok {
		c.inst.FPDFFont_Close(&requests.FPDFFont_Close{Font: f})
		delete(c.fonts, doc)
	}
}

func (c *fontCache) close() {
	for doc := range c.fonts {
		c.forget(doc)
	}
}

// geometry reads a loaded page's visible box and rotation.
func geometry(inst pdfium.Pdfium, page requests.Page) (pageGeometry, error) {
	box, err := inst.FPDF_GetPageBoundingBox(&requests.FPDF_GetPageBoundingBox{Page: page})
	if err != nil {
		return pageGeometry{}, err
	}
	rot, err := inst.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: page})
	if err != nil {
		return pageGeometry{}, err
	}
	r := box.Rect
	g := pageGeometry{
		x0: float64(min(r.Left, r.Right)), x1: float64(max(r.Left, r.Right)),
		y0: float64(min(r.Bottom, r.Top)), y1: float64(max(r.Bottom, r.Top)),
		rotate: int(rot.PageRotation) * 90,
	}
	if g.rotate < 0 || g.rotate > 270 {
		g.rotate = 0
	}
	if !(g.x1 > g.x0 && g.y1 > g.y0) {
		return pageGeometry{}, errors.New("the page has no size")
	}
	return g, nil
}

// checkEvery is how many drawn objects go between two looks at the send's
// deadline inside one page: a page of 2,000 pen strokes is many thousand
// PDFium calls.
const checkEvery = 64

// drawOnPage draws one page's marks onto page index of doc, as new objects
// in a content stream of their own; the page's own content is kept as it is.
// On an error nothing is written: the page is closed without its content
// being generated. It stops, with ctx's error, once ctx is done.
func drawOnPage(ctx context.Context, inst pdfium.Pdfium, fonts *fontCache, doc references.FPDF_DOCUMENT, index int, pm pageMarks) error {
	loaded, err := inst.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc, Index: index})
	if err != nil {
		return err
	}
	defer inst.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: loaded.Page})
	page := requests.Page{ByReference: &loaded.Page}
	g, err := geometry(inst, page)
	if err != nil {
		return err
	}
	items, err := layout(pm, g)
	if err != nil {
		return err
	}
	for i, it := range items {
		if i%checkEvery == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		var obj references.FPDF_PAGEOBJECT
		if it.isText() {
			font, err := fonts.get(doc)
			if err != nil {
				return err
			}
			obj, err = textObject(inst, doc, font, it)
			if err != nil {
				return err
			}
		} else {
			obj, err = pathObject(inst, it)
			if err != nil {
				return err
			}
		}
		if obj == "" {
			continue
		}
		if _, err := inst.FPDFPage_InsertObject(&requests.FPDFPage_InsertObject{Page: page, PageObject: obj}); err != nil {
			inst.FPDFPageObj_Destroy(&requests.FPDFPageObj_Destroy{PageObject: obj})
			return err
		}
	}
	_, err = inst.FPDFPage_GenerateContent(&requests.FPDFPage_GenerateContent{Page: page})
	return err
}

func colour(c rgb) structs.FPDF_COLOR {
	return structs.FPDF_COLOR{R: uint(c.r), G: uint(c.g), B: uint(c.b), A: 255}
}

// pathObject makes one path. An object not yet on a page is destroyed on
// an error.
func pathObject(inst pdfium.Pdfium, it placed) (_ references.FPDF_PAGEOBJECT, err error) {
	if len(it.segs) == 0 || it.segs[0].op != 'M' {
		return "", nil
	}
	first := it.segs[0].p[0]
	made, err := inst.FPDFPageObj_CreateNewPath(&requests.FPDFPageObj_CreateNewPath{X: float32(first.x), Y: float32(first.y)})
	if err != nil {
		return "", err
	}
	obj := made.PageObject
	defer func() {
		if err != nil {
			inst.FPDFPageObj_Destroy(&requests.FPDFPageObj_Destroy{PageObject: obj})
		}
	}()
	for _, s := range it.segs[1:] {
		switch s.op {
		case 'M':
			_, err = inst.FPDFPath_MoveTo(&requests.FPDFPath_MoveTo{PageObject: obj, X: float32(s.p[0].x), Y: float32(s.p[0].y)})
		case 'L':
			_, err = inst.FPDFPath_LineTo(&requests.FPDFPath_LineTo{PageObject: obj, X: float32(s.p[0].x), Y: float32(s.p[0].y)})
		case 'C':
			_, err = inst.FPDFPath_BezierTo(&requests.FPDFPath_BezierTo{PageObject: obj,
				X1: float32(s.p[0].x), Y1: float32(s.p[0].y), X2: float32(s.p[1].x), Y2: float32(s.p[1].y), X3: float32(s.p[2].x), Y3: float32(s.p[2].y)})
		case 'Z':
			_, err = inst.FPDFPath_Close(&requests.FPDFPath_Close{PageObject: obj})
		}
		if err != nil {
			return "", err
		}
	}
	fill := enums.FPDF_FILLMODE_NONE
	if it.fill != nil {
		fill = enums.FPDF_FILLMODE_WINDING
		if _, err = inst.FPDFPageObj_SetFillColor(&requests.FPDFPageObj_SetFillColor{PageObject: obj, FillColor: colour(*it.fill)}); err != nil {
			return "", err
		}
	}
	if it.stroke != nil {
		if _, err = inst.FPDFPageObj_SetStrokeColor(&requests.FPDFPageObj_SetStrokeColor{PageObject: obj, StrokeColor: colour(*it.stroke)}); err != nil {
			return "", err
		}
		if _, err = inst.FPDFPageObj_SetStrokeWidth(&requests.FPDFPageObj_SetStrokeWidth{PageObject: obj, StrokeWidth: float32(it.width)}); err != nil {
			return "", err
		}
		if _, err = inst.FPDFPageObj_SetLineJoin(&requests.FPDFPageObj_SetLineJoin{PageObject: obj, LineJoin: enums.FPDF_LINEJOIN_ROUND}); err != nil {
			return "", err
		}
		if _, err = inst.FPDFPageObj_SetLineCap(&requests.FPDFPageObj_SetLineCap{PageObject: obj, LineCap: enums.FPDF_LINECAP_ROUND}); err != nil {
			return "", err
		}
	}
	_, err = inst.FPDFPath_SetDrawMode(&requests.FPDFPath_SetDrawMode{PageObject: obj, FillMode: fill, Stroke: it.stroke != nil})
	if err != nil {
		return "", err
	}
	return obj, nil
}

func textObject(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, font references.FPDF_FONT, it placed) (_ references.FPDF_PAGEOBJECT, err error) {
	made, err := inst.FPDFPageObj_CreateTextObj(&requests.FPDFPageObj_CreateTextObj{Document: doc, Font: font, FontSize: float32(it.size)})
	if err != nil {
		return "", err
	}
	obj := made.PageObject
	defer func() {
		if err != nil {
			inst.FPDFPageObj_Destroy(&requests.FPDFPageObj_Destroy{PageObject: obj})
		}
	}()
	if _, err = inst.FPDFText_SetText(&requests.FPDFText_SetText{PageObject: obj, Text: it.text}); err != nil {
		return "", err
	}
	if _, err = inst.FPDFPageObj_SetFillColor(&requests.FPDFPageObj_SetFillColor{PageObject: obj, FillColor: colour(it.colour)}); err != nil {
		return "", err
	}
	m := it.m
	_, err = inst.FPDFPageObj_SetMatrix(&requests.FPDFPageObj_SetMatrix{PageObject: obj, Transform: structs.FPDF_FS_MATRIX{
		A: float32(m.a), B: float32(m.b), C: float32(m.c), D: float32(m.d), E: float32(m.e), F: float32(m.f),
	}})
	if err != nil {
		return "", err
	}
	return obj, nil
}

// replaceWithFallback makes page index of target again from the original
// page by a fallback engine, draws the marks on it, and puts it in the
// original page's place.
func replaceWithFallback(ctx context.Context, inst pdfium.Pdfium, src, target references.FPDF_DOCUMENT, index int, pm pageMarks, force engine) error {
	srcPage := pm.page - 1
	g, err := sourceGeometry(inst, src, srcPage)
	if err != nil {
		return err
	}
	var made []byte
	if force != engineFlatten {
		made, err = templatePage(inst, src, srcPage, g)
	}
	if force == engineFlatten || err != nil {
		var flatErr error
		made, flatErr = flattenPage(ctx, inst, src, srcPage, g)
		if flatErr != nil {
			if err != nil {
				return fmt.Errorf("template: %v; image: %v", err, flatErr)
			}
			return flatErr
		}
	}
	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &made})
	if err != nil {
		return err
	}
	defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	fonts := &fontCache{inst: inst}
	defer fonts.close()
	if err := drawOnPage(ctx, inst, fonts, doc.Document, 0, pm); err != nil {
		return err
	}
	if _, err := inst.FPDFPage_Delete(&requests.FPDFPage_Delete{Document: target, PageIndex: index}); err != nil {
		return err
	}
	_, err = inst.FPDF_ImportPagesByIndex(&requests.FPDF_ImportPagesByIndex{
		Source: doc.Document, Destination: target, PageIndices: []int{0}, Index: index,
	})
	return err
}

func sourceGeometry(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) (pageGeometry, error) {
	loaded, err := inst.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc, Index: index})
	if err != nil {
		return pageGeometry{}, err
	}
	defer inst.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: loaded.Page})
	return geometry(inst, requests.Page{ByReference: &loaded.Page})
}
