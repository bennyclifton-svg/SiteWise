package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"sitewise/internal/httpapi"
	"sitewise/internal/llm"
	"sitewise/internal/store"
)

// The tender period, slice 1 (docs/plans/2026-11-26-tender-management.md,
// section 8): Release is all or nothing, each firm is sent only its own
// address and link, a declined firm gets nothing, and the statuses follow.

type tenderFixture struct {
	*sendFixture
	pkg      string
	firms    []string // ids, in invitation order
	names    []string
	emails   []string
	docs     []string
	rft      string
	rftIssue string
}

// newTenderFixture: a package with n invited firms (each with its own
// email), an issued RFP whose transmittal lists two documents, on a paid
// org with sending on.
func newTenderFixture(t *testing.T, n int, adjust ...func(*httpapi.Options)) *tenderFixture {
	t.Helper()
	f := &tenderFixture{sendFixture: newSendFixture(t, append([]func(*httpapi.Options){withPaidBilling}, adjust...)...)}
	f.paid(t)
	f.docs = []string{
		f.doc(t, f.m, f.project, "A-101 Plan.pdf", "A-101", "B", []byte("%PDF tender plan")),
		f.doc(t, f.m, f.project, "A-201 Section.pdf", "A-201", "A", []byte("%PDF tender section")),
	}
	f.addPackage(t, n)
	return f
}

// addPackage puts a new package with n invited firms and an issued RFP on
// the fixture's project, and makes it the fixture's package.
func (f *tenderFixture) addPackage(t *testing.T, n int) {
	t.Helper()
	f.addPackageOf(t, n, "consultant.town_planner")
}

// addPackageOf is addPackage for a named discipline, so one project can
// hold two packages.
func (f *tenderFixture) addPackageOf(t *testing.T, n int, discipline string) {
	t.Helper()
	ctx := context.Background()
	f.firms, f.names, f.emails = nil, nil, nil
	var pkg struct {
		ID string `json:"id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/rows", []byte(`{"discipline_id":"`+discipline+`"}`), http.StatusCreated, &pkg)
	f.pkg = pkg.ID
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("Firm %c Planning %s", 'A'+i, f.pkg[:6])
		var inv struct {
			FirmID string `json:"firm_id"`
		}
		f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations", []byte(`{"name":"`+name+`"}`), http.StatusCreated, &inv)
		email := fmt.Sprintf("tenders%d-%s@firm%c.example", i, f.pkg[:6], 'a'+i)
		if _, err := f.conn.Exec(ctx, `UPDATE firms SET email=$3 WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, inv.FirmID, email); err != nil {
			t.Fatal(err)
		}
		f.firms, f.names, f.emails = append(f.firms, inv.FirmID), append(f.names, name), append(f.emails, email)
	}
	f.rft, f.rftIssue = newUUID(t), newUUID(t)
	pdf, err := f.blobs.Put(ctx, bytes.NewReader([]byte("%PDF issued request")))
	if err != nil {
		t.Fatal(err)
	}
	sections, _ := json.Marshal([]map[string]any{{"id": "project", "title": "Project", "blocks": []map[string]any{
		{"id": "rfp:header", "text": "", "basis": map[string]any{"fields": map[string]any{
			"closes": map[string]string{"value": "2099-12-11", "source": "user"}, "validity_days": map[string]string{"value": "90", "source": "default"},
			"contact": map[string]string{"value": "Jo Smith", "source": "user"}}}},
		{"id": "rfp:project:information", "text": "", "basis": map[string]any{"document_ids": f.docs}}}}})
	if _, err := f.conn.Exec(ctx, `INSERT INTO reports (org_id,id,project_id,kind,package_id,title) VALUES ($1::uuid,$2::uuid,$3::uuid,'rfp',$4::uuid,'Town planner RFP')`,
		f.m.orgID, f.rft, f.project, f.pkg); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `INSERT INTO report_versions (org_id,id,report_id,project_id,number,status,reporting_date,source_revisions,template_id,template_version,sections,snapshot,snapshot_sha256,export_file_sha256,issued_at,issued_by)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,1,'issued','2026-11-24','{}'::jsonb,'rfp',1,$5::jsonb,'{}'::jsonb,repeat('a',64),$6,now(),$7::uuid)`,
		f.m.orgID, f.rftIssue, f.rft, f.project, string(sections), pdf.SHA256, f.user); err != nil {
		t.Fatal(err)
	}
	// The transmittal is the tender's (tender assembly 4.1): the same list
	// the issue printed, so the release check passes. Written as it stood
	// before the screen's checks (a document may turn commercial after it
	// was listed); PATCH's own refusals are tender_assembly_test.go's.
	if _, err := f.conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,document_ids) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::text[]::uuid[])`,
		f.m.orgID, f.project, f.pkg, f.docs); err != nil {
		t.Fatal(err)
	}
}

func (f *tenderFixture) base() string {
	return "/api/projects/" + f.project + "/packages/" + f.pkg + "/tender"
}

func (f *tenderFixture) sheet(t *testing.T) store.TenderSheet {
	t.Helper()
	var s store.TenderSheet
	f.m.getJSON(t, f.base(), &s)
	return s
}

func (f *tenderFixture) release(t *testing.T, body map[string]any) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	resp := f.m.do(t, http.MethodPost, f.base()+"/release", raw)
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(text)
}

// nothingReleased: no message, no link, no release recorded.
func (f *tenderFixture) nothingReleased(t *testing.T, what string) {
	t.Helper()
	if n := f.count(t, `SELECT count(*) FROM mail_messages WHERE org_id=$1::uuid AND project_id=$2::uuid`, f.m.orgID, f.project); n != 0 {
		t.Fatalf("%s: %d messages queued", what, n)
	}
	if n := f.count(t, `SELECT count(*) FROM guest_grants WHERE org_id=$1::uuid`, f.m.orgID); n != 0 {
		t.Fatalf("%s: %d links made", what, n)
	}
	if n := f.count(t, `SELECT count(*) FROM package_tenders WHERE org_id=$1::uuid AND released_at IS NOT NULL`, f.m.orgID); n != 0 {
		t.Fatalf("%s: the tender was marked released", what)
	}
}

type releasedMessage struct {
	id, firm, to, cc, body string
	parts                  []store.MailPart
}

func (f *tenderFixture) released(t *testing.T) []releasedMessage {
	t.Helper()
	rows, err := f.conn.Query(context.Background(), `SELECT id::text, COALESCE(firm_id::text,''), to_addrs, cc_addrs, body FROM mail_messages WHERE org_id=$1::uuid AND project_id=$2::uuid ORDER BY number`, f.m.orgID, f.project)
	if err != nil {
		t.Fatal(err)
	}
	var out []releasedMessage
	for rows.Next() {
		var m releasedMessage
		if err := rows.Scan(&m.id, &m.firm, &m.to, &m.cc, &m.body); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	rows.Close()
	for i := range out {
		var m store.MailMessage
		f.m.getJSON(t, "/api/projects/"+f.project+"/mail/"+out[i].id, &m)
		out[i].parts = m.Parts
	}
	return out
}

func TestTenderReleaseSendsEachFirmOnlyItsOwn(t *testing.T) {
	f := newTenderFixture(t, 4)
	hits := f.a.jevHits.Load()
	s := f.sheet(t)
	// The issue's own closes field no longer pre-fills anything: the
	// closing is the tender's (tender assembly 4.3).
	if s.Tender.Status != store.TenderIssued || s.Tender.ClosesState != "none" || !s.Release.Ready || len(s.Tenderers) != 4 || s.Tenderers[0].Status != store.TendererInvited ||
		s.Particulars.ProposedClosesOn != "" || s.Particulars.ProposedClosesTime != "17:00" || s.Particulars.Contact != "Jo Smith" ||
		s.Particulars.QuestionsClose != "" || s.Particulars.QuestionsCloseDefault || len(s.Particulars.DocumentIDs) != 2 || s.Addenda == nil || s.Queries == nil {
		t.Fatalf("sheet before release %+v", s)
	}
	// The late switch alone leaves the closing unnamed; clearing it is
	// cleared, with nothing pre-filled; naming one sets it.
	f.m.call(t, http.MethodPatch, f.base(), []byte(`{"accept_late":true}`), http.StatusOK, nil)
	if s = f.sheet(t); s.Tender.ClosesState != "none" || s.Particulars.ProposedClosesOn != "" {
		t.Fatalf("after the late switch: %s %q", s.Tender.ClosesState, s.Particulars.ProposedClosesOn)
	}
	f.m.call(t, http.MethodPatch, f.base(), []byte(`{"closes_on":null}`), http.StatusOK, nil)
	if s = f.sheet(t); s.Tender.ClosesState != "cleared" || s.Particulars.ProposedClosesOn != "" || s.Tender.ClosesAt != nil {
		t.Fatalf("after clearing: %s %q", s.Tender.ClosesState, s.Particulars.ProposedClosesOn)
	}
	// The closing and the late switch before Release; Undo is the change log's.
	f.m.call(t, http.MethodPatch, f.base(), []byte(`{"closes_on":"2099-12-11","closes_time":"14:00","accept_late":false}`), http.StatusOK, nil)
	// Questions close against a closing set, never the request's proposed one (F61).
	if s = f.sheet(t); s.Tender.ClosesAt == nil || s.Tender.ClosesState != "set" || s.Tender.AcceptLate || s.Particulars.ProposedClosesTime != "14:00" ||
		s.Particulars.QuestionsClose != "2099-12-02" || !s.Particulars.QuestionsCloseDefault {
		t.Fatalf("closing not set: %+v", s.Tender)
	}
	// Firm D declines; it gets nothing.
	f.m.call(t, http.MethodPatch, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations/"+f.firms[3], []byte(`{"declined":true,"reason":"Fully booked"}`), http.StatusOK, nil)
	if s = f.sheet(t); s.Tenderers[3].Status != store.TendererDeclined || s.Tenderers[3].DeclinedReason != "Fully booked" || s.Tender.Firms != 3 {
		t.Fatalf("decline %+v", s.Tenderers[3])
	}

	code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00", "accept_late": true})
	if code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	if strings.Contains(text, "/g#t=") {
		t.Fatal("the release answer carries a firm's link")
	}
	ms := f.released(t)
	if len(ms) != 3 {
		t.Fatalf("%d messages, want 3", len(ms))
	}
	for _, m := range ms {
		i := -1
		for j, id := range f.firms {
			if id == m.firm {
				i = j
			}
		}
		if i < 0 || i == 3 || m.to != f.emails[i] || !strings.EqualFold(m.cc, f.email) {
			t.Fatalf("message to %q cc %q firm %s", m.to, m.cc, m.firm)
		}
		for j, other := range f.emails {
			if j != i && (strings.Contains(m.to+m.cc+m.body, other) || strings.Contains(m.body, f.names[j])) {
				t.Fatalf("the message to %s names %s", f.emails[i], other)
			}
		}
		if !strings.Contains(m.body, "/g#t=") || !strings.Contains(m.body, "Friday 11 December 2099, 5:00 pm") || !strings.Contains(m.body, "may be considered") {
			t.Fatalf("body %q", m.body)
		}
		// The sheet is attached; the documents are listed, not attached.
		if len(m.parts) != 3 || m.parts[0].Skipped != "" || m.parts[1].Skipped != "listed" || m.parts[2].Skipped != "listed" || m.parts[1].DocumentID != f.docs[0] {
			t.Fatalf("parts %+v", m.parts)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM guest_grants WHERE org_id=$1::uuid AND kind='package' AND package_id=$2::uuid AND expires_at BETWEEN now() + interval '179 days' AND now() + interval '181 days'`, f.m.orgID, f.pkg); n != 3 {
		t.Fatalf("%d links made, want 3", n)
	}
	if n := f.count(t, `SELECT count(*) FROM guest_grants WHERE org_id=$1::uuid AND firm_id=$2::uuid`, f.m.orgID, f.firms[3]); n != 0 {
		t.Fatal("the declined firm got a link")
	}
	// The record and chat show each body with its link token hidden; the
	// outbox sends it whole (the token is read from the stored body above).
	for _, m := range ms {
		token := m.body[strings.Index(m.body, "/g#t=")+5:][:64]
		var read store.MailMessage
		f.m.getJSON(t, "/api/projects/"+f.project+"/mail/"+m.id, &read)
		chat := f.m.plainRead(t, f.project, "mail&part="+m.id)
		if strings.Contains(read.Body, token) || !strings.Contains(read.Body, "/g#t=…") || strings.Contains(chat, token) || !strings.Contains(chat, "listed, download from link") {
			t.Fatalf("a read shows the link token: %s | %s", read.Body, chat)
		}
	}
	// Every message goes; none attaches a document's bytes.
	for _, m := range ms {
		f.waitStatus(t, m.id, "sent")
	}
	for _, k := range f.sink.Kept() {
		if !bytes.Contains(k.Msg, []byte("/g#t=")) || bytes.Contains(k.Msg, []byte("/g#t=…")) {
			t.Fatal("the sent message lost its link")
		}
		if len(k.To) != 2 || bytes.Contains(k.Msg, []byte("tender plan")) || bytes.Contains(k.Msg, []byte("tender section")) {
			t.Fatalf("sent to %v, or with a document attached", k.To)
		}
	}
	s = f.sheet(t)
	if s.Tender.Status != store.TenderOut || !strings.HasPrefix(s.Tender.Words, "Out to tender") || s.Tender.ReleasedAt == nil || !s.Tender.AcceptLate ||
		s.Tenderers[0].Status != store.TendererSent || s.Tenderers[0].Transmittal == 0 || !s.Tenderers[0].Linked || s.Release.Ready || s.Particulars.ValidUntil != "2100-03-11" {
		t.Fatalf("sheet after release %+v %+v", s.Tender, s.Tenderers[0])
	}
	if len(s.History) < 2 || s.History[len(s.History)-1].Kind != "released" && s.History[len(s.History)-2].Kind != "released" {
		t.Fatalf("history %+v", s.History)
	}
	// The board says the same.
	var board struct {
		Packages map[string][]map[string]any    `json:"packages"`
		Tenders  map[string]store.PackageTender `json:"tenders"`
	}
	f.m.getJSON(t, "/api/projects/"+f.project+"/procurement/board", &board)
	if board.Tenders[f.pkg].Status != store.TenderOut || board.Packages[f.pkg][0]["tender_status"] != store.TendererSent {
		t.Fatalf("board %+v %+v", board.Tenders[f.pkg], board.Packages[f.pkg])
	}
	// The firm's own link opens its page, out to tender; opening it moves its status.
	token := ms[0].body[strings.Index(ms[0].body, "/g#t=")+5:][:64]
	jar, _ := cookiejar.New(nil)
	g := &guest{f: &guestFixture{a: f.a}, client: &http.Client{Jar: jar}, token: token}
	if code, raw := g.raw(t, http.MethodPost, "/api/guest/session", []byte(`{"token":"`+token+`"}`), true); code != http.StatusNoContent {
		t.Fatalf("exchange = %d %s", code, raw)
	}
	var page store.GuestPageView
	_, raw := g.raw(t, http.MethodGet, "/api/guest", nil, false)
	if err := json.Unmarshal([]byte(raw), &page); err != nil || page.Quote == nil || !page.Quote.Released || !page.Quote.OutToTender || page.Quote.ClosesAt == nil || len(page.Documents) != 2 || !page.UntilDecided {
		t.Fatalf("page %s", raw)
	}
	if s = f.sheet(t); s.Tenderers[0].Status != store.TendererOpened {
		t.Fatalf("after the open %+v", s.Tenderers[0])
	}
	// Download all: the two transmittal documents, nothing else.
	g.share = page.Share
	resp := g.send(t, http.MethodGet, "/api/guest/documents.zip", nil, false, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("zip = %d %s", resp.StatusCode, body)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 3 || zr.File[0].Name != "Town planner RFP issue 1.pdf" || zr.File[1].Name != "A-101 Plan.pdf" || zr.File[2].Name != "A-201 Section.pdf" {
		t.Fatalf("zip %v %v", err, zr)
	}

	// Release is once.
	if code, text := f.release(t, map[string]any{}); code != http.StatusConflict {
		t.Fatalf("second release = %d %s", code, text)
	}
	if code := f.m.status(t, http.MethodPatch, f.base(), []byte(`{"accept_late":false}`)); code != http.StatusConflict {
		t.Fatalf("patch after release = %d", code)
	}
	if f.a.jevHits.Load() != hits {
		t.Fatal("the tender period called Jev")
	}
}

// A cap hit on the fourth message sends none and makes no link.
func TestTenderReleaseIsAllOrNothing(t *testing.T) {
	f := newTenderFixture(t, 4)
	sibling := f.m.createProject(t, "Sibling")
	if _, err := f.conn.Exec(context.Background(), `INSERT INTO mail_messages(org_id,id,project_id,message_id,sender,to_addrs,status,direction,thread_id,number,send_status)
SELECT $1::uuid, g.id, $2::uuid, '<cap-'||g.n||'@x>', 'x@example.test', 'a@b.example', 'filed', 'out', g.id, g.n, 'sent'
FROM (SELECT gen_random_uuid() AS id, n FROM generate_series(1,97) n) g`, f.m.orgID, sibling); err != nil {
		t.Fatal(err)
	}
	code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"})
	if code != http.StatusTooManyRequests {
		t.Fatalf("release over the cap = %d %s", code, text)
	}
	f.nothingReleased(t, "over the cap")
	if s := f.sheet(t); s.Tender.Status != store.TenderIssued || s.Tenderers[0].Status != store.TendererInvited {
		t.Fatalf("after a refused release %+v", s.Tender)
	}
}

func TestTenderReleaseRefusals(t *testing.T) {
	ctx := context.Background()
	f := newTenderFixture(t, 2)
	// A firm with no email blocks Release, by name.
	if _, err := f.conn.Exec(ctx, `UPDATE firms SET email='' WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, f.firms[1]); err != nil {
		t.Fatal(err)
	}
	if s := f.sheet(t); s.Release.Ready || len(s.Release.NoEmail) != 1 || s.Release.NoEmail[0] != f.firms[1] {
		t.Fatalf("release check %+v", s.Release)
	}
	if code, text := f.release(t, map[string]any{}); code != http.StatusConflict || !strings.Contains(text, f.names[1]) {
		t.Fatalf("no email = %d %s", code, text)
	}
	f.nothingReleased(t, "no email")
	// Declined, it no longer blocks; a closing in the past does.
	f.m.call(t, http.MethodPatch, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations/"+f.firms[1], []byte(`{"declined":true}`), http.StatusOK, nil)
	if code, _ := f.release(t, map[string]any{"closes_on": "2020-01-01"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("past closing = %d", code)
	}
	if code, _ := f.release(t, map[string]any{"closes_on": "12/11/2099"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("malformed closing = %d", code)
	}
	f.nothingReleased(t, "bad closing")
	// Another org cannot read or release this tender.
	foreign := f.a.member(t, newUUID(t))
	if got := foreign.status(t, http.MethodGet, f.base(), nil); got != http.StatusNotFound {
		t.Fatalf("foreign read = %d", got)
	}
	if got := foreign.status(t, http.MethodPost, f.base()+"/release", []byte(`{}`)); got != http.StatusNotFound {
		t.Fatalf("foreign release = %d", got)
	}
	// An archived project releases nothing.
	f.m.call(t, http.MethodPut, "/api/projects/"+f.project+"/archived", []byte(`{"archived":true}`), http.StatusNoContent, nil)
	if code, text := f.release(t, map[string]any{}); code != http.StatusConflict {
		t.Fatalf("archived = %d %s", code, text)
	}
	f.nothingReleased(t, "archived")
}

// Chat's two operations apply at once and the change log puts them back;
// Release is never an operation.
func TestTenderOperationsUndo(t *testing.T) {
	f := newTenderFixture(t, 2)
	declined := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.decline_firm", map[string]any{"package": f.pkg, "firm": f.names[0], "reason": "No capacity"}))
	if declined.ChangeID == "" || f.sheet(t).Tenderers[0].Status != store.TendererDeclined {
		t.Fatalf("decline %+v", declined)
	}
	f.m.undo(t, f.project, declined.ChangeID, http.StatusOK)
	if s := f.sheet(t); s.Tenderers[0].Status != store.TendererInvited || s.Tenderers[0].DeclinedReason != "" {
		t.Fatalf("undo left %+v", s.Tenderers[0])
	}
	set := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.set_tender", map[string]any{"package": f.pkg, "closes_on": "2099-10-02", "accept_late": false}))
	if s := f.sheet(t); s.Tender.ClosesAt == nil || s.Tender.AcceptLate || set.ChangeID == "" {
		t.Fatalf("set %+v", s.Tender)
	}
	f.m.undo(t, f.project, set.ChangeID, http.StatusOK)
	if s := f.sheet(t); s.Tender.ClosesAt != nil || !s.Tender.AcceptLate {
		t.Fatalf("undo left %+v", s.Tender)
	}
	if text := f.m.plainRead(t, f.project, "tender&part="+f.pkg); !strings.Contains(text, f.names[0]) || !strings.Contains(text, "Issued") {
		t.Fatalf("chat read:\n%s", text)
	}
	_ = time.Now
}

// Release is refused for a package whose RFP is not issued, and for an
// awarded one; SetTender refuses an awarded package too.
func TestTenderReleaseRefusedUnissuedOrAwarded(t *testing.T) {
	ctx := context.Background()
	f := newTenderFixture(t, 1)
	issued := f.pkg
	// A second package, its firm invited with an email, and no RFP at all.
	var other struct {
		ID string `json:"id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/rows", []byte(`{"discipline_id":"consultant.architect"}`), http.StatusCreated, &other)
	f.pkg = other.ID
	var inv struct {
		FirmID string `json:"firm_id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations", []byte(`{"name":"Unissued Architects"}`), http.StatusCreated, &inv)
	if _, err := f.conn.Exec(ctx, `UPDATE firms SET email='arch@unissued.example' WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, inv.FirmID); err != nil {
		t.Fatal(err)
	}
	if s := f.sheet(t); s.Tender.Status != store.TenderDraft || s.Release.Ready {
		t.Fatalf("unissued sheet %+v %+v", s.Tender, s.Release)
	}
	if code, text := f.release(t, map[string]any{}); code != http.StatusConflict || !strings.Contains(text, "Choose the tender document") {
		t.Fatalf("unissued release = %d %s", code, text)
	}
	f.nothingReleased(t, "unissued")

	// Award the issued package, as the award tests store one.
	f.pkg = issued
	sub := newUUID(t)
	if _, err := f.conn.Exec(ctx, `INSERT INTO submissions (org_id,id,project_id,package_id,firm_id,filename,status,received_on) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,'fee.pdf','received','2026-11-20')`,
		f.m.orgID, sub, f.project, f.pkg, f.firms[0]); err != nil {
		t.Fatal(err)
	}
	prep := f.m.do(t, http.MethodPost, "/api/projects/"+f.project+"/cost-plan/prepare", []byte(`{}`))
	prep.Body.Close()
	if _, err := f.conn.Exec(ctx, `WITH item AS (INSERT INTO cost_items (org_id,project_id,id,created_in_version_id)
 SELECT org_id, project_id, gen_random_uuid(), draft_version_id FROM cost_plans WHERE org_id=$1::uuid AND project_id=$2::uuid RETURNING id)
INSERT INTO awards (org_id,id,project_id,package_id,submission_id,parent_item_id,parent_created,created_by) SELECT $1::uuid,gen_random_uuid(),$2::uuid,$3::uuid,$4::uuid,item.id,false,$5::uuid FROM item`, f.m.orgID, f.project, f.pkg, sub, f.user); err != nil {
		t.Fatal(err)
	}
	if s := f.sheet(t); s.Tender.Status != store.TenderAwarded || s.Tenderers[0].Status != store.TendererSuccessful || s.Release.Ready {
		t.Fatalf("awarded sheet %+v %+v", s.Tender, s.Tenderers)
	}
	if code, text := f.release(t, map[string]any{}); code != http.StatusConflict || !strings.Contains(text, "awarded") {
		t.Fatalf("awarded release = %d %s", code, text)
	}
	if code := f.m.status(t, http.MethodPatch, f.base(), []byte(`{"accept_late":false}`)); code != http.StatusConflict {
		t.Fatalf("patch on an awarded package = %d", code)
	}
	f.nothingReleased(t, "awarded")
}

// A firm whose Release message failed every attempt shows not sent.
func TestTenderReleaseFailedSendShows(t *testing.T) {
	f := newTenderFixture(t, 1)
	f.sink.Fail = errors.New("mail service down")
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	f.waitStatus(t, f.released(t)[0].id, "failed")
	if s := f.sheet(t); s.Tenderers[0].Status != store.TendererSendFailed || s.Tenderers[0].SendStatus != "failed" {
		t.Fatalf("after a failed send %+v", s.Tenderers[0])
	}
	// Retry answers the message with its link token hidden.
	f.sink.Fail = nil
	id := f.released(t)[0].id
	code, text, _ := f.retry(t, id)
	if code != http.StatusAccepted || strings.Contains(text, f.released(t)[0].body[strings.Index(f.released(t)[0].body, "/g#t=")+5:][:64]) || !strings.Contains(text, "/g#t=…") {
		t.Fatalf("retry = %d %s", code, text)
	}
}

// A closing time the PM did not give is refused by the figure check, as
// a date is; the 17:00 default needs no words.
func TestChatRefusesAClosingTimeNobodyGave(t *testing.T) {
	var pkg string
	_, m, project, model := chatApp(t, func(n int, conv llm.Conversation) llm.Turn {
		switch n {
		case 1:
			return applyCall("procurement", true, op("procurement.set_tender", map[string]any{"package": pkg, "closes_on": "2099-12-11", "closes_time": "14:00"}))
		case 2:
			if last := string(conv.History[len(conv.History)-1]); !strings.Contains(last, "Say the figure") || !strings.Contains(last, "14:00") {
				t.Errorf("the refusal was not fed back: %s", last)
			}
			return llm.Turn{Text: "What time should it close?"}
		case 3:
			return applyCall("procurement", true, op("procurement.set_tender", map[string]any{"package": pkg, "closes_on": "2099-12-11", "closes_time": "14:00"}))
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
	m.chat(t, project, "", "Set the planner tender to close on 11 December 2099")
	if s := sheet(); s.Tender.ClosesAt != nil || model.calls() != 2 {
		t.Fatalf("a closing time nobody gave was set (%d calls): %+v", model.calls(), s.Tender)
	}
	m.chat(t, project, "", "Set the planner tender to close on 11 December 2099 at 2 pm")
	if s := sheet(); s.Tender.ClosesAt == nil || s.Tender.ClosesAt.In(store.SydneyLocation()).Format("15:04") != "14:00" {
		t.Fatalf("the PM's own time was not set: %+v", s.Tender)
	}
}

// The Tender sheet's email cell writes the firm record: a bad address is
// refused, a stale version conflicts, a firm not invited on this package is
// not found, another org cannot write it, and the added email unblocks
// Release.
func TestTendererEmailWritesTheFirm(t *testing.T) {
	ctx := context.Background()
	f := newTenderFixture(t, 2)
	if _, err := f.conn.Exec(ctx, `UPDATE firms SET email='' WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, f.firms[1]); err != nil {
		t.Fatal(err)
	}
	path := "/api/projects/" + f.project + "/procurement/packages/" + f.pkg + "/invitations/" + f.firms[1] + "/email"
	before := f.sheet(t).Tenderers[1]
	f.m.call(t, http.MethodPut, path, []byte(`{"email":"Jo <jo@x.example>"}`), http.StatusUnprocessableEntity, nil)
	f.m.call(t, http.MethodPut, path, []byte(`{"email":"not an email"}`), http.StatusUnprocessableEntity, nil)
	f.m.call(t, http.MethodPut, path, []byte(`{}`), http.StatusBadRequest, nil)
	f.m.call(t, http.MethodPut, path, []byte(fmt.Sprintf(`{"email":"a@b.example","version":%d}`, before.FirmVersion+5)), http.StatusConflict, nil)
	foreign := f.a.member(t, newUUID(t))
	if got := foreign.status(t, http.MethodPut, path, []byte(`{"email":"a@b.example"}`)); got != http.StatusNotFound {
		t.Fatalf("foreign write = %d", got)
	}
	other := "/api/projects/" + f.project + "/procurement/packages/" + f.pkg + "/invitations/" + newUUID(t) + "/email"
	f.m.call(t, http.MethodPut, other, []byte(`{"email":"a@b.example"}`), http.StatusNotFound, nil)
	if s := f.sheet(t); s.Release.Ready {
		t.Fatalf("refused writes unblocked Release: %+v", s.Release)
	}
	var got store.Tenderer
	f.m.call(t, http.MethodPut, path, []byte(fmt.Sprintf(`{"email":" office@second.example ","version":%d}`, before.FirmVersion)), http.StatusOK, &got)
	if got.Email != "office@second.example" || got.FirmVersion != before.FirmVersion+1 {
		t.Fatalf("written %+v", got)
	}
	if s := f.sheet(t); !s.Release.Ready || s.Tenderers[1].Email != "office@second.example" {
		t.Fatalf("after email %+v %+v", s.Release, s.Tenderers[1])
	}
}

func (f *tenderFixture) retry(t *testing.T, id string) (int, string, error) {
	t.Helper()
	resp := f.m.do(t, http.MethodPost, "/api/projects/"+f.project+"/transmittals", []byte(`{"retry":"`+id+`"}`))
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(text), err
}
