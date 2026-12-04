package httpapi

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"sitewise/internal/reports"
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

// A register row is the PM's own or with someone else. Chat sent both for an
// RFI raised to a firm: the card said "yours" and the register showed the
// firm. The card now names who it is with, and both together are refused
// before the card is made.
func TestRegisterCardSaysWhoTheRowIsWith(t *testing.T) {
	card := registerAddLine
	for want, f := range map[string]map[string]any{
		`Add an RFI "Deep soil" to the register, with Axis Studio Pty Ltd, due 11 December 2026.`: {"kind": "rfi", "title": "Deep soil", "owner_text": "Axis Studio Pty Ltd", "target_date": "2026-12-11"},
		`Add an action "Chase Axis" to the register, yours.`:                                      {"kind": "action", "title": "Chase Axis", "owner": "me"},
		`Add a letter "Council's request" to the register.`:                                       {"kind": "letter", "title": "Council's request"},
	} {
		if got, err := card(f); err != nil || got != want {
			t.Errorf("card %q (%v), want %q", got, err, want)
		}
	}
	both := map[string]any{"kind": "rfi", "title": "Deep soil", "owner": "me", "owner_text": "Axis Studio Pty Ltd"}
	var refused *opError
	if _, err := card(both); !errors.As(err, &refused) || refused.Field != "owner" {
		t.Errorf("both on a card: %v", err)
	}
	if err := ownRow(opActor{UserID: "u"}, both); !errors.As(err, &refused) || refused.Field != "owner" {
		t.Errorf("both when applied: %v", err)
	}
}

// Chat sent two documents as one string of ids. Ids are split; a title with
// a comma of its own is one reference.
func TestRefListSplitsIdsOnly(t *testing.T) {
	for _, c := range []struct {
		in   any
		want []string
	}{
		{"38c1f2a4,bf10583b", []string{"38c1f2a4", "bf10583b"}},
		{"38c1f2a4, 0f3c1b9e-7a55-4c0e-9d6b-2f1a8e4c7b10", []string{"38c1f2a4", "0f3c1b9e-7a55-4c0e-9d6b-2f1a8e4c7b10"}},
		{"Acoustic report, revision B", []string{"Acoustic report, revision B"}},
		{[]any{"38c1f2a4", " bf10583b "}, []string{"38c1f2a4", "bf10583b"}},
		{" ", nil},
	} {
		if got := refList(c.in); !slices.Equal(got, c.want) {
			t.Fatalf("refList(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

// Played, the card for an add or sub printed the operation's description
// and the column's id three times. It names the add, the amount and the
// firm; an edit it has no words for keeps the card's own.
func TestAddOrSubCardNamesTheFirm(t *testing.T) {
	label, amount, yes, stands := "Rainwater tanks", "38500", true, int64(38000000)
	for _, c := range []struct {
		op   store.TenderOp
		want string
	}{
		{store.TenderOp{Op: tender.Op{Op: "add_adjustment", Label: &label}}, `Add "Rainwater tanks" to the comparison as an add or sub.`},
		// The sum with the add is Go's, so chat never adds it up.
		{store.TenderOp{Op: tender.Op{Op: "set_adjustment_amount", Amount: &amount}, Adjustment: store.NewAdjustment}, "Price it at $38,500 for Peel Plumbing Pty Ltd: $380,000 like for like as it stands, $418,500 with it. Like for like the order is then Coastline Hydraulics Pty Ltd $412,000, Peel Plumbing Pty Ltd $418,500, Tidewater Plumbing Services Pty Ltd $455,000."},
		// An add the firm already carries is in the sum as it stands.
		{store.TenderOp{Op: tender.Op{Op: "set_adjustment_amount", Amount: &amount}, Adjustment: "3f2a"}, "Price it at $38,500 for Peel Plumbing Pty Ltd."},
		{store.TenderOp{Op: tender.Op{Op: "apply_adjustment"}, Applied: &yes}, "Count it in Peel Plumbing Pty Ltd's like-for-like sum. The quoted price stays as quoted."},
		{store.TenderOp{Op: tender.Op{Op: "move_line"}}, ""},
	} {
		others := []firmSum{{"Tidewater Plumbing Services Pty Ltd", 45500000}, {"Coastline Hydraulics Pty Ltd", 41200000}}
		if got := tenderCardWords(c.op, "Peel Plumbing Pty Ltd", &stands, others); got != c.want {
			t.Errorf("%s: %q, want %q", c.op.Op.Op, got, c.want)
		}
	}
	// A firm with no sum leaves no order to give, only the firm's own sum.
	op := store.TenderOp{Op: tender.Op{Op: "set_adjustment_amount", Amount: &amount}, Adjustment: store.NewAdjustment}
	if got, want := tenderCardWords(op, "Peel Plumbing Pty Ltd", &stands, nil), "Price it at $38,500 for Peel Plumbing Pty Ltd: $380,000 like for like as it stands, $418,500 with it."; got != want {
		t.Errorf("no order: %q, want %q", got, want)
	}
}

// Played, a reminder "in five days" was added with its title alone: the
// line says whose it is and the date it falls due.
func TestRegisterAddedSaysTheDueDate(t *testing.T) {
	for _, c := range []struct {
		f    map[string]any
		want string
	}{
		{map[string]any{"title": "Check for the EOT claim", "owner_user_id": "u", "target_date": "2026-12-09"}, `Added "Check for the EOT claim" to the register, yours, due 9 December 2026.`},
		{map[string]any{"title": "Rain stopped the slab pour"}, `Added "Rain stopped the slab pour" to the register.`},
	} {
		if got := registerAdded(c.f); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

// Played, the brief read "Forecast final cost 19928500 is over the total
// budget 19860000 by 68500": its amounts are said as dollars.
func TestBriefSaysAmountsAsDollars(t *testing.T) {
	l, ok := attentionLine([]reports.AttentionItem{{Rule: reports.RuleForecastOver, Source: "Cost Plan", Count: 1,
		Words: "Forecast final cost %s is over the total budget %s by %s",
		Figures: []reports.AttentionFigure{{Label: "Forecast final cost", Amount: "19928500.00"}, {Label: "Total budget", Amount: "19860000.00"},
			{Label: "Forecast less budget", Amount: "68500.00"}}}})
	want := "Forecast final cost $19,928,500 is over the total budget $19,860,000 by $68,500."
	if !ok || l.Text != want || l.say != want || l.Go != "costs" {
		t.Fatalf("%+v", l)
	}
}

// Played, chat sent a register row's documents and an RFI's firm, and both
// refusals said documents go with a response. Each now says what it is.
func TestRegisterFieldRefusalsSayWhatTheyAre(t *testing.T) {
	var e *opError
	if err := registerBodyFits(map[string]any{"kind": "rfi", "documents": []any{"d1"}}); !errors.As(err, &e) || !strings.Contains(e.Message, "attached once it is added") {
		t.Fatalf("documents: %v", err)
	}
	if err := registerBodyFits(map[string]any{"kind": "notice", "colour": "red"}); !errors.As(err, &e) || strings.Contains(e.Message, "Documents") || e.Field != "colour" {
		t.Fatalf("another field: %v", err)
	}
}
