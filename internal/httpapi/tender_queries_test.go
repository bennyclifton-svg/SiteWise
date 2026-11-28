package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/identity"
	"sitewise/internal/latency"
	"sitewise/internal/program"
	"sitewise/internal/store"
)

// Tender management, slice 4 (docs/plans/2026-11-26-tender-management.md,
// sections 3.4, 5.3 and 8; the brief's rules 2 and 3): a firm's question
// lands as TQ-n with its firm, package and the server's time; a firm sees
// only its own; no notice, email or page names who asked; a query is
// answered when its addendum is issued, never by the draft; a private
// answer is never in an addendum. Every firm and question is invented.

// firmGuest opens firm i's link from its Release message.
func (f *tenderFixture) firmGuest(t *testing.T, i int) *guest {
	t.Helper()
	for _, m := range f.released(t) {
		if m.firm != f.firms[i] || !strings.Contains(m.body, "/g#t=") {
			continue
		}
		token := m.body[strings.Index(m.body, "/g#t=")+5:][:64]
		jar, _ := cookiejar.New(nil)
		g := &guest{f: &guestFixture{a: f.a}, client: &http.Client{Jar: jar}, token: token}
		if code, raw := g.raw(t, http.MethodPost, "/api/guest/session", []byte(`{"token":"`+token+`"}`), true); code != http.StatusNoContent {
			t.Fatalf("exchange = %d %s", code, raw)
		}
		guestPage(t, g)
		return g
	}
	t.Fatalf("no release message for firm %d", i)
	return nil
}

// guestPage reads the link page, and keeps its share id for later requests.
func guestPage(t *testing.T, g *guest) (store.GuestPageView, string) {
	t.Helper()
	var p store.GuestPageView
	code, raw := g.raw(t, http.MethodGet, "/api/guest", nil, false)
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &p) != nil {
		t.Fatalf("page = %d %s", code, raw)
	}
	g.share = p.Share
	return p, raw
}

func ask(t *testing.T, g *guest, question string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"question": question})
	return g.raw(t, http.MethodPost, "/api/guest/question", body, true)
}

func (f *tenderFixture) register(t *testing.T) []delivery.Item {
	t.Helper()
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	f.m.getJSON(t, "/api/projects/"+f.project+"/delivery", &view)
	return view.Items
}

// setClosing moves the released tender's closing, as the clock would.
func (f *tenderFixture) setClosing(t *testing.T, at time.Time) {
	t.Helper()
	if _, err := f.conn.Exec(context.Background(), `UPDATE package_tenders SET closes_at=$3 WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg, at); err != nil {
		t.Fatal(err)
	}
}

func TestFirmQuestionLandsAsTenderQuery(t *testing.T) {
	f := releasedTender(t, 2)
	hits := f.a.jevHits.Load()
	a, b := f.firmGuest(t, 0), f.firmGuest(t, 1)
	p, _ := guestPage(t, a)
	if p.Questions == nil || !p.Questions.Open || p.Questions.ClosesOn != "2099-12-02" || p.Questions.Max != 2000 || len(p.Questions.Asked) != 0 {
		t.Fatalf("questions before any %+v", p.Questions)
	}
	before := time.Now().Add(-time.Second)
	// Plain text: markup is kept as the characters typed, never as HTML.
	asked := "Is the <b>scaffold</b> by others?\nSee A-401."
	if code, raw := ask(t, a, asked); code != http.StatusCreated || strings.Contains(raw, f.names[0]) {
		t.Fatalf("ask = %d %s", code, raw)
	}
	if code, raw := ask(t, b, "Bravo's own question about the box gutter"); code != http.StatusCreated {
		t.Fatalf("ask = %d %s", code, raw)
	}
	items := f.register(t)
	if len(items) != 2 {
		t.Fatalf("%d register rows", len(items))
	}
	q := items[0]
	d := delivery.TenderQuery(q.Content)
	at, err := time.Parse(time.RFC3339, d.AskedAt)
	today := store.SydneyDate(time.Now())
	due, _ := program.BusinessDayAfter(program.Calendar{}, today, 5)
	if q.Kind != "tender_query" || q.Number == nil || *q.Number != 1 || delivery.Label(q.Kind, *q.Number) != "TQ-1" || q.PackageID != f.pkg || d.FirmID != f.firms[0] || d.RaisedBy != f.names[0] ||
		d.Question != asked || q.Title != "Is the <b>scaffold</b> by others?" || d.AskedVia != "link" || err != nil || at.Before(before) || at.After(time.Now().Add(time.Second)) ||
		d.AskedOn == nil || *d.AskedOn != today || q.Status != "open" || q.With != "You" || q.StatusWords != "Open" ||
		q.TargetDate == nil || *q.TargetDate != due || q.DueBasis != "default" {
		t.Fatalf("TQ-1 %+v details %+v", q, d)
	}
	if n := *items[1].Number; n != 2 || delivery.TenderQuery(items[1].Content).FirmID != f.firms[1] {
		t.Fatalf("TQ-2 %+v", items[1])
	}
	// The sheet's Queries band, and its history.
	s := f.sheet(t)
	if len(s.Queries) != 2 || s.Queries[0].Label != "TQ-1" || s.Queries[0].FirmName != f.names[0] || s.Queries[0].Words != "Open" || s.Queries[0].Due == nil || *s.Queries[0].Due != due || s.Queries[0].ID != q.ID {
		t.Fatalf("sheet queries %+v", s.Queries)
	}
	found := false
	for _, h := range s.History {
		found = found || h.Kind == "query" && strings.Contains(h.Words, "TQ-1 asked by "+f.names[0])
	}
	if !found {
		t.Fatalf("history %+v", s.History)
	}
	// Each firm's page shows its own question only, as text, and names no
	// other firm.
	pa, rawA := guestPage(t, a)
	if len(pa.Questions.Asked) != 1 || pa.Questions.Asked[0].Question != asked || pa.Questions.Asked[0].State != "sent" || pa.Questions.Asked[0].AskedAt.Before(before) {
		t.Fatalf("firm A's page %+v", pa.Questions)
	}
	if strings.Contains(rawA, "Bravo") || strings.Contains(rawA, f.names[1]) || strings.Contains(rawA, f.emails[1]) || strings.Contains(rawA, f.firms[1]) {
		t.Fatalf("firm A's page shows firm B: %s", rawA)
	}
	pb, rawB := guestPage(t, b)
	if len(pb.Questions.Asked) != 1 || strings.Contains(rawB, "scaffold") || strings.Contains(rawB, f.names[0]) {
		t.Fatalf("firm B's page %s", rawB)
	}
	// Refused: nothing typed, and too long.
	if code, _ := ask(t, a, "  \n "); code != http.StatusUnprocessableEntity {
		t.Fatalf("empty question = %d", code)
	}
	if code, _ := ask(t, a, strings.Repeat("x", 2001)); code != http.StatusUnprocessableEntity {
		t.Fatalf("long question = %d", code)
	}
	if code, _ := ask(t, a, strings.Repeat("é", 2000)); code != http.StatusCreated {
		t.Fatalf("2,000 characters = %d", code)
	}
	// Another organisation reads none of it.
	other := f.a.member(t, newUUID(t))
	if code := other.status(t, http.MethodGet, f.base(), nil); code != http.StatusNotFound && code != http.StatusForbidden {
		t.Fatalf("another org's sheet = %d", code)
	}
	if code := other.status(t, http.MethodPatch, "/api/projects/"+f.project+"/delivery/"+q.ID, []byte(`{"version":1,"status":"withdrawn"}`)); code != http.StatusNotFound && code != http.StatusForbidden {
		t.Fatalf("another org's withdraw = %d", code)
	}
	if f.a.jevHits.Load() != hits {
		t.Fatal("a question called Jev")
	}
}

// A question is taken only from a firm not declined, on a package out to
// tender, before questions close; a link asks only on its own package.
func TestGuestQuestionRefusals(t *testing.T) {
	f := releasedTender(t, 3)
	first := f.pkg
	a, c := f.firmGuest(t, 0), f.firmGuest(t, 2)
	rows := func() int {
		return f.count(t, `SELECT count(*) FROM project_delivery_items WHERE org_id=$1::uuid AND kind='tender_query'`, f.m.orgID)
	}
	// Declined: no Questions section, and no question taken.
	f.m.call(t, http.MethodPatch, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations/"+f.firms[2], []byte(`{"declined":true,"reason":"Full"}`), http.StatusOK, nil)
	if p, _ := guestPage(t, c); p.Questions != nil {
		t.Fatalf("a declined firm's page offers questions %+v", p.Questions)
	}
	if code, raw := ask(t, c, "May we still ask?"); code != http.StatusConflict || rows() != 0 {
		t.Fatalf("declined ask = %d %s", code, raw)
	}
	// A second package, released: firm A's link on the first asks only there.
	firms, names, emails := f.firms, f.names, f.emails
	f.addPackageOf(t, 1, "consultant.civil")
	second := f.pkg
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00", "accept_late": true}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	f.pkg, f.firms, f.names, f.emails = first, firms, names, emails
	body, _ := json.Marshal(map[string]string{"question": "On which package?", "package_id": second, "firm_id": f.firms[0]})
	if code, raw := a.raw(t, http.MethodPost, "/api/guest/question", body, true); code != http.StatusCreated {
		t.Fatalf("ask = %d %s", code, raw)
	}
	if n := f.count(t, `SELECT count(*) FROM project_delivery_items WHERE org_id=$1::uuid AND kind='tender_query' AND package_id=$2::uuid`, f.m.orgID, first); n != 1 || rows() != 1 {
		t.Fatalf("the question did not land on the link's own package: %d of %d", n, rows())
	}
	// No origin, or another link's share id: refused before anything is read.
	if code, _ := a.raw(t, http.MethodPost, "/api/guest/question", []byte(`{"question":"x"}`), false); code != http.StatusForbidden {
		t.Fatalf("no origin = %d", code)
	}
	share := a.share
	a.share = c.share
	if code, _ := ask(t, a, "x"); code != http.StatusConflict || rows() != 1 {
		t.Fatalf("another link's page = %d", code)
	}
	a.share = share
	// After questions close (released ten days ago with the closing two
	// days off, so the default cut-off is past; it is never before the day
	// of Release): the page says so, and no question is taken.
	f.setClosing(t, time.Now().Add(48*time.Hour))
	if _, err := f.conn.Exec(context.Background(), `UPDATE package_tenders SET released_at=now()-interval '10 days' WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg); err != nil {
		t.Fatal(err)
	}
	p, _ := guestPage(t, a)
	if p.Questions == nil || p.Questions.Open || !strings.HasPrefix(p.Questions.Closed, "Questions closed on ") || len(p.Questions.Asked) != 1 {
		t.Fatalf("after questions close %+v", p.Questions)
	}
	if code, raw := ask(t, a, "One more?"); code != http.StatusConflict || !strings.HasPrefix(raw, "Questions closed on ") || rows() != 1 {
		t.Fatalf("ask after questions close = %d %s", code, raw)
	}
	// After closing: none, though the firm still sees what it asked.
	f.setClosing(t, time.Now().Add(-time.Hour))
	p, _ = guestPage(t, a)
	if p.Questions == nil || p.Questions.Open || p.Questions.Closed != "" || len(p.Questions.Asked) != 1 {
		t.Fatalf("after closing %+v", p.Questions)
	}
	if code, _ := ask(t, a, "After closing?"); code != http.StatusConflict || rows() != 1 {
		t.Fatalf("ask after closing = %d", code)
	}
	// A firm that never asked sees no Questions section once closed.
	if p, _ := guestPage(t, f.firmGuest(t, 1)); p.Questions != nil {
		t.Fatalf("closed, nothing asked %+v", p.Questions)
	}
	// A withdrawn link asks nothing.
	f.setClosing(t, time.Now().Add(90*24*time.Hour))
	if _, err := f.conn.Exec(context.Background(), `UPDATE guest_grants SET revoked_at=now() WHERE org_id=$1::uuid AND firm_id=$2::uuid`, f.m.orgID, f.firms[0]); err != nil {
		t.Fatal(err)
	}
	if code, _ := ask(t, a, "Withdrawn?"); code != http.StatusUnauthorized || rows() != 1 {
		t.Fatalf("withdrawn link ask = %d", code)
	}
}

func TestGuestQuestionRateLimit(t *testing.T) {
	f := releasedTender(t, 2)
	a := f.firmGuest(t, 0)
	for i := 0; i < 10; i++ {
		if code, raw := ask(t, a, fmt.Sprintf("Question %d?", i+1)); code != http.StatusCreated {
			t.Fatalf("question %d = %d %s", i+1, code, raw)
		}
	}
	if code, _ := ask(t, a, "The eleventh?"); code != http.StatusTooManyRequests {
		t.Fatalf("the eleventh question in an hour = %d", code)
	}
	// The limit is the link's own: another firm still asks.
	if code, _ := ask(t, f.firmGuest(t, 1), "Ours?"); code != http.StatusCreated {
		t.Fatalf("another firm = %d", code)
	}
	if n := len(f.sheet(t).Queries); n != 11 {
		t.Fatalf("%d queries", n)
	}
}

// TQ numbers run across the project in their own run; the due date is the
// RFI period from the day asked, or the package's questions close if earlier.
func TestTenderQueryNumberingAndDue(t *testing.T) {
	f := releasedTender(t, 2)
	first := f.pkg
	today := store.SydneyDate(time.Now())
	add := func(fields map[string]any) opsReply {
		t.Helper()
		fields["kind"] = "tender_query"
		return f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", fields))
	}
	// An RFI takes no TQ number, and a query no RFI number.
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "An RFI", "question": "?"}))
	add(map[string]any{"package": first, "question": "Phone call: is the roof sheeting Colorbond?", "raised_by": "phone call"})
	if code, _ := ask(t, f.firmGuest(t, 0), "By the link?"); code != http.StatusCreated {
		t.Fatal("ask failed")
	}
	// A second package: its queries continue the project's run.
	f.addPackageOf(t, 1, "consultant.civil")
	second := f.pkg
	f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00", "accept_late": true})
	add(map[string]any{"package": second, "question": "On the second package?", "firm": f.names[0]})
	labels := map[string]string{}
	var typed delivery.Item
	for _, it := range f.register(t) {
		labels[delivery.Label(it.Kind, *it.Number)] = it.PackageID
		if it.Kind == "tender_query" && *it.Number == 1 {
			typed = it
		}
	}
	if len(labels) != 4 || labels["RFI-001"] != "" || labels["TQ-1"] != first || labels["TQ-2"] != first || labels["TQ-3"] != second {
		t.Fatalf("numbers %v", labels)
	}
	d := delivery.TenderQuery(typed.Content)
	period, _ := program.BusinessDayAfter(program.Calendar{}, today, 5)
	if d.AskedVia != "typed" || d.RaisedBy != "phone call" || d.FirmID != "" || *d.AskedOn != today || *typed.TargetDate != period || typed.DueBasis != "default" || typed.With != "You" {
		t.Fatalf("typed query %+v %+v", typed, d)
	}
	// A firm that is not on the package is refused; so is a typed answered_in.
	f.pkg = first
	f.m.ops(t, f.project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", map[string]any{"kind": "tender_query", "package": first, "question": "Whose?", "firm": "Nobody Pty Ltd"}))
	f.m.ops(t, f.project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", map[string]any{"kind": "tender_query", "package": first, "question": "Whose?", "details": map[string]any{"answered_in": newUUID(t)}}))
	f.m.ops(t, f.project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", map[string]any{"kind": "tender_query", "question": "No package"}))
	raw, _ := json.Marshal(map[string]any{"kind": "tender_query", "title": "Forged", "status": "answered", "package_id": first,
		"details": map[string]any{"question": "Forged?", "asked_via": "link", "asked_on": today, "answered_in": newUUID(t)}})
	if code := f.m.status(t, http.MethodPost, "/api/projects/"+f.project+"/delivery", raw); code != http.StatusUnprocessableEntity {
		t.Fatalf("a typed answered_in = %d", code)
	}
	// The project's own response time: three working days.
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.settings", map[string]any{"rfi_response_days": 3}))
	add(map[string]any{"package": first, "question": "Three days?"})
	three, _ := program.BusinessDayAfter(program.Calendar{}, today, 3)
	// Questions close earlier than the period: closing in two weeks puts the
	// default cut-off (7 working days before) inside the next 3 working days
	// or behind today; when it is still ahead, it is the due date.
	closes := time.Now().Add(14 * 24 * time.Hour)
	f.setClosing(t, closes)
	cut, _ := program.BusinessDayBefore(program.Calendar{}, store.SydneyDate(closes), 7)
	if s := f.sheet(t); s.Particulars.QuestionsClose != cut {
		t.Fatalf("questions close %s, want %s", s.Particulars.QuestionsClose, cut)
	}
	add(map[string]any{"package": first, "question": "Before the cut-off?"})
	wantDue, wantBasis := three, "project"
	if cut < three && cut >= today {
		wantDue, wantBasis = cut, "questions_close"
	}
	s := f.sheet(t)
	last := s.Queries[len(s.Queries)-1]
	prev := s.Queries[len(s.Queries)-2]
	if prev.Due == nil || *prev.Due != three || prev.DueBasis != "project" {
		t.Fatalf("project period: due %v basis %s", prev.Due, prev.DueBasis)
	}
	if last.Due == nil || *last.Due != wantDue || last.DueBasis != wantBasis {
		t.Fatalf("due %v basis %s, want %s %s", last.Due, last.DueBasis, wantDue, wantBasis)
	}
	// A typed due date is kept, and says so.
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": last.Label, "target_date": "2099-01-05"}))
	s = f.sheet(t)
	if last = s.Queries[len(s.Queries)-1]; *last.Due != "2099-01-05" || last.DueBasis != "typed" {
		t.Fatalf("typed due %v %s", last.Due, last.DueBasis)
	}
}

func pdfText(t *testing.T, body []byte) string {
	t.Helper()
	text, err := identity.Extract(context.Background(), "pdf", bytes.NewReader(body), int64(len(body)), identity.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, r := range text.Runs {
		b.WriteString(r.Text + "\n")
	}
	return b.String()
}

// A picked query is answered by the issue, never by the draft; the notice,
// the emails and the link pages never name the firm that asked.
func TestQueryAnsweredOnIssueWithoutNamingTheAsker(t *testing.T) {
	f := releasedTender(t, 3)
	a, b := f.firmGuest(t, 0), f.firmGuest(t, 1)
	release := len(f.released(t))
	asker := f.names[0]
	if code, _ := ask(t, a, "Is scaffold by others?"); code != http.StatusCreated {
		t.Fatal("ask failed")
	}
	if code, _ := ask(t, b, "Second firm's question"); code != http.StatusCreated {
		t.Fatal("ask failed")
	}
	qs := f.sheet(t).Queries
	// Wording that names a firm on the package is a warning on the draft;
	// Issue is refused until the PM has checked it, and nothing is sent.
	named := f.draft(t, map[string]any{"answers": []map[string]string{{"question": asker + " asked whether scaffold is by others", "answer": "No.", "query_id": qs[0].ID}}}, http.StatusOK)
	if len(named.NameWarnings) != 1 || named.NameWarnings[0] != asker {
		t.Fatalf("name warnings %v", named.NameWarnings)
	}
	if s := f.sheet(t); s.AddendumDraft == nil || len(s.AddendumDraft.NameWarnings) != 1 {
		t.Fatalf("the sheet's draft carries no warning %+v", s.AddendumDraft)
	}
	if code, text := f.issue(t, named.ReportID); code != http.StatusConflict || !strings.Contains(text, "The wording names "+asker) || len(f.sinceRelease(t, release)) != 0 {
		t.Fatalf("issue of wording naming the asker = %d %s", code, text)
	}
	if q := f.sheet(t).Queries[0]; q.Status != "open" {
		t.Fatalf("a refused issue answered the query %+v", q)
	}
	f.m.call(t, http.MethodDelete, f.addenda()+"/"+named.ReportID, nil, http.StatusNoContent, nil)
	// One query twice, a query of another project, and a row that is no query.
	twice, _ := json.Marshal(map[string]any{"answers": []map[string]string{{"question": "Q", "answer": "A", "query_id": qs[0].ID}, {"question": "Q2", "answer": "A2", "query_id": qs[0].ID}}})
	if code, _ := f.m.text(t, http.MethodPost, f.addenda(), twice); code != http.StatusUnprocessableEntity {
		t.Fatalf("one query answered twice = %d", code)
	}
	unknown, _ := json.Marshal(map[string]any{"answers": []map[string]string{{"question": "Q", "answer": "A", "query_id": newUUID(t)}}})
	if code, _ := f.m.text(t, http.MethodPost, f.addenda(), unknown); code != http.StatusUnprocessableEntity {
		t.Fatalf("an unknown query = %d", code)
	}
	d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Is scaffold by others?", "answer": "No: include scaffold.", "query_id": qs[0].ID}}}, http.StatusOK)
	if len(d.Answers) != 1 || d.Answers[0].QueryID != qs[0].ID {
		t.Fatalf("draft %+v", d)
	}
	// Drafted, not answered.
	if s := f.sheet(t); s.Queries[0].Status != "open" || s.Queries[0].Words != "Open" || s.Queries[0].AnsweredIn != "" {
		t.Fatalf("the draft answered the query %+v", s.Queries[0])
	}
	if p, _ := guestPage(t, a); p.Questions.Asked[0].State != "sent" {
		t.Fatalf("the firm's page before issue %+v", p.Questions.Asked)
	}
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
	s := f.sheet(t)
	if q := s.Queries[0]; q.Status != "answered" || q.Words != "Answered in Addendum 1" || q.AnsweredIn != d.ReportID || q.Addendum != 1 || q.LateDays != nil {
		t.Fatalf("after issue %+v", q)
	}
	if q := s.Queries[1]; q.Status != "open" {
		t.Fatalf("the other query %+v", q)
	}
	for _, it := range f.register(t) {
		if it.ID == qs[0].ID && (it.StatusWords != "Answered in Addendum 1" || it.With != "" || it.ActualDate == nil) {
			t.Fatalf("register row %+v", it)
		}
	}
	// The firm that asked reads "Answered in Addendum 1"; the other firm's
	// page holds neither the question as its own nor the asker's name.
	pa, rawA := guestPage(t, a)
	if got := pa.Questions.Asked[0]; got.State != "answered" || got.Addendum != 1 {
		t.Fatalf("asker's page %+v", got)
	}
	pb, rawB := guestPage(t, b)
	if len(pb.Questions.Asked) != 1 || pb.Questions.Asked[0].Question != "Second firm's question" || strings.Contains(rawB, asker) || strings.Contains(rawB, "scaffold") {
		t.Fatalf("the other firm's page: %s", rawB)
	}
	if strings.Contains(rawA, f.names[1]) || strings.Contains(rawA, "Second firm") {
		t.Fatalf("the asker's page shows the other firm: %s", rawA)
	}
	// The notice as rendered: the question and the answer, never the asker.
	resp := b.send(t, http.MethodGet, "/api/guest/addenda/"+pb.Addenda[0].ID+"/file", nil, false, nil)
	pdf, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	notice := pdfText(t, pdf)
	if resp.StatusCode != http.StatusOK || !strings.Contains(notice, "scaffold") {
		t.Fatalf("notice = %d %q", resp.StatusCode, notice)
	}
	for _, name := range f.names {
		if strings.Contains(notice, name) {
			t.Fatalf("the notice names %s: %q", name, notice)
		}
	}
	var snapshot string
	if err := f.conn.QueryRow(context.Background(), `SELECT snapshot::text || sections::text FROM report_versions WHERE org_id=$1::uuid AND report_id=$2::uuid`, f.m.orgID, d.ReportID).Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(snapshot, asker) || strings.Contains(snapshot, qs[0].ID) || strings.Contains(snapshot, f.firms[0]) {
		t.Fatal("the frozen notice holds the asker")
	}
	// Each email: to one firm, naming no other firm, the asker least of all.
	ms := f.sinceRelease(t, release)
	if len(ms) != 3 {
		t.Fatalf("%d addendum messages", len(ms))
	}
	for _, m := range ms {
		for i, name := range f.names {
			if m.firm != f.firms[i] && strings.Contains(m.body, name) {
				t.Fatalf("the email to %s names %s", m.to, name)
			}
		}
	}
	// Answered in an issued addendum, it is frozen: no field changes, and
	// it is not removed or made private.
	for _, fields := range []map[string]any{{"status": "open"}, {"status": "withdrawn"}, {"private": true, "private_reason": "Late thought"}, {"retired": true}, {"question": "Reworded"},
		{"title": "Another subject"}, {"target_date": "2099-01-05"}, {"target_date": nil}, {"firm": f.names[1]}, {"firm": ""}, {"raised_by": "Someone else"}, {"asked_on": "2026-01-05"}} {
		fields["item"] = "TQ-1"
		f.m.ops(t, f.project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", fields))
	}
	if after := f.register(t); after[0].Title != "Is scaffold by others?" || after[0].StatusWords != "Answered in Addendum 1" {
		t.Fatalf("a frozen query changed %+v", after[0])
	}
	// A question asked on the link keeps the firm's words, and stays on the
	// register: the firm sees it on its page.
	f.m.ops(t, f.project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "TQ-2", "question": "Reworded by the PM"}))
	f.m.ops(t, f.project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "TQ-2", "retired": true}))
	if p, _ := guestPage(t, b); len(p.Questions.Asked) != 1 {
		t.Fatalf("a refused removal took the firm's question off its page %+v", p.Questions.Asked)
	}
	// Chat's draft never copies a firm's own wording: it must give the question.
	f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.draft_addendum", map[string]any{"package": f.pkg, "answers": []map[string]any{{"query": "TQ-2", "answer": "Yes."}}}))
	// Withdrawn after it was drafted: the issue stops, and nothing is sent.
	d2 := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Second question, neutral", "answer": "Yes.", "query_id": qs[1].ID}}}, http.StatusOK)
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "TQ-2", "status": "withdrawn"}))
	if code, text := f.issue(t, d2.ReportID); code != http.StatusUnprocessableEntity || !strings.Contains(text, "TQ-2 is no longer open") || len(f.sinceRelease(t, release)) != 3 {
		t.Fatalf("issue with a withdrawn query = %d %s", code, text)
	}
	if p, _ := guestPage(t, b); p.Questions.Asked[0].State != "withdrawn" {
		t.Fatalf("withdrawn on the firm's page %+v", p.Questions.Asked)
	}
}

// A private answer goes to the asker alone: with a reason, never in an
// addendum, and it reads Answered privately.
func TestPrivateQueryNeverInAnAddendum(t *testing.T) {
	f := releasedTender(t, 2)
	a := f.firmGuest(t, 0)
	if code, _ := ask(t, a, "May we offer our patented fixing as an alternative?"); code != http.StatusCreated {
		t.Fatal("ask failed")
	}
	q := f.sheet(t).Queries[0]
	// Private needs its reason; answered needs private.
	f.m.ops(t, f.project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "TQ-1", "private": true}))
	f.m.ops(t, f.project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "TQ-1", "status": "answered"}))
	marked := f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "TQ-1", "private": true, "private_reason": "Its own alternative product"}))
	if s := f.sheet(t); !s.Queries[0].Private || s.Queries[0].PrivateReason != "Its own alternative product" || s.Queries[0].Words != "Open · private answer" || s.Queries[0].Status != "open" {
		t.Fatalf("marked private %+v", s.Queries[0])
	}
	// Never in an addendum: the draft is refused, by the dialog and by chat's operation.
	raw, _ := json.Marshal(map[string]any{"answers": []map[string]string{{"question": "An alternative fixing?", "answer": "Yes.", "query_id": q.ID}}})
	if code, text := f.m.text(t, http.MethodPost, f.addenda(), raw); code != http.StatusUnprocessableEntity || !strings.Contains(text, "TQ-1 is marked private") {
		t.Fatalf("a private query in a draft = %d %s", code, text)
	}
	f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.draft_addendum", map[string]any{"package": f.pkg, "answers": []map[string]any{{"query": "TQ-1", "answer": "Yes."}}}))
	if s := f.sheet(t); s.AddendumDraft != nil {
		t.Fatalf("a draft was made %+v", s.AddendumDraft)
	}
	// Undo takes the mark off.
	f.m.undo(t, f.project, marked.ChangeID, http.StatusOK)
	if s := f.sheet(t); s.Queries[0].Private || s.Queries[0].Words != "Open" {
		t.Fatalf("after undo %+v", s.Queries[0])
	}
	// Marked again and answered to the firm alone (the PM's own Send).
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "TQ-1", "private": true, "private_reason": "Its own alternative product", "status": "answered"}))
	s := f.sheet(t)
	if got := s.Queries[0]; got.Status != "answered" || got.Words != "Answered privately" || got.AnsweredIn != "" {
		t.Fatalf("answered privately %+v", got)
	}
	// A drafted and issued addendum after it carries nothing of the query.
	d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "General question", "answer": "General answer"}}}, http.StatusOK)
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
	var snapshot string
	if err := f.conn.QueryRow(context.Background(), `SELECT snapshot::text FROM report_versions WHERE org_id=$1::uuid AND report_id=$2::uuid`, f.m.orgID, d.ReportID).Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(snapshot, "patented") || strings.Contains(snapshot, "alternative product") {
		t.Fatal("the addendum holds the private query")
	}
	if got := f.sheet(t).Queries[0]; got.Words != "Answered privately" {
		t.Fatalf("after another addendum %+v", got)
	}
	// The firm's page: answered to it directly; the reason stays inside.
	p, rawPage := guestPage(t, a)
	if p.Questions.Asked[0].State != "answered_privately" || strings.Contains(rawPage, "alternative product") {
		t.Fatalf("the firm's page %s", rawPage)
	}
}

// Chat's operations: add, withdraw and mark private with Undo; an answer by
// query number through the addendum draft; the reads list the queries.
func TestTenderQueryOperations(t *testing.T) {
	f := releasedTender(t, 2)
	base := "/api/projects/" + f.project + "/delivery"
	empty := withoutVersions(t, f.m, base)
	added := f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "tender_query", "package": f.pkg, "firm": f.names[1], "question": "Is the survey current?"}))
	if added.Undo.Kind != "change" || added.ChangeID == "" || !strings.Contains(added.Results[0].Summary, "Is the survey current?") {
		t.Fatalf("add %+v", added)
	}
	if q := f.sheet(t).Queries; len(q) != 1 || q[0].FirmID != f.firms[1] || q[0].FirmName != f.names[1] || q[0].AskedVia != "typed" {
		t.Fatalf("added %+v", q)
	}
	// A typed query is not on the firm's page: only its own words are.
	if p, _ := guestPage(t, f.firmGuest(t, 1)); len(p.Questions.Asked) != 0 {
		t.Fatalf("a typed query on the firm's page %+v", p.Questions.Asked)
	}
	f.m.undo(t, f.project, added.ChangeID, http.StatusOK)
	if after := withoutVersions(t, f.m, base); fmt.Sprint(after) != fmt.Sprint(empty) {
		t.Fatalf("undo left the query: %v", after)
	}
	// The number the undone query had is not given again: this one is TQ-2.
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "tender_query", "package": f.pkg, "firm": f.names[1], "question": "Is the survey current?"}))
	if q := f.sheet(t).Queries; len(q) != 1 || q[0].Label != "TQ-2" {
		t.Fatalf("after undo and add %+v", q)
	}
	// An RFI's number is not given again either.
	rfi := f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "First RFI", "question": "?"}))
	f.m.undo(t, f.project, rfi.ChangeID, http.StatusOK)
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Second RFI", "question": "?"}))
	for _, it := range f.register(t) {
		if it.Kind == "rfi" && (it.Number == nil || *it.Number != 2 || it.Title != "Second RFI") {
			t.Fatalf("the RFI after undo and add %+v", it)
		}
	}
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "RFI-002", "retired": true}))
	before := withoutVersions(t, f.m, base)
	withdrawn := f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "TQ-2", "status": "withdrawn"}))
	if q := f.sheet(t).Queries[0]; q.Status != "withdrawn" || q.Words != "Withdrawn" {
		t.Fatalf("withdrawn %+v", q)
	}
	f.m.undo(t, f.project, withdrawn.ChangeID, http.StatusOK)
	if after := withoutVersions(t, f.m, base); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("undo did not put the query back:\n%v\n%v", before, after)
	}
	// The reads.
	sheet := f.m.plainRead(t, f.project, "tender&part="+f.pkg)
	if !strings.Contains(sheet, "TQ-2 | Is the survey current? | "+f.names[1]) {
		t.Fatalf("chat's tender read: %s", sheet)
	}
	if register := f.m.plainRead(t, f.project, "delivery"); !strings.Contains(register, "Tender query | TQ-2 | Is the survey current?") {
		t.Fatalf("chat's register read: %s", register)
	}
	// An answer by the query's number: the draft carries the query, with Undo.
	drafted := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.draft_addendum", map[string]any{"package": f.pkg, "answers": []map[string]any{{"query": "TQ-2", "answer": "Yes, dated this year."}}}))
	s := f.sheet(t)
	if d := s.AddendumDraft; d == nil || len(d.Answers) != 1 || d.Answers[0].QueryID != s.Queries[0].ID || d.Answers[0].Question != "Is the survey current?" || s.Queries[0].Status != "open" {
		t.Fatalf("drafted %+v", s.AddendumDraft)
	}
	f.m.undo(t, f.project, drafted.ChangeID, http.StatusOK)
	if s := f.sheet(t); s.AddendumDraft != nil {
		t.Fatal("undo left the draft")
	}
	// Issued through the dialog's routes, the query is answered; the add's
	// Undo then refuses (the row has changed since).
	d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Is the survey current?", "answer": "Yes.", "query_id": s.Queries[0].ID}}}, http.StatusOK)
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
	if q := f.sheet(t).Queries[0]; q.Words != "Answered in Addendum 1" {
		t.Fatalf("after issue %+v", q)
	}
}

// Attention rule 3: an open query past its due date, by the register's own
// days late; answered or withdrawn, it is silent.
func TestTenderQueryOverdueInAttention(t *testing.T) {
	f := releasedTender(t, 2)
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "tender_query", "package": f.pkg, "question": "Overdue soon?"}))
	if text := f.m.plainRead(t, f.project, "attention"); strings.Contains(text, "tender query") {
		t.Fatalf("not yet due: %s", text)
	}
	if _, err := f.conn.Exec(context.Background(), `UPDATE project_delivery_items SET target_date=current_date - 10 WHERE org_id=$1::uuid AND kind='tender_query'`, f.m.orgID); err != nil {
		t.Fatal(err)
	}
	if text := f.m.plainRead(t, f.project, "attention"); !strings.Contains(text, "1 tender query is past its due date and not answered") {
		t.Fatalf("overdue query missing: %s", text)
	}
	s := f.sheet(t)
	if q := s.Queries[0]; q.LateDays == nil || *q.LateDays < 5 {
		t.Fatalf("days late %+v", q)
	}
	if text := f.m.plainRead(t, f.project, "delivery&part=overdue"); !strings.Contains(text, "TQ-1") {
		t.Fatalf("the overdue filter: %s", text)
	}
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "TQ-1", "status": "withdrawn"}))
	if text := f.m.plainRead(t, f.project, "attention"); strings.Contains(text, "tender query") {
		t.Fatalf("a withdrawn query still counts: %s", text)
	}
}

// TestGuestQuestionBudget holds guest_question (a firm's question, press to
// the 201) and tender_sheet with 40 queries on it to their rows in
// bench/budgets.json, on the local test database.
func TestGuestQuestionBudget(t *testing.T) {
	f := releasedTender(t, 8)
	budgets, err := latency.LoadBudgets(filepath.Join("..", "..", "bench", "budgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	hits := f.a.jevHits.Load()
	samples := map[string][]int64{}
	// Five an hour from each of eight links: forty questions.
	for i := 0; i < 8; i++ {
		g := f.firmGuest(t, i)
		for n := 0; n < 5; n++ {
			body, _ := json.Marshal(map[string]string{"question": fmt.Sprintf("Question %d from firm %d: is item %d included?", n+1, i+1, n)})
			start := time.Now()
			code, raw := g.raw(t, http.MethodPost, "/api/guest/question", body, true)
			samples["guest_question"] = append(samples["guest_question"], time.Since(start).Microseconds())
			if code != http.StatusCreated {
				t.Fatalf("ask = %d %s", code, raw)
			}
		}
	}
	for i := 0; i < budgets.MinSamples; i++ {
		start := time.Now()
		s := f.sheet(t)
		samples["tender_sheet"] = append(samples["tender_sheet"], time.Since(start).Microseconds())
		if len(s.Queries) != 40 {
			t.Fatalf("%d queries on the sheet", len(s.Queries))
		}
	}
	g := f.firmGuest(t, 0)
	for i := 0; i < budgets.MinSamples; i++ {
		start := time.Now()
		code, _ := g.raw(t, http.MethodGet, "/api/guest", nil, false)
		samples["guest_open"] = append(samples["guest_open"], time.Since(start).Microseconds())
		if code != http.StatusOK {
			t.Fatalf("page = %d", code)
		}
	}
	gateTender(t, []string{"guest_question", "tender_sheet", "guest_open"}, samples)
	if f.a.jevHits.Load() != hits {
		t.Fatal("a question called Jev")
	}
}

// A link asks at most store.GuestQuestionLifetime questions on its package,
// whatever the hourly limit let through; another firm's link is not counted.
func TestGuestQuestionLifetimeCap(t *testing.T) {
	f := releasedTender(t, 2)
	a := f.firmGuest(t, 0)
	if code, raw := ask(t, a, "The first of many?"); code != http.StatusCreated {
		t.Fatalf("ask = %d %s", code, raw)
	}
	// Forty-nine more, as rows: the hourly limit would stop the route first.
	if _, err := f.conn.Exec(context.Background(), `INSERT INTO project_delivery_items(org_id,id,project_id,kind,title,status,package_id,details,origin,review_status,provenance,number)
SELECT i.org_id, gen_random_uuid(), i.project_id, i.kind, i.title, i.status, i.package_id, i.details, i.origin, i.review_status, i.provenance, n
FROM project_delivery_items i, generate_series(2, $2::int) n WHERE i.org_id=$1::uuid AND i.kind='tender_query'`, f.m.orgID, store.GuestQuestionLifetime); err != nil {
		t.Fatal(err)
	}
	if code, raw := ask(t, a, "One too many?"); code != http.StatusConflict || !strings.Contains(raw, "asked its 50 questions") {
		t.Fatalf("question 51 = %d %s", code, raw)
	}
	if code, raw := ask(t, f.firmGuest(t, 1), "Our first?"); code != http.StatusCreated {
		t.Fatalf("another firm = %d %s", code, raw)
	}
	// Its number follows the highest on the project.
	if q := f.sheet(t).Queries; len(q) != 51 || q[50].Label != "TQ-51" {
		t.Fatalf("%d queries, last %s", len(q), q[len(q)-1].Label)
	}
}

// Download all carries the documents and the notices only: no question, as
// asked or as answered outside a notice, and no firm's name.
func TestDownloadAllHoldsNoQuestion(t *testing.T) {
	f := releasedTender(t, 2)
	a, b := f.firmGuest(t, 0), f.firmGuest(t, 1)
	if code, _ := ask(t, a, "Is the zinc flashing by the roofer?"); code != http.StatusCreated {
		t.Fatal("ask failed")
	}
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "tender_query", "package": f.pkg, "firm": f.names[1], "question": "Typed: is the parapet capping included?"}))
	for _, g := range []*guest{a, b} {
		code, body := g.raw(t, http.MethodGet, "/api/guest/documents.zip?share="+g.share, nil, false)
		if code != http.StatusOK {
			t.Fatalf("zip = %d", code)
		}
		names := zipNames(t, body)
		for _, secret := range []string{"zinc flashing", "parapet capping", f.names[0], f.names[1], "TQ-"} {
			if strings.Contains(body, secret) || strings.Contains(strings.Join(names, "|"), secret) {
				t.Fatalf("the zip holds %q: %v", secret, names)
			}
		}
	}
}

// A query is typed in while its tender is live: issued or out to tender.
func TestTypedQueryOnlyWhileTheTenderIsLive(t *testing.T) {
	f := newTenderFixture(t, 2)
	add := func(pkg string, want int) {
		t.Helper()
		f.m.ops(t, f.project, "delivery", want, op("delivery.add", map[string]any{"kind": "tender_query", "package": pkg, "question": "May we ask?"}))
	}
	// Issued, not yet released: a phone call can already be recorded.
	add(f.pkg, http.StatusOK)
	// A package with no issued request: refused.
	var bare struct {
		ID string `json:"id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/rows", []byte(`{"discipline_id":"consultant.civil"}`), http.StatusCreated, &bare)
	add(bare.ID, http.StatusUnprocessableEntity)
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00", "accept_late": true}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	add(f.pkg, http.StatusOK)
	// Closed: a question now is a clarification with one firm, not a query.
	f.setClosing(t, time.Now().Add(-time.Hour))
	add(f.pkg, http.StatusUnprocessableEntity)
	if n := len(f.sheet(t).Queries); n != 2 {
		t.Fatalf("%d queries", n)
	}
	// What is there can still be withdrawn after closing.
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "TQ-1", "status": "withdrawn"}))
}

// An extension moves the default questions close, and with it the due date
// of each open query whose date came from it; a date the PM typed stays.
func TestExtensionRedatesOpenQueries(t *testing.T) {
	f := releasedTender(t, 2)
	today := store.SydneyDate(time.Now())
	period, _ := program.BusinessDayAfter(program.Calendar{}, today, 5)
	// Closing in two weeks puts the default cut-off within the response time.
	closes := time.Now().Add(14 * 24 * time.Hour)
	f.setClosing(t, closes)
	cut, _ := program.BusinessDayBefore(program.Calendar{}, store.SydneyDate(closes), 7)
	for _, q := range []string{"Follows the cut-off?", "Typed date?", "Answered before the extension?"} {
		f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "tender_query", "package": f.pkg, "question": q}))
	}
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "TQ-2", "target_date": "2099-01-05"}))
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "TQ-3", "status": "withdrawn"}))
	before := f.sheet(t).Queries
	wantDue, wantBasis := period, "default"
	if cut < period && cut >= today {
		wantDue, wantBasis = cut, "questions_close"
	}
	if *before[0].Due != wantDue || before[0].DueBasis != wantBasis {
		t.Fatalf("before the extension: due %s basis %s, want %s %s", *before[0].Due, before[0].DueBasis, wantDue, wantBasis)
	}
	withdrawnDue := *before[2].Due
	// An addendum that only answers leaves every date as it was.
	d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "General", "answer": "Noted."}}}, http.StatusOK)
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
	if q := f.sheet(t).Queries; *q[0].Due != wantDue || q[0].Version != before[0].Version {
		t.Fatalf("an addendum with no extension moved a due date %+v", q[0])
	}
	// The extension: questions close moves far ahead, so the period holds.
	d = f.draft(t, map[string]any{"closes_on": "2099-12-20"}, http.StatusOK)
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("extension = %d %s", code, text)
	}
	after := f.sheet(t)
	if after.Particulars.QuestionsClose <= cut {
		t.Fatalf("questions close did not move: %s", after.Particulars.QuestionsClose)
	}
	if q := after.Queries[0]; *q.Due != period || q.DueBasis != "default" {
		t.Fatalf("after the extension: due %s basis %s, want %s default", *q.Due, q.DueBasis, period)
	}
	if q := after.Queries[1]; *q.Due != "2099-01-05" || q.DueBasis != "typed" || q.Version != before[1].Version {
		t.Fatalf("a typed due date moved %+v", q)
	}
	if q := after.Queries[2]; *q.Due != withdrawnDue || q.Version != before[2].Version {
		t.Fatalf("a withdrawn query was redated %+v", q)
	}
}

// The PM's tick passes the name warning, and the addendum records who
// checked the wording and when.
func TestNameWarningOverrideIsRecorded(t *testing.T) {
	f := releasedTender(t, 2)
	release := len(f.released(t))
	// "Planning" alone is no firm's name; a firm's name without its ending is.
	clean := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Is planning advice included?", "answer": "Yes."}}}, http.StatusOK)
	if len(clean.NameWarnings) != 0 {
		t.Fatalf("a clean draft warns %v", clean.NameWarnings)
	}
	raw, _ := json.Marshal(map[string]any{"answers": []map[string]string{{"question": "Is survey included?", "answer": "As " + f.names[1] + " was told, yes."}}, "version": clean.Version})
	var d store.Addendum
	f.m.call(t, http.MethodPatch, f.addenda()+"/"+clean.ReportID, raw, http.StatusOK, &d)
	if len(d.NameWarnings) != 1 || d.NameWarnings[0] != f.names[1] {
		t.Fatalf("warnings %v", d.NameWarnings)
	}
	if code, _ := f.issue(t, d.ReportID); code != http.StatusConflict || len(f.sinceRelease(t, release)) != 0 {
		t.Fatalf("unchecked issue = %d", code)
	}
	resp := f.m.do(t, http.MethodPost, f.addenda()+"/"+d.ReportID+"/issue", []byte(`{"names_checked":true}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("checked issue = %d", resp.StatusCode)
	}
	s := f.sheet(t)
	if c := s.Addenda[0].NamesChecked; c == nil || c.By != f.user || len(c.Firms) != 1 || c.Firms[0] != f.names[1] || time.Since(c.At) > time.Minute {
		t.Fatalf("the override is not recorded %+v", s.Addenda[0].NamesChecked)
	}
	// A clean addendum records no override, though the tick was sent.
	d2 := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Q", "answer": "A"}}}, http.StatusOK)
	resp = f.m.do(t, http.MethodPost, f.addenda()+"/"+d2.ReportID+"/issue", []byte(`{"names_checked":true}`))
	resp.Body.Close()
	if s := f.sheet(t); resp.StatusCode != http.StatusAccepted || s.Addenda[1].NamesChecked != nil {
		t.Fatalf("clean issue = %d %+v", resp.StatusCode, s.Addenda[1].NamesChecked)
	}
}
