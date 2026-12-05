package reports

import (
	"strings"
	"testing"
)

func designTableIDs(sections []Section) string {
	var ids []string
	for _, s := range sections {
		if s.ID != "design" {
			continue
		}
		for _, b := range s.Blocks {
			if b.Table != nil && b.Table.ID != "" {
				ids = append(ids, b.Table.ID)
			}
		}
	}
	return strings.Join(ids, " ")
}

// The comments table is in 06 only with a comment flagged since the last
// issue; one flagged before it is last period's, and with none the section
// is exactly as before.
func TestNotesTableThisPeriodOnly(t *testing.T) {
	in := goldenInput()
	in.Previous = &MonthlyPrevious{Number: 1, Date: "2026-09-30"}
	plain, err := AssembleMonthly(in, goldenTitles, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := designTableIDs(plain)
	if strings.Contains(before, "notes") {
		t.Fatalf("no notes, yet design has %q", before)
	}

	in.Golden.Notes = []GoldenNote{{MarkID: "m-old", Document: "A-100 Site plan", Body: "Old note.", Flagged: "2026-09-30"}}
	old, _ := AssembleMonthly(in, goldenTitles, nil)
	if got := designTableIDs(old); got != before {
		t.Fatalf("a note flagged on the last issue day shows: %q", got)
	}

	in.Golden.Notes = append(in.Golden.Notes, GoldenNote{MarkID: "m1", Document: "A-101 Rev C Ground floor plan", Body: "Show the setback.", Flagged: "2026-10-04"})
	with, _ := AssembleMonthly(in, goldenTitles, nil)
	tb := tableByID(t, with, "notes")
	if got := rowText(tb); got != "A-101 Rev C Ground floor plan|Show the setback." {
		t.Fatalf("notes:\n%s", got)
	}
	if tb.Meta[0].Key != "note:m1" || tb.Meta[0].Kind != RowRecord {
		t.Fatalf("note row %+v", tb.Meta[0])
	}
	if strings.Join(tb.Columns, "|") != "Document|Note" {
		t.Fatalf("columns %v", tb.Columns)
	}
	if got := designTableIDs(with); got != strings.Replace(before, "design", "design notes", 1) {
		t.Fatalf("design tables %q, before %q", got, before)
	}
}
