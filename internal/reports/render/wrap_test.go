package render

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/goregular"
	"sitewise/internal/reports"
)

// A cell's token wider than its cell, and a long list of email addresses,
// render and terminate: the wrap always makes progress (the tender record
// hung in gopdf's own word wrap on a six-firm tender).
func TestPDFUnbreakableCellsTerminate(t *testing.T) {
	var emails []string
	for i := 0; i < 20; i++ {
		emails = append(emails, fmt.Sprintf("tenders%02d-a-very-long-mailbox-name@firm-%02d-planning.example.com.au", i, i))
	}
	token := strings.Repeat("x", 300)
	cases := map[string][]string{
		"one 300-rune token": {"1", token, "-", "-", "-"},
		"20 emails, spaced":  {"2", strings.Join(emails, ", "), "-", "-", "-"},
		"20 emails, joined":  {"3", strings.Join(emails, ","), strings.Join(emails, ","), token, token},
	}
	for name, row := range cases {
		t.Run(name, func(t *testing.T) {
			s := reports.IssueSnapshot{SchemaVersion: 1, ReportID: "r", VersionID: "v", Kind: reports.KindTenderRecord, Title: "Tender record", ReportingDate: "2026-11-28", RendererVersion: Version,
				Sections: []reports.Section{{ID: "a", Title: "Addenda", Blocks: []reports.Block{
					{ID: "t", Table: &reports.Table{Columns: []string{"No.", "Issued", "Contents", "Sent to", "Acknowledged by"}, Rows: [][]string{row}, Display: "document"}},
					{ID: "p", Text: token + " " + strings.Join(emails, ",")}}}}}
			done := make(chan error, 1)
			go func() {
				_, err := PDFUnlimited(s)
				done <- err
			}()
			select {
			case err := <-done:
				// A single row taller than a page is refused, not drawn: that
				// still terminates.
				if err != nil && !errors.Is(err, ErrOverflow) {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the renderer did not finish")
			}
		})
	}
	// A cell narrower than one glyph still gets a rune a line.
	gp := testPDF(t)
	lines, err := wrap(gp, "abc", -5)
	if err != nil || len(lines) != 3 {
		t.Fatalf("narrow wrap %q %v", lines, err)
	}
	if lines, _ := wrap(gp, "Firm A, Firm B", 1000); len(lines) != 1 || lines[0] != "Firm A, Firm B" {
		t.Fatalf("wide wrap %q", lines)
	}
}

func testPDF(t *testing.T) *gopdf.GoPdf {
	t.Helper()
	gp := &gopdf.GoPdf{}
	gp.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	if err := gp.AddTTFFontData("body", goregular.TTF); err != nil {
		t.Fatal(err)
	}
	if err := gp.SetFont("body", "", BodySize); err != nil {
		t.Fatal(err)
	}
	return gp
}
