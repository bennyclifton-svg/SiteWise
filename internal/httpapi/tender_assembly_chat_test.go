package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
	"sitewise/internal/procurement"
	"sitewise/internal/store"
)

// Tender assembly, slice 3 (docs/plans/2026-11-29-tender-assembly.md, 4.6):
// the screen's PATCH is one change the change log puts back, chat starts
// and assembles a tender through operations with Undo, a date it sets must
// be the PM's, and the view tool shows the Tenders tab. Every firm and
// document is invented.

// The Tender page's Undo is the change log's: the PATCH answers with its
// change id, Undo puts the tender row back and the RFP's draft prints the
// list again; a write that changed nothing has no Undo, and a change
// written over since is not put back.
func TestTenderAssemblyScreenUndo(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Assembly undo")
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated)
	m.correct(t, doc.ID, "title", "Survey issued for pricing", http.StatusOK)
	var p procurement.Package
	m.call(t, http.MethodPost, "/api/projects/"+project+"/packages", []byte(`{"kind":"services","title":"Architect","discipline_id":"consultant.architect"}`), http.StatusCreated, &p)
	var r store.Report
	raw, _ := json.Marshal(map[string]string{"kind": "rfp", "package_id": p.ID})
	m.call(t, http.MethodPost, "/api/projects/"+project+"/reports", raw, http.StatusCreated, &r)
	m.call(t, http.MethodPost, "/api/reports/"+r.ID+"/draft", []byte(`{"use_last_completed":true}`), http.StatusOK, nil)
	tender := "/api/projects/" + project + "/packages/" + p.ID + "/tender"
	patch := func(body map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		var out struct {
			store.PackageTender
			ChangeID string `json:"change_id"`
		}
		m.call(t, http.MethodPatch, tender, raw, http.StatusOK, &out)
		return out.ChangeID
	}
	printed := func() int {
		t.Helper()
		var view store.ReportView
		m.getJSON(t, "/api/reports/"+r.ID, &view)
		for _, section := range view.Draft.Sections {
			for _, block := range section.Blocks {
				if block.ID == "rfp:project:information" && block.Table != nil {
					return len(block.Table.Rows)
				}
			}
		}
		return 0
	}
	sheet := func() store.TenderSheet {
		t.Helper()
		var s store.TenderSheet
		m.getJSON(t, tender, &s)
		return s
	}

	listed := patch(map[string]any{"document_ids": []string{doc.ID}})
	if listed == "" || printed() != 1 {
		t.Fatalf("change %q, printed %d", listed, printed())
	}
	// The same list again changes nothing, so it offers no Undo.
	if again := patch(map[string]any{"document_ids": []string{doc.ID}}); again != "" {
		t.Fatalf("a write that changed nothing has change %q", again)
	}
	m.undo(t, project, listed, http.StatusOK)
	if s := sheet(); len(s.Particulars.DocumentIDs) != 0 || printed() != 0 {
		t.Fatalf("undo left %v, printed %d", s.Particulars.DocumentIDs, printed())
	}
	m.undo(t, project, listed, http.StatusConflict)

	// A change written over since is not put back.
	first := patch(map[string]any{"questions_close": "2099-12-01"})
	second := patch(map[string]any{"questions_close": "2099-12-02"})
	if first == "" || second == "" {
		t.Fatalf("changes %q %q", first, second)
	}
	m.undo(t, project, first, http.StatusUnprocessableEntity)
	m.undo(t, project, second, http.StatusOK)
	if s := sheet(); s.Particulars.QuestionsClose != "2099-12-01" {
		t.Fatalf("questions close %q", s.Particulars.QuestionsClose)
	}
	// Another member's change is not theirs to undo.
	other := a.member(t, newUUID(t))
	other.undo(t, project, first, http.StatusNotFound)
}

// Chat starts a tender on a live package with Undo; on a package it would
// make, it waits for the click. It assembles the tender (documents, the
// tender document, the questions close) with Undo, and nothing after
// Release.
func TestTenderAssemblyChatOperations(t *testing.T) {
	f := newTenderFixture(t, 1)
	own := f.doc(t, f.m, f.project, "Joinery tender.pdf", "JT-01", "A", []byte("%PDF own tender"))
	var row struct {
		ID string `json:"id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/rows", []byte(`{"discipline_id":"consultant.architect"}`), http.StatusCreated, &row)
	hasTender := func(pkg string) bool {
		t.Helper()
		var s store.TenderSheet
		f.m.getJSON(t, "/api/projects/"+f.project+"/packages/"+pkg+"/tender", &s)
		return s.Tender.HasTender
	}

	started := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.start_tender", map[string]any{"package": row.ID}))
	if started.ChangeID == "" || !hasTender(row.ID) || !strings.Contains(started.Results[0].Summary, "Nothing is sent") {
		t.Fatalf("start %+v", started)
	}
	f.m.undo(t, f.project, started.ChangeID, http.StatusOK)
	if hasTender(row.ID) {
		t.Fatal("undo left the tender row")
	}
	// A package of the PM's own title, or a new discipline row, waits for the click.
	for _, fields := range []map[string]any{{"title": "Landscaping", "kind": "works"}, {"discipline": "consultant.acoustic"}} {
		if r := f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.start_tender", fields)); !r.NeedsClick || !strings.Contains(r.Message, "waits for your click") {
			t.Fatalf("%v: %+v", fields, r)
		}
	}
	for _, fields := range []map[string]any{{}, {"package": row.ID, "title": "Two"}, {"discipline": "trade.nothing"}, {"title": "Odd", "kind": "goods"}} {
		if r := f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.start_tender", fields)); r.NeedsClick || r.Message == "" {
			t.Fatalf("%v accepted: %+v", fields, r)
		}
	}

	// The assembly: the own document, one of the two listed, a questions close.
	before := f.sheet(t)
	set := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{
		"package": f.pkg, "tender_document": own, "remove_documents": []string{f.docs[1]}, "questions_close": "2099-12-01"}))
	s := f.sheet(t)
	if set.ChangeID == "" || s.Particulars.RequestKind != store.RequestOwnDocument || s.Particulars.RequestDocument == nil || s.Particulars.RequestDocument.ID != own ||
		s.Particulars.QuestionsClose != "2099-12-01" || s.Particulars.QuestionsCloseDefault || strings.Join(s.Particulars.DocumentIDs, ",") != own+","+f.docs[0] {
		t.Fatalf("set %+v: %+v", set, s.Particulars)
	}
	f.m.undo(t, f.project, set.ChangeID, http.StatusOK)
	s = f.sheet(t)
	if s.Particulars.RequestKind != before.Particulars.RequestKind || strings.Join(s.Particulars.DocumentIDs, ",") != strings.Join(before.Particulars.DocumentIDs, ",") ||
		s.Particulars.QuestionsClose != before.Particulars.QuestionsClose || s.Particulars.QuestionsCloseDefault != before.Particulars.QuestionsCloseDefault {
		t.Fatalf("undo left %+v, before %+v", s.Particulars, before.Particulars)
	}
	// The whole list, the RFP back as the tender document.
	whole := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{"package": f.pkg, "documents": []string{f.docs[1][:8]}, "tender_document": "report"}))
	if s := f.sheet(t); whole.ChangeID == "" || strings.Join(s.Particulars.DocumentIDs, ",") != f.docs[1] {
		t.Fatalf("whole list %+v", s.Particulars.DocumentIDs)
	}
	// Another org's document, a made-up one, and both forms at once are refused.
	foreign := f.a.member(t, newUUID(t))
	theirs := foreign.createProject(t, "Theirs")
	theirDoc := foreign.upload(t, theirs, "identity-page.pdf", http.StatusCreated)
	for name, fields := range map[string]map[string]any{
		"another org's document": {"package": f.pkg, "add_documents": []string{theirDoc.ID}},
		"a made-up document":     {"package": f.pkg, "tender_document": newUUID(t)},
		"both forms":             {"package": f.pkg, "documents": []string{f.docs[0]}, "add_documents": []string{f.docs[1]}},
	} {
		if r := f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.set_tender", fields)); r.Message == "" {
			t.Fatalf("%s accepted: %+v", name, r)
		}
	}
	if s := f.sheet(t); strings.Join(s.Particulars.DocumentIDs, ",") != f.docs[1] {
		t.Fatalf("a refused edit changed the list: %v", s.Particulars.DocumentIDs)
	}

	// After Release nothing is assembled: documents go out by addendum.
	f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{"package": f.pkg, "documents": f.docs}))
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	body, _ := json.Marshal(map[string]any{"area": "procurement", "ops": []any{op("procurement.set_tender", map[string]any{"package": f.pkg, "remove_documents": []string{f.docs[1]}})}})
	resp := f.m.do(t, http.MethodPost, "/api/projects/"+f.project+"/ops", body)
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("a released tender was assembled from chat")
	}
	if s := f.sheet(t); len(s.Particulars.DocumentIDs) != 2 {
		t.Fatalf("released list changed: %v", s.Particulars.DocumentIDs)
	}
}

// A questions close nobody gave is refused by the figure check, as every
// date is; the PM's own date goes; "default" clears it with no figure
// (review M6).
func TestChatRefusesAQuestionsCloseNobodyGave(t *testing.T) {
	var pkg string
	_, m, project, model := chatApp(t, func(n int, conv llm.Conversation) llm.Turn {
		switch n {
		case 1, 3:
			return applyCall("procurement", true, op("procurement.set_tender", map[string]any{"package": pkg, "questions_close": "2099-12-03"}))
		case 2:
			if last := string(conv.History[len(conv.History)-1]); !strings.Contains(last, "Say the figure") {
				t.Errorf("the refusal was not fed back: %s", last)
			}
			return llm.Turn{Text: "When should questions close?"}
		case 4:
			return applyCall("procurement", true, op("procurement.set_tender", map[string]any{"package": pkg, "questions_close": "default"}))
		}
		return llm.Turn{Text: "Done."}
	})
	var row struct {
		ID string `json:"id"`
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/procurement/rows", []byte(`{"discipline_id":"consultant.town_planner"}`), http.StatusCreated, &row)
	pkg = row.ID
	sheet := func() store.TenderSheet {
		var s store.TenderSheet
		m.getJSON(t, "/api/projects/"+project+"/packages/"+pkg+"/tender", &s)
		return s
	}
	m.chat(t, project, "", "Set when questions close on the planner tender")
	if s := sheet(); s.Particulars.QuestionsClose != "" && !s.Particulars.QuestionsCloseDefault || model.calls() != 2 {
		t.Fatalf("a date nobody gave was set (%d calls): %+v", model.calls(), s.Particulars)
	}
	m.chat(t, project, "", "Questions on the planner tender close on 3 December 2099")
	if s := sheet(); s.Particulars.QuestionsClose != "2099-12-03" || s.Particulars.QuestionsCloseDefault {
		t.Fatalf("the PM's own date was not set: %+v", s.Particulars)
	}
	m.chat(t, project, "", "Put the planner tender's questions close back to the default")
	if s := sheet(); !s.Particulars.QuestionsCloseDefault && s.Particulars.QuestionsClose != "" {
		t.Fatalf("default did not clear it (%d calls): %+v", model.calls(), s.Particulars)
	}
}

// The view tool shows Procurement's Tenders tab; it changes no record.
func TestChatShowsTheTendersTab(t *testing.T) {
	ta := newToolApp(t)
	changes, prepared := changeCounts(t, ta.m.orgID)
	events := ta.run(t, "Show me the tenders", tool("view", map[string]any{"do": "open", "dialog": "tenders", "final": true}))
	var seen bool
	for _, e := range events {
		if e.Type == "view" && e.View != nil && e.View.Dialog == "tenders" && e.View.Do == "open" {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("no tenders view: %s", eventKinds(events))
	}
	if c, p := changeCounts(t, ta.m.orgID); c != changes || p != prepared {
		t.Fatalf("a screen move changed records: %d→%d, %d→%d", changes, c, prepared, p)
	}
}

// The own tender document stays on the list through a later add from chat,
// and goes only when it is removed (review M4).
func TestChatKeepsTheOwnDocumentListed(t *testing.T) {
	f := newTenderFixture(t, 1)
	own := f.doc(t, f.m, f.project, "Planning tender.pdf", "PT-01", "A", []byte("%PDF own"))
	f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{"package": f.pkg, "tender_document": own, "documents": []string{own}}))
	f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{"package": f.pkg, "add_documents": []string{f.docs[0]}, "tender_document": "report"}))
	if s := f.sheet(t); strings.Join(s.Particulars.DocumentIDs, ",") != own+","+f.docs[0] {
		t.Fatalf("list %v: the own document was dropped", s.Particulars.DocumentIDs)
	}
	f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{"package": f.pkg, "remove_documents": []string{own}}))
	if s := f.sheet(t); strings.Join(s.Particulars.DocumentIDs, ",") != f.docs[0] {
		t.Fatalf("list %v after removing it", s.Particulars.DocumentIDs)
	}
}
