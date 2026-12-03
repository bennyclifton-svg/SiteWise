package httpapi

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"sitewise/internal/store"
	"sitewise/internal/tender"
)

// What playing the landing page's examples through chat showed was missing
// (docs/evidence/2026-12-04-landing-examples-played.md). Every firm, title
// and address here is invented.

// A PM names a document by its revision, discipline and kind as much as by
// its title, and gives alternatives with commas.
func TestDocumentsAreFoundByHowAPMNamesThem(t *testing.T) {
	plan := docInfo{Title: "Ground floor plan", Number: "A-101", Kind: "drawing", Discipline: "architect", Revision: "D"}
	old := docInfo{Title: "Landscape masterplan", Number: "L-100", Kind: "drawing", Discipline: "landscape_architect", Revision: "B"}
	for words, want := range map[string]bool{
		"architectural rev D":            true,
		"revision d drawing":             true,
		"request for information, plan":  true, // one alternative is enough
		"request for information, RFI":   false,
		"":                               true,
		"rev B":                          false, // the "b" must stand alone
		"a-101":                          true,
		"architectural drawing revision": true,
	} {
		if got := hasWords(plan.searchText(), words); got != want {
			t.Errorf("%q on the plan: %v", words, got)
		}
	}
	// "d" is in "landscape" and "drawing"; alone it is the revision only.
	if hasWords(old.searchText(), "rev D") || !hasWords(old.searchText(), "landscape architect rev B") {
		t.Errorf("the landscape drawing: %q", old.searchText())
	}
	// The model says "drawings" of the kind "drawing", either way round.
	if !matches("drawing", "drawings") || !matches("drawing", "draw") || matches("drawing", "report") || !matches("", "") || matches("", "report") {
		t.Error("matches is not loose both ways")
	}
}

// A firm is named by its name without the legal ending, or by the role it
// is awarded when one appointed firm holds that role.
func TestNamedAddressesByNameAndRole(t *testing.T) {
	contacts := []store.MailContact{
		{Name: "Civic Pattern Planning Pty Ltd", Email: "office@civicpattern.example", Role: "Town Planner"},
		{Name: "Catchment Works Pty Ltd", Email: "hello@catchment.example", Role: "Civil Engineer"},
		{Name: "Northline Structures", Email: "eng@northline.example", Role: "Structural Engineer"},
		{Name: "Basinworks Engineering", Email: "bids@basinworks.example"},
		{Name: "Axe Pty Ltd", Email: "axe@axe.example"},
	}
	named := func(asked string) string {
		var out []string
		for _, c := range contacts {
			if namedAddresses(asked, contacts)[c.Email] {
				out = append(out, strings.SplitN(c.Email, "@", 2)[0])
			}
		}
		return strings.Join(out, ",")
	}
	for asked, want := range map[string]string{
		"Send the set to Civic Pattern Planning and Catchment Works.": "office,hello",
		"Send it to the planner and the civil engineer":               "office,hello",
		// "engineer" is two firms' role, so it names neither.
		"Send it to the engineer": "",
		// A role is said as a whole word, and an invited firm has none.
		"Send the planners' list to Basinworks Engineering": "bids",
		// A name without its legal ending counts only from four letters.
		"Take an axe to it": "",
		"Send it to them":   "",
	} {
		if got := named(asked); got != want {
			t.Errorf("%q named %q, want %q", asked, got, want)
		}
	}
}

// A count the model wrote as text is the number it is; anything else is
// left for the row's own check.
func TestWholeNumberAndClipWords(t *testing.T) {
	if wholeNumber(" 3 ") != 3 || wholeNumber("three") != "three" || wholeNumber(2.0) != 2.0 || wholeNumber(nil) != nil {
		t.Error("wholeNumber")
	}
	if got := clipWords("Five days of wet weather", 120); got != "Five days of wet weather" {
		t.Errorf("short text was cut: %q", got)
	}
	if got := clipWords("Five days of wet weather stopped the slab pour", 20); got != "Five days of wet…" {
		t.Errorf("cut %q", got)
	}
}

func view(id, filename, number, supersedes string, fields ...string) store.DocumentView {
	v := store.DocumentView{ID: id, Filename: filename, Number: number, Status: store.StatusFiled, SupersedesID: supersedes}
	for i := 0; i+1 < len(fields); i += 2 {
		v.Fields = append(v.Fields, store.FieldView{Field: fields[i], Value: fields[i+1]})
	}
	return v
}

// "Attach the drawings and reports" is every current filed document of
// those kinds; "our RFT" is the one filed document so named.
func TestTenderSetByKindAndOwnDocumentByName(t *testing.T) {
	views := []store.DocumentView{
		view("11111111-aaaa-4aaa-8aaa-000000000001", "A-100.pdf", "A-100", "", "kind", "drawing", "title", "Site plan"),
		view("11111111-aaaa-4aaa-8aaa-000000000002", "A-100 rev B.pdf", "A-100", "11111111-aaaa-4aaa-8aaa-000000000001", "kind", "drawing", "title", "Site plan"),
		view("11111111-aaaa-4aaa-8aaa-000000000003", "Geotech.pdf", "GEO-001", "", "kind", "report", "title", "Geotechnical report"),
		view("11111111-aaaa-4aaa-8aaa-000000000004", "RFT.pdf", "RFT-001", "", "kind", "tender_document", "title", "Request for tender - Main works"),
		{ID: "11111111-aaaa-4aaa-8aaa-000000000005", Filename: "Held.pdf", Status: "held", Fields: []store.FieldView{{Field: "kind", Value: "drawing"}}},
	}
	if got := kindList([]any{"Drawing", "report, schedule"}); strings.Join(got, "|") != "drawing|report|schedule" {
		t.Errorf("kinds %v", got)
	}
	if got := kindList("drawings"); len(got) != 1 || got[0] != "drawings" {
		t.Errorf("one kind as text: %v", got)
	}
	// The superseded revision and the held document are left out.
	if got := currentOfKind(views, "drawings"); len(got) != 1 || got[0] != views[1].ID {
		t.Errorf("drawings %v", got)
	}
	if got := currentOfKind(views, "specification"); len(got) != 0 {
		t.Errorf("specifications %v", got)
	}
	for ref, want := range map[string]string{
		"request for tender": views[3].ID,
		"RFT-001":            views[3].ID,
		views[2].ID:          views[2].ID,
		"11111111-aaaa":      "", // five documents begin so: refused, not guessed
		"site plan":          views[1].ID,
		"bill of quantities": "",
		"report, plan":       "", // two documents: refused
	} {
		got, err := tenderDocumentRef(views, ref)
		if got != want || (want == "") != (err != nil) {
			t.Errorf("%q: %q %v", ref, got, err)
		}
	}
}

// Chat names a tender's column, line and add or sub by the short ids its
// read printed; "new" is the add or sub the same apply makes.
func TestTenderEditsTakeTheReadsShortIds(t *testing.T) {
	column, line, adj := "aaaaaaaa-1111-4111-8111-111111111111", "bbbbbbbb-2222-4222-8222-222222222222", "cccccccc-3333-4333-8333-333333333333"
	table := &store.TenderTable{
		Columns:     []store.TenderColumn{{SubmissionID: column, Lines: []tender.Line{{ID: line}}}},
		Adjustments: []store.TenderAdjustment{{ID: adj}},
	}
	ops := []store.TenderOp{
		{Op: tender.Op{Op: "set_adjustment_amount", Submission: column[:8]}, Adjustment: store.NewAdjustment},
		{Op: tender.Op{Op: "apply_adjustment", Submission: column}, Adjustment: adj[:8]},
		{Op: tender.Op{Op: "take_out_line", Line: line[:8]}},
	}
	if err := wholeTenderRefs(table, ops); err != nil {
		t.Fatal(err)
	}
	if ops[0].Submission != column || ops[0].Adjustment != store.NewAdjustment || ops[1].Adjustment != adj || ops[2].Line != line {
		t.Fatalf("%+v", ops)
	}
	bad := []store.TenderOp{{Op: tender.Op{Op: "apply_adjustment", Submission: column}}, {Op: tender.Op{Op: "apply_adjustment", Submission: "dddddddd"}}}
	var refused *opError
	if err := wholeTenderRefs(table, bad); !errors.As(err, &refused) || refused.Index != 1 || refused.Field != "submission" {
		t.Fatalf("an unknown column: %v", err)
	}

	// A switch written as the word is the switch; an unknown field is
	// still refused.
	fields, _ := json.Marshal(map[string]any{"package": "p", "op": "apply_adjustment", "applied": "true", "checked": "No"})
	e, err := decodeTender(opCall{Fields: fields})
	if err != nil || e.Applied == nil || !*e.Applied || e.Checked == nil || *e.Checked {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := decodeTender(opCall{Fields: json.RawMessage(`{"package":"p","op":"apply_adjustment","apply":true}`)}); err == nil {
		t.Fatal("an unknown field was taken")
	}
}
