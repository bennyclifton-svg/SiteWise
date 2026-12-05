package markup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"math"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/signintech/gopdf"
)

// The fallbacks, for a page PDFium cannot write in place. Each makes a new
// one-page PDF of the page as displayed (no rotation, origin at zero); the
// marks are then drawn on it by the same PDFium code as in place, so the
// drawing rules live in one place.
//
// templatePage: gopdf's ImportPage (gofpdi) carries the page over as a form
// XObject, so it stays vector. flattenPage: PDFium renders the page to an
// image and gopdf sets it as the page; the drawing is no longer vector.

// templatePage brings source page pageNo (1-based) over through gofpdi.
// gofpdi reads its boxes from a document's first page, so the page is first
// copied out on its own.
func templatePage(inst pdfium.Pdfium, src references.FPDF_DOCUMENT, index int, g pageGeometry) (out []byte, err error) {
	single, err := singlePage(inst, src, index)
	if err != nil {
		return nil, err
	}
	// gofpdi panics on some modern PDFs.
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("gopdf could not import the page: %v", r)
		}
	}()
	w, h := g.displaySize()
	gp := &gopdf.GoPdf{}
	gp.Start(gopdf.Config{PageSize: gopdf.Rect{W: w, H: h}})
	gp.AddPage()
	rs := io.ReadSeeker(bytes.NewReader(single))
	tpl := gp.ImportPageStream(&rs, 1, "/CropBox")
	if tpl < 0 {
		return nil, errors.New("gopdf could not import the page")
	}
	gp.UseImportedTemplate(tpl, 0, 0, w, h)
	var buf bytes.Buffer
	if _, err := gp.WriteTo(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// singlePage copies one page of doc into a PDF of its own.
func singlePage(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) ([]byte, error) {
	made, err := inst.FPDF_CreateNewDocument(&requests.FPDF_CreateNewDocument{})
	if err != nil {
		return nil, err
	}
	defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: made.Document})
	if _, err := inst.FPDF_ImportPagesByIndex(&requests.FPDF_ImportPagesByIndex{
		Source: doc, Destination: made.Document, PageIndices: []int{index},
	}); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if _, err := inst.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{
		Document: made.Document, Flags: requests.SaveFlagNoIncremental, FileWriter: &buf,
	}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// The flattened page's resolution: 150 dpi (text 2 mm high on an A1 sheet
// is about 12 pixels), less on a page so large that 150 dpi would pass
// flattenPixels, never under flattenMinDPI. A page still over flattenPixels
// at flattenMinDPI is not flattened at all (flattenPage refuses it), so the
// floor never takes the image past the cap.
const (
	flattenDPI     = 150
	flattenMinDPI  = 50
	flattenPixels  = 24e6
	flattenQuality = 85
)

func flattenDPIFor(w, h float64) int {
	dpi := float64(flattenDPI)
	if px := (w / 72 * dpi) * (h / 72 * dpi); px > flattenPixels {
		dpi *= math.Sqrt(flattenPixels / px)
	}
	return max(flattenMinDPI, int(dpi))
}

// flattenTooLarge says whether a page of w by h points passes flattenPixels
// even at flattenMinDPI.
func flattenTooLarge(w, h float64) bool {
	return (w/72*flattenMinDPI)*(h/72*flattenMinDPI) > flattenPixels
}

// flattenPage renders source page index to a JPEG and sets it as a page.
func flattenPage(ctx context.Context, inst pdfium.Pdfium, src references.FPDF_DOCUMENT, index int, g pageGeometry) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w, h := g.displaySize()
	if flattenTooLarge(w, h) {
		return nil, fmt.Errorf("%w: the page is %.0f by %.0f points, too large to flatten", ErrCannotMarkUp, w, h)
	}
	loaded, err := inst.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: src, Index: index})
	if err != nil {
		return nil, err
	}
	defer inst.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: loaded.Page})
	rendered, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
		Page: requests.Page{ByReference: &loaded.Page}, DPI: flattenDPIFor(w, h),
	})
	if err != nil {
		return nil, err
	}
	var img bytes.Buffer
	err = jpeg.Encode(&img, rendered.Result.Image, &jpeg.Options{Quality: flattenQuality})
	rendered.Cleanup()
	if err != nil {
		return nil, err
	}
	gp := &gopdf.GoPdf{}
	gp.Start(gopdf.Config{PageSize: gopdf.Rect{W: w, H: h}})
	gp.AddPage()
	holder, err := gopdf.ImageHolderByBytes(img.Bytes())
	if err != nil {
		return nil, err
	}
	if err := gp.ImageByHolder(holder, 0, 0, &gopdf.Rect{W: w, H: h}); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if _, err := gp.WriteTo(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
