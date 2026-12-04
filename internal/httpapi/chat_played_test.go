package httpapi_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"sitewise/internal/delivery"
	"sitewise/internal/llm"
	psample "sitewise/internal/proposals/sample"
	"sitewise/internal/store"
	tsample "sitewise/internal/tender/sample"
)

// The landing page's examples, played through chat, sent operations in
// shapes the screens never send
// (docs/evidence/2026-12-04-landing-examples-played.md). These hold the
// fixes. Every firm, document and figure is invented.

// An EOT claim as chat sends it: its days as text, a cause and no title.
// A decision recorded by an edit assesses the claim, so its days count
// toward the date after EOTs instead of sitting on an open row.
func TestEOTClaimAsChatSendsIt(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "EOT from chat")
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	claim := func() delivery.Item {
		t.Helper()
		m.getJSON(t, "/api/projects/"+project+"/delivery", &view)
		if len(view.Items) != 1 {
			t.Fatalf("%d items on the register", len(view.Items))
		}
		return view.Items[0]
	}
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "eot_claim", "raised_by": "Ironbark Constructions",
		"received_on": "2026-11-23", "days_claimed": "5", "cause": "Five days of wet weather stopped the slab pour."}))
	added := claim()
	if e := delivery.EOT(added.Content); added.Title != "Five days of wet weather stopped the slab pour." || e.DaysClaimed == nil || *e.DaysClaimed != 5 || added.Status != "open" {
		t.Fatalf("added %q, %s, %+v", added.Title, added.Status, e)
	}
	// Days that are not a number are still refused, in plain words.
	if r := m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "EOT-1", "days_claimed": "a week"})); r.Message == "" || strings.Contains(r.Message, "unmarshal") {
		t.Fatalf("days as words: %+v", r)
	}
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "EOT-1", "outcome": "granted_in_part", "days_granted": "3", "reasons": "Two days were not critical."}))
	decided := claim()
	if r := delivery.EOT(decided.Content).Result; decided.Status != "assessed" || r == nil || r.DaysGranted == nil || *r.DaysGranted != 3 {
		t.Fatalf("decided: %s %+v", decided.Status, r)
	}
	if a.jevHits.Load() != 0 {
		t.Fatal("a register write called Jev")
	}
}

// A notice of delay holds no number of days. Chat sent one, the card was
// prepared, and the press failed with Go's decoding error. It is refused
// when sent, in plain words, and the notice without it is named by its cause.
func TestDelayNoticeAsChatSendsIt(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Notice from chat")
	notice := map[string]any{"kind": "delay_notice", "direction": "in", "raised_by": "Ironbark Building Group", "received_on": "2026-12-04",
		"cause": "Rain stopped the slab pour for two days", "days_claimed": "2"}
	r := m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", notice))
	if r.Field != "days_claimed" || !strings.Contains(r.Message, "Notice of delay rows have no days_claimed") || strings.Contains(r.Message, "unknown field") {
		t.Fatalf("days on a notice: %+v", r)
	}
	delete(notice, "days_claimed")
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", notice))
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	m.getJSON(t, "/api/projects/"+project+"/delivery", &view)
	if len(view.Items) != 1 || view.Items[0].Title != "Rain stopped the slab pour for two days" || delivery.DelayNotice(view.Items[0].Content).RaisedBy != "Ironbark Building Group" {
		t.Fatalf("the notice: %+v", view.Items)
	}
	// A letter has words, not a cause; an EOT claim has no body.
	for kind, field := range map[string]string{"letter": "cause", "eot_claim": "body"} {
		if r := m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", map[string]any{"kind": kind, field: "words"})); r.Field != field {
			t.Fatalf("%s with %s: %+v", kind, field, r)
		}
	}
}

// Which of three tender sums is lowest is Go's arithmetic, named and in
// order, with how far each is above the lowest.
func TestCalcRanksTheLowest(t *testing.T) {
	ta := newToolApp(t)
	ta.reply = func([]string) llm.Turn { return llm.Turn{Text: "ok"} }
	ta.run(t, "Which is lowest: Redgum at $9,500,000, Ironbark at $9,340,000 or Calderline at $9,460,000?",
		tool("calc", map[string]any{"op": "lowest", "values": []string{"9500000", "9340000", "9460000"}, "names": []string{"Redgum", "Ironbark", "Calderline"}}),
		tool("calc", map[string]any{"op": "lowest", "values": []string{"9500000", "9340000"}, "names": []string{"Redgum"}}),
		tool("calc", map[string]any{"op": "lowest", "values": []string{"9500000", "9,999,999"}}))
	if want := "Lowest first: Ironbark $9,340,000; Calderline $9,460,000 ($120,000 above the lowest); Redgum $9,500,000 ($160,000 above the lowest)."; !strings.HasPrefix(ta.results[0], want) {
		t.Errorf("ranked: %s", ta.results[0])
	}
	if !strings.Contains(ta.results[1], "one name for each value") || !strings.Contains(ta.results[2], "is not in the PM's message") {
		t.Errorf("refusals: %q", ta.results[1:])
	}
}

// A PM names a directory firm by the first words of its name. One firm so
// named is that firm; two leave the name as typed, as the screen sends it.
func TestInviteByTheSpokenName(t *testing.T) {
	f := newTenderFixture(t, 0)
	ctx := context.Background()
	for _, name := range []string{"Basinworks Engineering Pty Ltd", "Flowmark Civil", "Flowmark Hydraulics"} {
		if _, err := f.a.store.CreateFirm(ctx, f.m.orgID, store.FirmFields{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	f.m.ops(t, f.project, "procurement", http.StatusOK,
		op("procurement.invite_firm", map[string]any{"package": f.pkg, "name": "Basinworks"}),
		op("procurement.invite_firm", map[string]any{"package": f.pkg, "name": "Flowmark"}))
	board := f.m.plainRead(t, f.project, "procurement")
	if !strings.Contains(board, "Basinworks Engineering Pty Ltd | invited") || !strings.Contains(board, "Flowmark | invited") {
		t.Fatalf("the row:\n%s", board)
	}
	if firms, err := f.a.store.ReadFirms(ctx, f.m.orgID, "basinworks"); err != nil || len(firms) != 1 {
		t.Fatalf("a second Basinworks was made: %+v %v", firms, err)
	}
	// "Flowmark" is the firm called exactly that, though two more on the row
	// hold the word; words alone that two firms hold name neither.
	f.m.ops(t, f.project, "procurement", http.StatusOK,
		op("procurement.invite_firm", map[string]any{"package": f.pkg, "name": "Flowmark Civil"}),
		op("procurement.remove_invitation", map[string]any{"package": f.pkg, "firm": "Flowmark"}))
	if board := f.m.plainRead(t, f.project, "procurement"); strings.Contains(board, "Flowmark | invited") || !strings.Contains(board, "Flowmark Civil | invited") {
		t.Fatalf("the firm called exactly Flowmark was not the one removed:\n%s", board)
	}
	f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.invite_firm", map[string]any{"package": f.pkg, "name": "Flowmark Hydraulics"}))
	if r := f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.remove_invitation", map[string]any{"package": f.pkg, "firm": "Flowmark"})); r.Field != "firm" {
		t.Fatalf("words two firms hold: %+v", r)
	}
}

// "On our RFT: attach the drawings and reports": the own document by words
// of its name and the tender set by filing kind, with no ids from a read.
func TestChatAssemblesByKindAndByName(t *testing.T) {
	f := newTenderFixture(t, 1)
	own := f.doc(t, f.m, f.project, "Request for tender - Planning.pdf", "RFT-001", "A", []byte("%PDF own request"))
	report := f.doc(t, f.m, f.project, "Geotechnical report.pdf", "GEO-001", "A", []byte("%PDF geotech"))
	f.m.correct(t, f.docs[0], "kind", "drawing", http.StatusOK)
	f.m.correct(t, f.docs[1], "kind", "drawing", http.StatusOK)
	f.m.correct(t, report, "kind", "report", http.StatusOK)
	f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{"package": f.pkg, "documents": []string{}}))

	set := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{
		"package": f.pkg, "tender_document": "request for tender", "add_kinds": []string{"drawings", "report"}}))
	s := f.sheet(t)
	got, want := append([]string{}, s.Particulars.DocumentIDs...), []string{own, f.docs[0], f.docs[1], report}
	sort.Strings(got)
	sort.Strings(want)
	if set.ChangeID == "" || s.Particulars.RequestKind != store.RequestOwnDocument || s.Particulars.RequestDocument == nil || s.Particulars.RequestDocument.ID != own ||
		strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("set %+v: %+v", set, s.Particulars)
	}
	// A kind nothing is filed as, and a name two documents hold, are refused
	// and change nothing.
	for name, fields := range map[string]map[string]any{
		"a kind with no document":   {"package": f.pkg, "add_kinds": []string{"specification"}},
		"a name two documents hold": {"package": f.pkg, "tender_document": "plan, section"},
		"a name no document holds":  {"package": f.pkg, "tender_document": "bill of quantities"},
	} {
		if r := f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.set_tender", fields)); r.Message == "" {
			t.Fatalf("%s accepted: %+v", name, r)
		}
	}
	if after := f.sheet(t); len(after.Particulars.DocumentIDs) != 4 || after.Particulars.RequestDocument.ID != own {
		t.Fatalf("a refused edit changed the tender: %+v", after.Particulars)
	}
	f.m.undo(t, f.project, set.ChangeID, http.StatusOK)
	if undone := f.sheet(t); len(undone.Particulars.DocumentIDs) != 0 {
		t.Fatalf("undo left %v", undone.Particulars.DocumentIDs)
	}
}

// "Write the civil engineer's RFP, invite these firms, close in two weeks"
// on a project with no civil row yet. Chat prepared the firms and the
// closing against a package that had no id, and the press was refused. One
// card now does it: the later operations name the package by its discipline.
func TestTenderOnANewDisciplineIsOneCard(t *testing.T) {
	calls := []map[string]any{
		op("procurement.start_tender", map[string]any{"discipline": "consultant.civil"}),
		op("procurement.invite_firm", map[string]any{"package": "consultant.civil", "name": "Catchment Works"}),
		op("procurement.invite_firm", map[string]any{"package": "consultant.civil", "name": "Basinworks"}),
		op("procurement.set_tender", map[string]any{"package": "consultant.civil", "closes_on": "2099-12-18"}),
	}
	_, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return applyCall("procurement", true, calls...) })
	card := cardOf(t, m.chat(t, project, "", "Start the civil tender, invite Catchment Works and Basinworks, and close it on 2099-12-18."), "prepared")
	if len(card.Card.Lines) != 4 || strings.Contains(m.plainRead(t, project, "procurement"), "Catchment Works") {
		t.Fatalf("the card %+v; nothing is made before the click", card.Card)
	}
	// Played, the card printed each operation's description and its field
	// names. It reads as the PM would say it.
	want := []string{"Start the tender for Civil. It sends nothing.", "Invite Catchment Works to Civil.", "Invite Basinworks to Civil.",
		"Set the Civil tender: closes Friday 18 December 2099 at 5:00 pm."}
	if !slices.Equal(card.Card.Lines, want) {
		t.Fatalf("the card reads %q, want %q", card.Card.Lines, want)
	}
	if status, body := m.text(t, http.MethodPost, "/api/projects/"+project+"/chat/prepared/"+card.Card.Prepared+"/apply", []byte(`{}`)); status != http.StatusOK {
		t.Fatalf("the click: %d %s", status, body)
	}
	var pkgs struct {
		Items []struct {
			ID           string `json:"id"`
			DisciplineID string `json:"discipline_id"`
		} `json:"items"`
	}
	m.getJSON(t, "/api/projects/"+project+"/packages", &pkgs)
	if len(pkgs.Items) != 1 || pkgs.Items[0].DisciplineID != "consultant.civil" {
		t.Fatalf("packages: %+v", pkgs.Items)
	}
	var s store.TenderSheet
	m.getJSON(t, "/api/projects/"+project+"/packages/"+pkgs.Items[0].ID+"/tender", &s)
	board := m.plainRead(t, project, "procurement")
	// 5 pm in Sydney, the default, is the same day in UTC.
	if !s.Tender.HasTender || s.Tender.ClosesAt == nil || s.Tender.ClosesAt.UTC().Format("2006-01-02") != "2099-12-18" ||
		!strings.Contains(board, "Catchment Works | invited") || !strings.Contains(board, "Basinworks | invited") {
		t.Fatalf("the tender %+v %+v\n%s", s.Tender, s.Particulars, board)
	}
	// A discipline no package holds names nothing.
	if r := m.ops(t, project, "procurement", http.StatusUnprocessableEntity, op("procurement.invite_firm", map[string]any{"package": "consultant.structural", "name": "Nobody"})); r.Field != "package" {
		t.Fatalf("a discipline with no package: %+v", r)
	}
	// A tender document no filed document is named by is refused when the
	// card would be prepared, not when the PM presses it.
	calls = []map[string]any{
		op("procurement.start_tender", map[string]any{"discipline": "consultant.structural"}),
		op("procurement.set_tender", map[string]any{"package": "consultant.structural", "tender_document": "request for tender"}),
	}
	for _, e := range m.chat(t, project, "", "Start the structural tender on our request for tender.") {
		if e.Type == "prepared" || e.Answer != nil && !strings.Contains(e.Answer.Text, "give report") {
			t.Fatalf("a card whose press would be refused: %+v %+v", e.Card, e.Answer)
		}
	}
}

// A date calc worked out is printed in an answer as a PM reads a date; the
// tool's own result keeps the ISO date an operation takes.
func TestCalcDatePrintsAsAPMReadsIt(t *testing.T) {
	ta := newToolApp(t)
	ta.reply = func(results []string) llm.Turn {
		tag := results[0][strings.LastIndex(results[0], "[")+1 : strings.LastIndex(results[0], "]")]
		return llm.Turn{Text: "Completion moves to {" + tag + "}."}
	}
	events := ta.run(t, "Completion is 2027-06-15. What is it 3 days later?",
		tool("calc", map[string]any{"op": "add_days", "date": "2027-06-15", "span": "3 days"}))
	if !strings.Contains(ta.results[0], "= 2027-06-18 [f") {
		t.Fatalf("the result: %s", ta.results[0])
	}
	for _, e := range events {
		if e.Answer != nil {
			if e.Answer.Text != "Completion moves to 18 June 2027." || e.Answer.Unchecked != 0 {
				t.Fatalf("the answer: %+v", e.Answer)
			}
			return
		}
	}
	t.Fatal("no answer")
}

// Chat put a documents list on an RFI it was adding. The card was made, and
// the press failed with "Invalid body". A field the register has no place
// for is now refused by name, before any card; and a package may be named
// as the outline prints it, with its firms after a colon.
func TestRegisterRowIsCheckedBeforeItsCard(t *testing.T) {
	calls := []map[string]any{op("delivery.add", map[string]any{"kind": "rfi", "title": "Council's request", "owner": "me", "documents": []string{"bee5d09e"}})}
	_, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return applyCall("delivery", true, calls...) })
	for _, e := range m.chat(t, project, "", "Register council's request.") {
		if e.Card != nil || e.Answer != nil && !strings.Contains(e.Answer.Text, "A new register row takes no documents") {
			t.Fatalf("a card whose press would be refused: %+v %+v", e.Card, e.Answer)
		}
	}
	if r := m.ops(t, project, "delivery", http.StatusUnprocessableEntity, calls...); r.Field != "documents" || strings.Contains(strings.ToLower(r.Message), "invalid body") {
		t.Fatalf("from the screen's route: %+v", r)
	}
	var row struct {
		ID string `json:"id"`
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/procurement/rows", []byte(`{"discipline_id":"consultant.architect"}`), http.StatusCreated, &row)
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Deep soil", "package": "Architect: Axis Studio Pty Ltd"}))
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	m.getJSON(t, "/api/projects/"+project+"/delivery", &view)
	if len(view.Items) != 1 || view.Items[0].PackageID != row.ID {
		t.Fatalf("the RFI's package: %+v", view.Items)
	}
}

// Chat sent "respond" in area delivery and "send" in area mail, and both
// were refused as unknown, which ended the turn. The batch names the area,
// so a name without it is that area's operation.
func TestOperationNamedWithoutItsArea(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Short names")
	done := m.ops(t, project, "delivery", http.StatusOK, map[string]any{"op": "add", "fields": map[string]any{"kind": "action", "title": "Chase the surveyor"}})
	if len(done.Results) != 1 || done.Results[0].Op != "delivery.add" {
		t.Fatalf("the short name: %+v", done)
	}
	// A name no area holds is still refused, and so is another area's.
	for _, name := range []string{"nothing", "add_line"} {
		if r := m.ops(t, project, "delivery", http.StatusUnprocessableEntity, map[string]any{"op": name, "fields": map[string]any{}}); r.Field != "op" {
			t.Fatalf("%s: %+v", name, r)
		}
	}
}

// Played, the card for assessing a claim repeated the operation's own
// description once a row, with row ids. It says each row by its printed
// label, the amount to date and the reason; retention in the PM's dollars.
func TestAssessCardSaysTheRowInWords(t *testing.T) {
	p := newPlanFixture(t)
	pkg, _, _ := liveContract(t, p.m, p.project)
	raw, err := os.ReadFile("../invoices/testdata/claim-pc04.md")
	if err != nil {
		t.Fatal(err)
	}
	p.m.call(t, http.MethodPost, "/api/projects/"+p.project+"/invoices?name=pc04.md&kind=progress_claim&package="+pkg, raw, http.StatusCreated, nil)
	p.m.waitInvoices(t, p.project, 1)
	p.next("claims",
		op("claims.accept_claimed", map[string]any{"claim": "PC-04"}),
		op("claims.assess", map[string]any{"claim": "PC-04", "row": "Superstructure", "assessed_to_date": "13000", "reason": "Half the frame is up."}),
		op("claims.assess", map[string]any{"claim": "PC-04", "retention_hold": "1650"}))
	var lines []string
	for _, e := range p.m.chat(t, p.project, "", "Accept PC-04 as claimed, except superstructure at $13,000: half the frame is up. Hold $1,650 retention.") {
		if e.Type == "prepared" {
			lines = append(lines, e.Card.Lines...)
		}
	}
	got := strings.Join(lines, "\n")
	for _, want := range []string{
		"Assess Superstructure on claim PC-04: $13,000 to date (Half the frame is up).",
		"Hold $1,650 retention on claim PC-04.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the card lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Type what the PM assesses") {
		t.Errorf("the card prints the operation's description:\n%s", got)
	}
}

// "Add $38,500 for the tanks and compare the three again", played, applied
// the add and compared nothing. The order after an add or sub is Go's and
// comes back with the change.
func TestAppliedAddSaysTheOrder(t *testing.T) {
	_, m, project, base, labels := tenderSetup(t, withTender(tsample.Model{}, tinyRender))
	m.modelSwitch(t, true, http.StatusOK)
	low := m.dropTender(t, base, "Invented Planning Pty Ltd", labels)
	m.waitTender(t, base, low, "read")
	// A second firm has its own ABN, or its tender would replace the first.
	lines := []psample.Line{{Label: "Zebra crossing study", Cents: 50000}}
	for _, l := range labels {
		lines = append(lines, psample.Line{Label: l, Cents: 100000})
	}
	var up struct {
		SubmissionID string `json:"submission_id"`
	}
	pdf := psample.PDF(psample.Proposal{Firm: "Invented Surveying Pty Ltd", ABN: "53004085616", Email: "office@surveying.test", Lines: lines})
	m.call(t, http.MethodPost, base+"/submissions?name="+url.QueryEscape("Fee proposal (Invented Surveying Pty Ltd).pdf"), pdf, http.StatusCreated, &up)
	m.waitTender(t, base, up.SubmissionID, "read")
	pkg := base[strings.LastIndex(base, "/")+1:]
	out := m.ops(t, project, "procurement", http.StatusOK,
		op("procurement.tender", map[string]any{"package": pkg[:8], "op": "add_adjustment", "label": "Zebra crossing study left out"}),
		op("procurement.tender", map[string]any{"package": pkg[:8], "op": "set_adjustment_amount", "adjustment": "new", "submission": low[:8], "amount": "900"}),
		op("procurement.tender", map[string]any{"package": pkg[:8], "op": "apply_adjustment", "adjustment": "new", "submission": low[:8], "applied": true}))
	if len(out.Results) != 3 {
		t.Fatalf("reply %+v", out)
	}
	// The firm that was lower by $500 is now $400 above.
	said := out.Results[2].Summary
	first, second := strings.Index(said, "Invented Surveying Pty Ltd $"), strings.Index(said, "Invented Planning Pty Ltd $")
	if !strings.Contains(said, "Like for like the order is now ") || first < 0 || second < first {
		t.Fatalf("the change does not say the order: %q", said)
	}
	if strings.Contains(out.Results[0].Summary, "order is now") || strings.Contains(out.Results[1].Summary, "order is now") {
		t.Fatalf("the order is said more than once: %+v", out.Results)
	}
}

// Played, the QS's cost plan made a card of thirteen copies of the
// operation's description. A cost line waiting for a click reads as the
// change will once applied: its name, where it goes and its budget.
func TestCostLineCardSaysWhereItGoes(t *testing.T) {
	rounds := 0
	_, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn {
		if rounds++; rounds == 1 {
			// A step that waits, so the cost line after it waits too.
			return applyCall("procurement", false, op("procurement.start_tender", map[string]any{"discipline": "consultant.civil"}))
		}
		return applyCall("cost_plan", true, op("cost_plan.add_line", map[string]any{"label": "Roof", "section": "construction", "system": "envelope", "amount": "545000"}))
	})
	var lines []string
	for _, e := range m.chat(t, project, "", "Start the civil tender, then add the roof at $545,000.") {
		if e.Type == "prepared" && e.Card != nil {
			lines = append(lines, e.Card.Lines...)
		}
	}
	want := []string{"Start the tender for Civil. It sends nothing.", `Add "Roof" to Construction (Building envelope), budget $545,000.`}
	if !slices.Equal(lines, want) {
		t.Fatalf("the cards read %q, want %q", lines, want)
	}
}
