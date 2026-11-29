package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/identity"
	"sitewise/internal/procurement"
	"sitewise/internal/proposals"
	"sitewise/internal/store"
)

// Tender assembly, slice 1 (docs/plans/2026-11-29-tender-assembly.md,
// sections 4.1 and 4.2): a tender started on the tender page with the PM's
// own tender document, its list set on the tender, and the firm's link
// admitting only what Release froze (plus an issued addendum's documents).
// Every firm and document is invented.

// newOwnTender starts a tender with POST /tenders on a titled package and
// invites n firms with emails; it becomes the fixture's package.
func (f *tenderFixture) newOwnTender(t *testing.T, title, kind string, n int) {
	t.Helper()
	ctx := context.Background()
	var out struct {
		Package procurement.Package `json:"package"`
		Tender  store.PackageTender `json:"tender"`
	}
	body, _ := json.Marshal(map[string]string{"title": title, "kind": kind})
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/tenders", body, http.StatusCreated, &out)
	if out.Package.ID == "" || out.Package.Title != title || !out.Tender.HasTender || out.Tender.RequestKind != "" {
		t.Fatalf("new tender %+v", out)
	}
	// Once per package: a second press keeps the row.
	again, _ := json.Marshal(map[string]string{"package_id": out.Package.ID})
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/tenders", again, http.StatusOK, nil)
	f.pkg = out.Package.ID
	f.firms, f.names, f.emails = nil, nil, nil
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("Firm %c Joinery %s", 'A'+i, f.pkg[:6])
		var inv struct {
			FirmID string `json:"firm_id"`
		}
		f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations", []byte(`{"name":"`+name+`"}`), http.StatusCreated, &inv)
		email := fmt.Sprintf("tenders%d-%s@joinery%c.example", i, f.pkg[:6], 'a'+i)
		if _, err := f.conn.Exec(ctx, `UPDATE firms SET email=$3 WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, inv.FirmID, email); err != nil {
			t.Fatal(err)
		}
		f.firms, f.names, f.emails = append(f.firms, inv.FirmID), append(f.names, name), append(f.emails, email)
	}
}

func (f *tenderFixture) patchTender(t *testing.T, body map[string]any, want int) string {
	t.Helper()
	raw, _ := json.Marshal(body)
	resp := f.m.do(t, http.MethodPatch, f.base(), raw)
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("PATCH %s = %d %s, want %d", raw, resp.StatusCode, text, want)
	}
	return resp.Header.Get("X-Error-Code")
}

func guestDownload(t *testing.T, g *guest, doc string) int {
	t.Helper()
	code, _ := g.raw(t, http.MethodGet, "/api/guest/documents/"+doc+"/file", nil, false)
	return code
}

func blocked(s store.TenderSheet, words string) bool {
	for _, b := range s.Release.Blockers {
		if strings.Contains(b, words) {
			return true
		}
	}
	return false
}

func TestTenderAssemblyOwnDocument(t *testing.T) {
	f := newTenderFixture(t, 1)
	hits := f.a.jevHits.Load()
	f.newOwnTender(t, "Joinery", "works", 2)
	own := f.doc(t, f.m, f.project, "Joinery tender.pdf", "T-001", "A", []byte("%PDF own tender document"))
	drawing := f.doc(t, f.m, f.project, "J-101 Joinery.pdf", "J-101", "B", []byte("%PDF joinery drawing"))
	draftOnly := f.doc(t, f.m, f.project, "J-102 Draft.pdf", "J-102", "A", []byte("%PDF joinery draft"))
	foreign := f.a.member(t, newUUID(t))
	foreignProject := foreign.createProject(t, "Foreign")
	foreignDoc := f.doc(t, foreign, foreignProject, "Foreign.pdf", "F-1", "A", []byte("%PDF foreign"))

	// Nothing to send yet.
	if s := f.sheet(t); s.Tender.Status != store.TenderDraft || !blocked(s, "Choose the tender document.") || s.Release.Ready {
		t.Fatalf("empty tender %+v %+v", s.Tender, s.Release)
	}
	// A wrong org's document, a random id and another package's draft are refused.
	f.patchTender(t, map[string]any{"document_ids": []string{foreignDoc}}, http.StatusNotFound)
	f.patchTender(t, map[string]any{"document_ids": []string{newUUID(t)}}, http.StatusNotFound)
	f.patchTender(t, map[string]any{"request": map[string]string{"kind": "document", "document_id": foreignDoc}}, http.StatusNotFound)
	f.patchTender(t, map[string]any{"request": map[string]string{"kind": "nonsense"}}, http.StatusBadRequest)
	// The own tender document and the list; the questions close is the PM's.
	f.patchTender(t, map[string]any{"request": map[string]string{"kind": "document", "document_id": own}, "document_ids": []string{drawing, own},
		"questions_close": "2099-12-01", "closes_on": "2099-12-11"}, http.StatusOK)
	s := f.sheet(t)
	if s.Tender.Status != store.TenderIssued || s.Tender.RequestKind != store.RequestOwnDocument || s.Tender.RequestID != own || s.Tender.RequestTitle != "Joinery tender.pdf" ||
		s.Particulars.RequestDocument == nil || s.Particulars.Request != "rft" || s.Particulars.IssueID != "" || s.Particulars.QuestionsClose != "2099-12-01" || s.Particulars.QuestionsCloseDefault {
		t.Fatalf("own tender sheet %+v %+v", s.Tender, s.Particulars)
	}
	// The own document is listed once, first.
	if len(s.Particulars.DocumentIDs) != 2 || s.Particulars.DocumentIDs[0] != own || s.Particulars.DocumentIDs[1] != drawing || !s.Release.Ready {
		t.Fatalf("list %v ready %v %v", s.Particulars.DocumentIDs, s.Release.Ready, s.Release.Blockers)
	}
	// A document added and taken off again before Release.
	f.patchTender(t, map[string]any{"document_ids": []string{drawing, draftOnly}}, http.StatusOK)
	f.patchTender(t, map[string]any{"document_ids": []string{drawing}}, http.StatusOK)

	code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00", "accept_late": false})
	if code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	ms := f.released(t)
	if len(ms) != 2 {
		t.Fatalf("%d messages", len(ms))
	}
	for _, m := range ms {
		// The contact is the releasing user; the questions close is the PM's.
		if !strings.Contains(m.body, "Contact: "+f.email) || !strings.Contains(m.body, "Questions close: Tuesday 1 December 2099") || !strings.Contains(m.body, "Tenders close") {
			t.Errorf("invitation body:\n%s", m.body)
		}
	}
	s = f.sheet(t)
	if s.Tender.Status != store.TenderOut || len(s.Particulars.DocumentIDs) != 2 || s.Particulars.DocumentIDs[0] != own {
		t.Fatalf("released %+v %v", s.Tender, s.Particulars.DocumentIDs)
	}

	g := f.firmGuest(t, 0)
	p, _ := guestPage(t, g)
	if p.Title != "Joinery tender" || len(p.Issues) != 0 || len(p.Documents) != 2 || p.Documents[0].ID != own || !p.Documents[0].TenderDocument || p.Documents[1].ID != drawing ||
		p.Quote == nil || p.Quote.Request != "rft" || p.Quote.QuestionsClose != "2099-12-01" {
		t.Fatalf("link page %+v quote %+v", p, p.Quote)
	}
	for doc, want := range map[string]int{own: http.StatusOK, drawing: http.StatusOK, draftOnly: http.StatusNotFound, f.docs[0]: http.StatusNotFound, foreignDoc: http.StatusNotFound} {
		if got := guestDownload(t, g, doc); got != want {
			t.Errorf("download %s = %d, want %d", doc, got, want)
		}
	}
	// After Release every assembly write is refused; documents go by addendum.
	if code := f.patchTender(t, map[string]any{"document_ids": []string{drawing, draftOnly}}, http.StatusConflict); code != "tender_released" {
		t.Errorf("error code %q", code)
	}
	f.patchTender(t, map[string]any{"request": nil}, http.StatusConflict)
	f.patchTender(t, map[string]any{"questions_close": nil}, http.StatusConflict)
	if got := guestDownload(t, g, draftOnly); got != http.StatusNotFound {
		t.Fatalf("a document refused after Release = %d", got)
	}
	// An issued addendum lists it: then the firm may download it.
	d := f.draft(t, map[string]any{"document_ids": []string{draftOnly}}, http.StatusOK)
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("addendum issue = %d %s", code, text)
	}
	if got := guestDownload(t, g, draftOnly); got != http.StatusOK {
		t.Fatalf("an addendum's document = %d", got)
	}
	// No RFP issue is this link's: there is none, and none is served.
	if code, _ := g.raw(t, http.MethodGet, "/api/guest/issues/"+f.rftIssue+"/file", nil, false); code != http.StatusNotFound {
		t.Fatalf("another package's RFP issue = %d", code)
	}
	if got := f.a.jevHits.Load(); got != hits {
		t.Fatalf("assembly called Jev %d times", got-hits)
	}
}

// With the RFP as the tender document, its newest issue must print the
// tender's list; a list changed after it blocks Release, and a share link
// made before Release never admits the draft list.
func TestTenderAssemblyReportListAndDraftLeak(t *testing.T) {
	f := newTenderFixture(t, 1)
	extra := f.doc(t, f.m, f.project, "A-301 Elevation.pdf", "A-301", "A", []byte("%PDF elevation"))
	// A link shared before Release, as Share makes one.
	gf := &guestFixture{a: f.a, m: f.m, project: f.project}
	_, token := gf.share(t, map[string]any{"kind": "package", "shared_with": f.emails[0], "package_id": f.pkg, "firm_id": f.firms[0]})
	g := gf.guest(t, token)

	f.patchTender(t, map[string]any{"document_ids": append([]string{extra}, f.docs...)}, http.StatusOK)
	s := f.sheet(t)
	if !blocked(s, "Town planner RFP issue 1 lists other documents. Finalise a new revision, or put the list back.") || s.Release.Ready {
		t.Fatalf("mismatch not blocked: %v", s.Release.Blockers)
	}
	if code, text := f.release(t, map[string]any{}); code != http.StatusConflict || !strings.Contains(text, "lists other documents") {
		t.Fatalf("release = %d %s", code, text)
	}
	if n := f.count(t, `SELECT count(*) FROM package_tenders WHERE org_id=$1::uuid AND released_at IS NOT NULL`, f.m.orgID); n != 0 {
		t.Fatal("the mismatch was released")
	}
	// Before Release the link admits the issue's transmittal, never the draft list.
	if got := guestDownload(t, g, extra); got != http.StatusNotFound {
		t.Fatalf("draft list document before Release = %d", got)
	}
	if got := guestDownload(t, g, f.docs[0]); got != http.StatusOK {
		t.Fatalf("issued document before Release = %d", got)
	}
	// The list put back, Release goes; the link still admits nothing more.
	f.patchTender(t, map[string]any{"document_ids": f.docs}, http.StatusOK)
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	if got := guestDownload(t, g, extra); got != http.StatusNotFound {
		t.Fatalf("draft list document after Release = %d", got)
	}
	var frozen []string
	if err := f.conn.QueryRow(context.Background(), `SELECT released_document_ids::text[] FROM package_tenders WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg).Scan(&frozen); err != nil {
		t.Fatal(err)
	}
	if len(frozen) != 2 {
		t.Fatalf("frozen %v", frozen)
	}
}

// After Release a firm's link admits only what Release froze (and issued
// addenda): an earlier RFP issue's transmittal is not reachable once the
// tender went out with the PM's own document and another list.
func TestTenderReleasedLinkAdmitsOnlyTheFrozenList(t *testing.T) {
	f := newTenderFixture(t, 1)
	own := f.doc(t, f.m, f.project, "Planning tender.pdf", "PT-01", "A", []byte("%PDF own planning tender"))
	f.patchTender(t, map[string]any{"request": map[string]string{"kind": "document", "document_id": own}, "document_ids": []string{f.docs[1]}}, http.StatusOK)
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	g := f.firmGuest(t, 0)
	for doc, want := range map[string]int{own: http.StatusOK, f.docs[1]: http.StatusOK, f.docs[0]: http.StatusNotFound} {
		if got := guestDownload(t, g, doc); got != want {
			t.Errorf("download %s = %d, want %d (RFP issue 1 listed %v)", doc, got, want, f.docs)
		}
	}
}

// A listed document still filing blocks Release; a drawing set split into
// sheets blocks it with words that say to list the sheets; a file stored
// but not filed (a format SiteWise cannot read) goes, and the firm sees
// and downloads it.
func TestTenderListedDocumentStates(t *testing.T) {
	ctx := context.Background()
	f := newTenderFixture(t, 1)
	own := f.doc(t, f.m, f.project, "Joinery tender.pdf", "JT-01", "A", []byte("%PDF own"))
	stored := f.doc(t, f.m, f.project, "Shopfront.dwg", "", "", []byte("AC1032 dwg bytes"))
	filing := f.doc(t, f.m, f.project, "Schedule.pdf", "", "", []byte("%PDF schedule"))
	set := f.doc(t, f.m, f.project, "Drawing set.pdf", "", "", []byte("%PDF set"))
	for id, sql := range map[string]string{
		stored: `UPDATE documents SET status='not_filed', reason='unsupported_format' WHERE org_id=$1::uuid AND id=$2::uuid`,
		filing: `UPDATE documents SET status='pending' WHERE org_id=$1::uuid AND id=$2::uuid`,
		set:    `UPDATE documents SET status='split' WHERE org_id=$1::uuid AND id=$2::uuid`,
	} {
		if _, err := f.conn.Exec(ctx, sql, f.m.orgID, id); err != nil {
			t.Fatal(err)
		}
	}
	f.patchTender(t, map[string]any{"request": map[string]string{"kind": "document", "document_id": own}, "document_ids": []string{own, stored, filing, set}}, http.StatusOK)
	s := f.sheet(t)
	if !blocked(s, "Wait for Schedule.pdf to finish filing.") || !blocked(s, "Drawing set.pdf was split into sheets; list its sheets instead.") || blocked(s, "Shopfront.dwg") || s.Release.Ready {
		t.Fatalf("blockers %v", s.Release.Blockers)
	}
	f.patchTender(t, map[string]any{"document_ids": []string{own, stored}}, http.StatusOK)
	if s := f.sheet(t); !s.Release.Ready {
		t.Fatalf("a stored file blocks Release: %v", s.Release.Blockers)
	}
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	g := f.firmGuest(t, 0)
	p, _ := guestPage(t, g)
	listed := false
	for _, d := range p.Documents {
		listed = listed || d.ID == stored
	}
	if !listed || guestDownload(t, g, stored) != http.StatusOK {
		t.Fatalf("the stored file is not the firm's: listed %v, page %+v", listed, p.Documents)
	}
}

// An RFT of the PM's own uses a tender's words ("tender submission",
// "response form", "fee schedule", "quotation"), so the proposal reader
// would open it as a firm's proposal. Listed on the tender, or chosen as
// its tender document, it is the tender's: the reader skips it, and a
// submission the reader opened that nobody placed is marked not a proposal
// in the tender's own change (Undo puts it back). A proposal placed on a
// firm's cell stays commercial and is refused (review I2).
func TestTenderOwnRFTIsNotAProposal(t *testing.T) {
	ctx := context.Background()
	words := []string{"Request for Tender RFT-07: Landscape works",
		"Tender submission: complete the response form and the fee schedule, and return your quotation by the closing date."}
	var runs []identity.Run
	for _, w := range words {
		runs = append(runs, identity.Run{Text: w})
	}
	if !proposals.Cue("RFT-07 Landscape works.pdf", identity.Text{TextLayer: true, Format: "pdf", Runs: runs}, "specification") {
		t.Fatal("the RFT's words no longer cue the reader; this test no longer guards anything")
	}
	f := newTenderFixture(t, 1)
	own := f.doc(t, f.m, f.project, "RFT-07 Landscape works.pdf", "RFT-07", "A", []byte("%PDF "+strings.Join(words, "\n")))
	placed := f.doc(t, f.m, f.project, "Greenway quotation.pdf", "", "", []byte("%PDF quotation $48,000"))
	auto, firmSub := newUUID(t), newUUID(t)
	for _, sql := range []string{
		// The reader's own opening: no package or firm the PM named.
		`INSERT INTO submissions (org_id,id,project_id,filename,status,received_on,document_id) VALUES ($1::uuid,'` + auto + `'::uuid,$2::uuid,'RFT-07 Landscape works.pdf','received','2026-11-29','` + own + `'::uuid)`,
		// A quote dropped on a firm's cell: the PM placed it.
		`INSERT INTO submissions (org_id,id,project_id,package_id,firm_id,filename,status,received_on,document_id) VALUES ($1::uuid,'` + firmSub + `'::uuid,$2::uuid,'` + f.pkg + `'::uuid,'` + f.firms[0] + `'::uuid,'Greenway quotation.pdf','received','2026-11-29','` + placed + `'::uuid)`,
		`INSERT INTO submission_decisions (org_id,project_id,submission_id,field,value,band,decided_by,question_version) VALUES ($1::uuid,$2::uuid,'` + firmSub + `'::uuid,'firm_name','Greenway','green','user','')`,
	} {
		if _, err := f.conn.Exec(ctx, sql, f.m.orgID, f.project); err != nil {
			t.Fatal(err)
		}
	}
	status := func(id string) string {
		var s string
		if err := f.conn.QueryRow(ctx, `SELECT status FROM submissions WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	raw, _ := json.Marshal(map[string]any{"request": map[string]string{"kind": "document", "document_id": own}, "document_ids": []string{own, f.docs[0]}})
	var out struct {
		ChangeID string `json:"change_id"`
	}
	f.m.call(t, http.MethodPatch, f.base(), raw, http.StatusOK, &out)
	if status(auto) != "not_proposal" || out.ChangeID == "" {
		t.Fatalf("the reader's opening is %q, change %q", status(auto), out.ChangeID)
	}
	if s := f.sheet(t); !s.Release.Ready {
		t.Fatalf("the own RFT blocks Release: %v", s.Release.Blockers)
	}
	var on bool
	if err := f.conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM package_tenders WHERE org_id=$1::uuid AND $2::uuid=ANY(document_ids))`, f.m.orgID, own).Scan(&on); err != nil || !on {
		t.Fatal("the own RFT is not listed, so the reader would not skip it")
	}
	// Undo puts the tender and the submission back.
	f.m.undo(t, f.project, out.ChangeID, http.StatusOK)
	if status(auto) != "received" {
		t.Fatalf("undo left the submission %q", status(auto))
	}
	// A placed quote stays commercial: refused, and still a proposal.
	f.patchTender(t, map[string]any{"document_ids": []string{placed}}, http.StatusConflict)
	if status(firmSub) != "received" {
		t.Fatalf("a placed quote was marked %q", status(firmSub))
	}
}

// The questions close is a day from today to the closing (review I3): a
// year typed digit by digit (0002-12-01) or a day after the closing is
// refused in plain words, and nothing is saved.
func TestTenderQuestionsCloseBounds(t *testing.T) {
	f := newTenderFixture(t, 1)
	f.patchTender(t, map[string]any{"closes_on": "2099-12-11"}, http.StatusOK)
	for day, words := range map[string]string{"0002-12-01": "before today", "2020-01-01": "before today", "2099-12-12": "on or before the closing date"} {
		raw, _ := json.Marshal(map[string]any{"questions_close": day})
		resp := f.m.do(t, http.MethodPatch, f.base(), raw)
		text, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 400 || resp.StatusCode >= 500 || !strings.Contains(string(text), words) {
			t.Errorf("%s = %d %s", day, resp.StatusCode, text)
		}
	}
	if s := f.sheet(t); !s.Particulars.QuestionsCloseDefault {
		t.Fatalf("a refused day was saved: %+v", s.Particulars)
	}
	f.patchTender(t, map[string]any{"questions_close": "2099-12-11"}, http.StatusOK)
	// The closing cannot then move before it.
	f.patchTender(t, map[string]any{"closes_on": "2099-12-10"}, http.StatusUnprocessableEntity)
}

// F62: filing reads the PM's own RFT as commercial (Jev, amber). As the
// tender's own tender document, a kind Jev or a rule decided does not make
// it commercial: the PATCH takes it, Release is ready, the link page lists
// it and it downloads. A kind the PM set, or a submission placed on it,
// still does. A listed document (not the tender document) with Jev's
// commercial kind still blocks, with words that say how to fix it.
func TestTenderOwnDocumentReadAsCommercial(t *testing.T) {
	ctx := context.Background()
	f := newTenderFixture(t, 1)
	rft := f.doc(t, f.m, f.project, "LS-RFT-01 Request for Tender.pdf", "LS-RFT-01", "A", []byte("%PDF tender submission, response form, schedule of rates"))
	kind := func(doc, by string) {
		t.Helper()
		if _, err := f.conn.Exec(ctx, `INSERT INTO decisions (org_id,id,document_id,field,value,band,decided_by,confidence) VALUES ($1::uuid,$2::uuid,$3::uuid,'kind','commercial','amber',$4,0.87)
ON CONFLICT (org_id,document_id,field) DO UPDATE SET decided_by=EXCLUDED.decided_by`, f.m.orgID, newUUID(t), doc, by); err != nil {
			t.Fatal(err)
		}
	}
	kind(rft, "jev")
	f.patchTender(t, map[string]any{"request": map[string]string{"kind": "document", "document_id": rft}, "document_ids": []string{rft, f.docs[0]}}, http.StatusOK)
	if s := f.sheet(t); !s.Release.Ready {
		t.Fatalf("the own RFT read as commercial blocks Release: %v", s.Release.Blockers)
	}

	// A listed document with Jev's commercial kind still blocks, and says how to fix it.
	quote := f.doc(t, f.m, f.project, "Pricing schedule.pdf", "", "", []byte("%PDF pricing"))
	kind(quote, "jev")
	raw, _ := json.Marshal(map[string]any{"document_ids": []string{rft, f.docs[0], quote}})
	resp := f.m.do(t, http.MethodPatch, f.base(), raw)
	text, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(text), "SiteWise read Pricing schedule.pdf as a quote or tender; if it isn't, correct its kind in Documents, or take it off the list.") {
		t.Fatalf("a listed Jev-commercial document = %d %s", resp.StatusCode, text)
	}

	// The PM's own commercial kind on the tender document refuses it.
	kind(rft, "user")
	if s := f.sheet(t); s.Release.Ready || !blocked(s, "LS-RFT-01 Request for Tender.pdf is a fee proposal") {
		t.Fatalf("a PM-set commercial kind does not block: %v", s.Release.Blockers)
	}
	f.patchTender(t, map[string]any{"request": map[string]string{"kind": "document", "document_id": rft}}, http.StatusConflict)
	kind(rft, "jev")

	// A submission placed on it (a firm's cell) still refuses it.
	sub := newUUID(t)
	if _, err := f.conn.Exec(ctx, `INSERT INTO submissions (org_id,id,project_id,package_id,firm_id,filename,status,received_on,document_id) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,'x.pdf','received',current_date,$6::uuid)`,
		f.m.orgID, sub, f.project, f.pkg, f.firms[0], rft); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `INSERT INTO submission_decisions (org_id,project_id,submission_id,field,value,band,decided_by,question_version) VALUES ($1::uuid,$2::uuid,$3::uuid,'firm_name','Firm','green','user','')`, f.m.orgID, f.project, sub); err != nil {
		t.Fatal(err)
	}
	if s := f.sheet(t); s.Release.Ready {
		t.Fatal("a placed submission on the tender document does not block")
	}
	if _, err := f.conn.Exec(ctx, `DELETE FROM submission_decisions WHERE org_id=$1::uuid AND submission_id=$2::uuid`, f.m.orgID, sub); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `DELETE FROM submissions WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, sub); err != nil {
		t.Fatal(err)
	}

	// Released: the link page lists it first and it downloads.
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	g := f.firmGuest(t, 0)
	p, _ := guestPage(t, g)
	if len(p.Documents) == 0 || p.Documents[0].ID != rft || !p.Documents[0].TenderDocument {
		t.Fatalf("link page %+v", p.Documents)
	}
	if got := guestDownload(t, g, rft); got != http.StatusOK {
		t.Fatalf("download = %d", got)
	}
}
