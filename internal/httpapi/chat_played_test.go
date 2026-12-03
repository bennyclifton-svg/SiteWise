package httpapi_test

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"testing"

	"sitewise/internal/delivery"
	"sitewise/internal/llm"
	"sitewise/internal/store"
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
