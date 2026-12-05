package markup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/goregular"

	"sitewise/internal/identity"
)

// Fixtures are made here with code; no client file is committed.

type fword struct {
	text string
	x, y float64 // gopdf: from the media box's top left, y down, baseline
}

type fpage struct {
	w, h   float64
	rotate int         // clockwise degrees
	crop   *[4]float64 // left, bottom, right, top in user space
	words  []fword
}

// withPDFium runs fn on an instance of filing's pool, released before the
// next Build can take it.
func withPDFium(t *testing.T, fn func(inst pdfium.Pdfium)) {
	t.Helper()
	pool, err := identity.PDFium()
	if err != nil {
		t.Fatal(err)
	}
	inst, err := pool.GetInstanceWithContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	fn(inst)
}

func gopdfDoc(t *testing.T, pages []fpage, protect *gopdf.PDFProtectionConfig) []byte {
	t.Helper()
	gp := &gopdf.GoPdf{}
	cfg := gopdf.Config{PageSize: gopdf.Rect{W: pages[0].w, H: pages[0].h}}
	if protect != nil {
		cfg.Protection = *protect
	}
	gp.Start(cfg)
	if err := gp.AddTTFFontData("go", goregular.TTF); err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		gp.AddPageWithOption(gopdf.PageOption{PageSize: &gopdf.Rect{W: p.w, H: p.h}})
		if err := gp.SetFont("go", "", 14); err != nil {
			t.Fatal(err)
		}
		gp.SetStrokeColor(0, 0, 0)
		gp.SetLineWidth(0.5)
		gp.Line(10, 10, p.w-10, p.h-10)
		for _, w := range p.words {
			gp.SetXY(w.x, w.y)
			if err := gp.Text(w.text); err != nil {
				t.Fatal(err)
			}
		}
	}
	var buf bytes.Buffer
	if _, err := gp.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// makePDF makes the pages, then sets each one's /Rotate and crop box with
// PDFium.
func makePDF(t *testing.T, pages []fpage) []byte {
	t.Helper()
	raw := gopdfDoc(t, pages, nil)
	var out bytes.Buffer
	withPDFium(t, func(inst pdfium.Pdfium) {
		doc, err := inst.OpenDocument(&requests.OpenDocument{File: &raw})
		if err != nil {
			t.Fatal(err)
		}
		defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
		for i, p := range pages {
			loaded, err := inst.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc.Document, Index: i})
			if err != nil {
				t.Fatal(err)
			}
			page := requests.Page{ByReference: &loaded.Page}
			if p.rotate != 0 {
				if _, err := inst.FPDFPage_SetRotation(&requests.FPDFPage_SetRotation{Page: page, Rotate: enums.FPDF_PAGE_ROTATION(p.rotate / 90)}); err != nil {
					t.Fatal(err)
				}
			}
			if p.crop != nil {
				c := p.crop
				if _, err := inst.FPDFPage_SetCropBox(&requests.FPDFPage_SetCropBox{Page: page, Left: float32(c[0]), Bottom: float32(c[1]), Right: float32(c[2]), Top: float32(c[3])}); err != nil {
					t.Fatal(err)
				}
			}
			inst.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: loaded.Page})
		}
		if _, err := inst.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{Document: doc.Document, Flags: requests.SaveFlagNoIncremental, FileWriter: &out}); err != nil {
			t.Fatal(err)
		}
	})
	return out.Bytes()
}

// pageInfo is what PDFium says of a page of a finished PDF: its displayed
// size and a way to map user space onto the display (PDFium's own
// FPDF_PageToDevice, independent of this package's matrices).
type pageInfo struct {
	w, h float64
}

func pdfPages(t *testing.T, pdf []byte) []pageInfo {
	t.Helper()
	var out []pageInfo
	withPDFium(t, func(inst pdfium.Pdfium) {
		doc, err := inst.OpenDocument(&requests.OpenDocument{File: &pdf})
		if err != nil {
			t.Fatal(err)
		}
		defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
		n, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < n.PageCount; i++ {
			s, err := inst.FPDF_GetPageSizeByIndexF(&requests.FPDF_GetPageSizeByIndexF{Document: doc.Document, Index: i})
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, pageInfo{w: float64(s.Size.Width), h: float64(s.Size.Height)})
		}
	})
	return out
}

// toDisplay maps user-space points of page index onto the page as
// displayed, in points, by PDFium's FPDF_PageToDevice at 10 pixels a point.
func toDisplay(t *testing.T, pdf []byte, index int, pts [][2]float64) [][2]float64 {
	t.Helper()
	const scale = 10
	info := pdfPages(t, pdf)[index]
	var out [][2]float64
	withPDFium(t, func(inst pdfium.Pdfium) {
		doc, err := inst.OpenDocument(&requests.OpenDocument{File: &pdf})
		if err != nil {
			t.Fatal(err)
		}
		defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
		loaded, err := inst.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc.Document, Index: index})
		if err != nil {
			t.Fatal(err)
		}
		defer inst.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: loaded.Page})
		for _, p := range pts {
			d, err := inst.FPDF_PageToDevice(&requests.FPDF_PageToDevice{
				Page: requests.Page{ByReference: &loaded.Page}, SizeX: int(math.Round(info.w * scale)), SizeY: int(math.Round(info.h * scale)),
				PageX: p[0], PageY: p[1],
			})
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, [2]float64{float64(d.DeviceX) / scale, float64(d.DeviceY) / scale})
		}
	})
	return out
}

// runs reads every page's text with filing's own extractor.
func runs(t *testing.T, pdf []byte) identity.Text {
	t.Helper()
	text, err := identity.Extract(context.Background(), "pdf", bytes.NewReader(pdf), int64(len(pdf)), identity.Limits{
		MaxBytes: 64 << 20, MaxPages: 100, MaxRuns: 20000,
	})
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// findRun is the run holding token, with its box as displayed.
type found struct {
	text                     string
	page                     int
	left, top, right, bottom float64 // displayed points
}

func findRun(t *testing.T, pdf []byte, token string) found {
	t.Helper()
	for _, r := range runs(t, pdf).Runs {
		if !strings.Contains(r.Text, token) {
			continue
		}
		s := r.Source
		corners := toDisplay(t, pdf, s.Page-1, [][2]float64{{s.X, s.Y}, {s.X + s.Width, s.Y}, {s.X, s.Y + s.Height}, {s.X + s.Width, s.Y + s.Height}})
		f := found{text: r.Text, page: s.Page, left: math.Inf(1), top: math.Inf(1), right: math.Inf(-1), bottom: math.Inf(-1)}
		for _, c := range corners {
			f.left, f.right = math.Min(f.left, c[0]), math.Max(f.right, c[0])
			f.top, f.bottom = math.Min(f.top, c[1]), math.Max(f.bottom, c[1])
		}
		return f
	}
	t.Fatalf("%q is not in the copy's text", token)
	return found{}
}

func hasText(t *testing.T, pdf []byte, token string) bool {
	t.Helper()
	for _, r := range runs(t, pdf).Runs {
		if strings.Contains(r.Text, token) {
			return true
		}
	}
	return false
}

func shape(t *testing.T, v map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func commentMark(t *testing.T, page, number int, at, tip []float64, lines []string, size, pw, ph float64, colour string) Mark {
	t.Helper()
	s := map[string]any{"at": at, "lines": lines, "size": size, "page_w": pw, "page_h": ph, "tip": nil}
	if tip != nil {
		s["tip"] = tip
	}
	return Mark{Page: page, Kind: "comment", Shape: shape(t, s), Body: strings.Join(lines, "\n"), Colour: colour, Number: number}
}

func rectMark(t *testing.T, page int, kind string, rect []float64, width, pw, ph float64, colour string) Mark {
	t.Helper()
	return Mark{Page: page, Kind: kind, Colour: colour, Shape: shape(t, map[string]any{"rect": rect, "width": width, "page_w": pw, "page_h": ph})}
}

func pathMark(t *testing.T, page int, kind string, points [][]float64, width, pw, ph float64, colour string) Mark {
	t.Helper()
	return Mark{Page: page, Kind: kind, Colour: colour, Shape: shape(t, map[string]any{"points": points, "width": width, "page_w": pw, "page_h": ph})}
}

// render draws page index as displayed at one pixel a point (dpi 72 * k).
func render(t *testing.T, pdf []byte, index int, dpi int) *image.RGBA {
	t.Helper()
	var img *image.RGBA
	withPDFium(t, func(inst pdfium.Pdfium) {
		doc, err := inst.OpenDocument(&requests.OpenDocument{File: &pdf})
		if err != nil {
			t.Fatal(err)
		}
		defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
		loaded, err := inst.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc.Document, Index: index})
		if err != nil {
			t.Fatal(err)
		}
		defer inst.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: loaded.Page})
		r, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{Page: requests.Page{ByReference: &loaded.Page}, DPI: dpi})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Cleanup()
		src := r.Result.Image
		img = image.NewRGBA(src.Bounds())
		copy(img.Pix, src.Pix)
	})
	return img
}

// near reports whether a pixel within radius px of (x, y) is close to c.
func near(img *image.RGBA, x, y float64, radius int, c rgb) bool {
	cx, cy := int(math.Round(x)), int(math.Round(y))
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			p := image.Pt(cx+dx, cy+dy)
			if !p.In(img.Bounds()) {
				continue
			}
			if similar(img.RGBAAt(p.X, p.Y), c) {
				return true
			}
		}
	}
	return false
}

func similar(got color.RGBA, want rgb) bool {
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return d(got.R, want.r) < 40 && d(got.G, want.g) < 40 && d(got.B, want.b) < 40
}

func savePNG(t *testing.T, img image.Image, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func within(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s: got %.2f, want %.2f (± %.1f)", what, got, want, tol)
	}
}

func pageText(i int) string { return fmt.Sprintf("PAGEWORD%d", i) }
