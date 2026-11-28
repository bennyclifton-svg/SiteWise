package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"sitewise/internal/llm"
	"sitewise/internal/proposals"
	"sitewise/internal/store"
)

// Tender management, slice 3 (docs/plans/2026-11-26-tender-management.md,
// section 8): an addendum reaches every firm not declined and there is no
// route to a subset; an issued addendum is frozen; numbering per package,
// under concurrency; the extension, refused after closing; acknowledgement
// by Go's rule and the PM's tick; the link page's Addenda. Every firm and
// figure is invented.

// releasedTender is a tender fixture released with a closing far ahead.
func releasedTender(t *testing.T, n int) *tenderFixture {
	t.Helper()
	f := newTenderFixture(t, n)
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00", "accept_late": true}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	return f
}

func (f *tenderFixture) addenda() string { return f.base() + "/addenda" }

// draft posts to the package's draft addendum and returns it.
func (f *tenderFixture) draft(t *testing.T, body map[string]any, want int) store.Addendum {
	t.Helper()
	raw, _ := json.Marshal(body)
	var a store.Addendum
	if want == http.StatusOK {
		f.m.call(t, http.MethodPost, f.addenda(), raw, want, &a)
	} else {
		f.m.call(t, http.MethodPost, f.addenda(), raw, want, nil)
	}
	return a
}

func (f *tenderFixture) issue(t *testing.T, rep string) (int, string) {
	t.Helper()
	resp := f.m.do(t, http.MethodPost, f.addenda()+"/"+rep+"/issue", []byte(`{}`))
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(text)
}

// sinceRelease are the messages queued after the Release messages.
func (f *tenderFixture) sinceRelease(t *testing.T, release int) []releasedMessage {
	t.Helper()
	all := f.released(t)
	return all[release:]
}

func TestAddendumReachesEveryFirmNotDeclined(t *testing.T) {
	ctx := context.Background()
	f := releasedTender(t, 3)
	hits := f.a.jevHits.Load()
	release := len(f.released(t))
	// Firm C declines after Release; Firm D is invited after it.
	f.m.call(t, http.MethodPatch, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations/"+f.firms[2], []byte(`{"declined":true,"reason":"Full"}`), http.StatusOK, nil)
	var inv struct {
		FirmID string `json:"firm_id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations", []byte(`{"name":"Late Invited Planning"}`), http.StatusCreated, &inv)
	late := "late-invited@firmd.example"
	if _, err := f.conn.Exec(ctx, `UPDATE firms SET email=$3 WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, inv.FirmID, late); err != nil {
		t.Fatal(err)
	}
	d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Is scaffold by others?", "answer": "No: include scaffold."}}, "document_ids": []string{f.docs[0]}}, http.StatusOK)
	if d.Status != "draft" || d.Number != 0 || len(d.Answers) != 1 || len(d.Documents) != 1 || d.Documents[0].Number != "A-101" || d.Contents != "1 answer · 1 document" {
		t.Fatalf("draft %+v", d)
	}
	// Chat's draft adds to the open one.
	if again := f.draft(t, map[string]any{"document_ids": []string{f.docs[1]}}, http.StatusOK); again.ReportID != d.ReportID || len(again.Documents) != 2 || len(again.Answers) != 1 {
		t.Fatalf("merge %+v", again)
	}
	// The body cannot name a firm: the issue goes to all.
	resp := f.m.do(t, http.MethodPost, f.addenda()+"/"+d.ReportID+"/issue", []byte(`{"firm_id":"`+f.firms[0]+`"}`))
	text, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || strings.Contains(string(text), "/g#t=") {
		t.Fatalf("issue = %d %s", resp.StatusCode, text)
	}
	ms := f.sinceRelease(t, release)
	if len(ms) != 3 {
		t.Fatalf("%d addendum messages, want 3 (A, B and the firm invited after Release)", len(ms))
	}
	emails := map[string]string{f.firms[0]: f.emails[0], f.firms[1]: f.emails[1], inv.FirmID: late}
	for _, m := range ms {
		own, ok := emails[m.firm]
		if !ok || m.to != own || !strings.EqualFold(m.cc, f.email) {
			t.Fatalf("message to %q cc %q firm %s", m.to, m.cc, m.firm)
		}
		for _, other := range []string{f.emails[0], f.emails[1], f.emails[2], late} {
			if other != own && strings.Contains(m.to+m.cc+m.body, other) {
				t.Fatalf("the message to %s names %s", own, other)
			}
		}
		// The link is kept only hashed, so it is not written again: a firm
		// with one opens it from its invitation; the firm invited after
		// Release has none yet and is told to ask for it.
		where := "open it from the invitation email"
		if m.firm == inv.FirmID {
			where = "Ask the sender for your proposal link"
		}
		if !strings.Contains(m.body, "Addendum 1 to the request for proposal") || strings.Contains(m.body, "/g#t=") || !strings.Contains(m.body, where) {
			t.Fatalf("body %q", m.body)
		}
		// The sheet, then the notice attached, then the documents listed.
		if len(m.parts) != 4 || m.parts[0].Skipped != "" || m.parts[1].Filename != "Addendum 1.pdf" || m.parts[1].Skipped != "" || m.parts[2].Skipped != "listed" || m.parts[3].Skipped != "listed" {
			t.Fatalf("parts %+v", m.parts)
		}
	}
	s := f.sheet(t)
	if len(s.Addenda) != 1 || s.Addenda[0].Number != 1 || s.Addenda[0].Recipients != 3 || s.Addenda[0].OpenedBy != 0 || s.AddendumDraft != nil || s.Addenda[0].VersionID == "" {
		t.Fatalf("addenda %+v draft %+v", s.Addenda, s.AddendumDraft)
	}
	found := false
	for _, h := range s.History {
		found = found || h.Kind == "addendum" && strings.Contains(h.Words, "Addendum 1 issued to 3 firms")
	}
	if !found {
		t.Fatalf("history %+v", s.History)
	}
	for _, firm := range s.Tenderers {
		want := "not_opened"
		if firm.FirmID == f.firms[2] {
			want = "not_sent"
		}
		if len(firm.Addenda) != 1 || firm.Addenda[0].State != want {
			t.Fatalf("%s: %+v", firm.FirmName, firm.Addenda)
		}
	}
	// There is no route to a subset of firms.
	for _, path := range []string{f.addenda() + "/" + d.ReportID + "/firms/" + f.firms[0] + "/issue", f.addenda() + "/" + d.ReportID + "/issue/" + f.firms[0]} {
		if code := f.m.status(t, http.MethodPost, path, []byte(`{}`)); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Fatalf("%s = %d", path, code)
		}
	}
	if f.a.jevHits.Load() != hits {
		t.Fatal("an addendum called Jev")
	}
}

// An issued addendum is never changed or deleted: not by the screen, not
// by chat, not by Undo, not by SQL.
func TestAddendumIssuedIsFrozen(t *testing.T) {
	ctx := context.Background()
	f := releasedTender(t, 2)
	drafted := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.draft_addendum", map[string]any{"package": f.pkg,
		"answers": []any{map[string]any{"question": "Roof pitch?", "answer": "5 degrees, as drawn."}}}))
	if drafted.ChangeID == "" {
		t.Fatalf("draft %+v", drafted)
	}
	d := f.sheet(t).AddendumDraft
	if d == nil || len(d.Answers) != 1 {
		t.Fatalf("chat's draft %+v", d)
	}
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
	rep := d.ReportID
	if code := f.m.status(t, http.MethodPatch, f.addenda()+"/"+rep, []byte(`{"answers":[]}`)); code != http.StatusConflict {
		t.Fatalf("patch issued = %d", code)
	}
	if code := f.m.status(t, http.MethodDelete, f.addenda()+"/"+rep, nil); code != http.StatusConflict {
		t.Fatalf("delete issued = %d", code)
	}
	if code, _ := f.issue(t, rep); code != http.StatusConflict {
		t.Fatalf("second issue = %d", code)
	}
	for _, path := range []string{"/api/reports/" + rep + "/draft", "/api/reports/" + rep + "/issue"} {
		if code := f.m.status(t, http.MethodPost, path, []byte(`{"version":1,"reporting_date":"2026-11-26"}`)); code < 400 {
			t.Fatalf("%s = %d", path, code)
		}
	}
	f.m.undo(t, f.project, drafted.ChangeID, http.StatusUnprocessableEntity)
	var pg *pgconn.PgError
	for _, sql := range []string{`UPDATE reports SET addendum_parts='{"answers":[],"document_ids":[]}' WHERE org_id=$1::uuid AND id=$2::uuid`, `DELETE FROM reports WHERE org_id=$1::uuid AND id=$2::uuid`} {
		if _, err := f.conn.Exec(ctx, sql, f.m.orgID, rep); !errors.As(err, &pg) || pg.Code != "23514" {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	s := f.sheet(t)
	if len(s.Addenda) != 1 || len(s.Addenda[0].Answers) != 1 || s.Addenda[0].Answers[0].Answer != "5 degrees, as drawn." {
		t.Fatalf("after the attempts %+v", s.Addenda)
	}
	// A draft's own Undo takes it back.
	again := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.draft_addendum", map[string]any{"package": f.pkg, "documents": []any{f.docs[0]}}))
	if f.sheet(t).AddendumDraft == nil {
		t.Fatal("no second draft")
	}
	f.m.undo(t, f.project, again.ChangeID, http.StatusOK)
	if f.sheet(t).AddendumDraft != nil {
		t.Fatal("undo left the draft")
	}
	// Chat never presses Issue: it opens the dialog.
	if text := f.m.plainRead(t, f.project, "tender&part="+f.pkg); !strings.Contains(text, "Addendum 1") {
		t.Fatalf("chat read:\n%s", text)
	}
}

// Numbered per package: two issues racing on one package get 1 and 2, and
// another package starts at 1.
func TestAddendumNumberingPerPackage(t *testing.T) {
	f := releasedTender(t, 1)
	first := f.pkg
	var wg sync.WaitGroup
	numbers := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for try := 0; try < 10; try++ {
				raw, _ := json.Marshal(map[string]any{"answers": []map[string]string{{"question": "Q" + string(rune('A'+i)), "answer": "A"}}})
				resp := f.m.do(t, http.MethodPost, f.addenda(), raw)
				var a store.Addendum
				_ = json.NewDecoder(resp.Body).Decode(&a)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					continue
				}
				resp = f.m.do(t, http.MethodPost, f.addenda()+"/"+a.ReportID+"/issue", []byte(`{}`))
				var out struct {
					Addendum store.Addendum `json:"addendum"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&out)
				resp.Body.Close()
				if resp.StatusCode == http.StatusAccepted {
					numbers <- out.Addendum.Number
					return
				}
			}
			numbers <- 0
		}(i)
	}
	wg.Wait()
	close(numbers)
	var got []int
	for n := range numbers {
		got = append(got, n)
	}
	sort.Ints(got)
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("numbers %v", got)
	}
	f.project = f.m.createProject(t, "Second project")
	f.docs = []string{f.doc(t, f.m, f.project, "B-101 Plan.pdf", "B-101", "A", []byte("%PDF second plan"))}
	f.addPackage(t, 1)
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Q", "answer": "A"}}}, http.StatusOK)
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted || !strings.Contains(text, `"number":1`) {
		t.Fatalf("other package's first = %d %s", code, text)
	}
	if f.pkg == first {
		t.Fatal("same package")
	}
}

// An extension moves the closing (held figures stay held until then); a
// closing brought forward is refused; and once the tender has closed an
// addendum, an extension among them, is refused.
func TestAddendumExtensionAndClosing(t *testing.T) {
	ctx := context.Background()
	f := releasedTender(t, 2)
	f.draft(t, map[string]any{"closes_on": "2099-12-01"}, http.StatusUnprocessableEntity)
	d := f.draft(t, map[string]any{"closes_on": "2099-12-18", "closes_time": "14:00"}, http.StatusOK)
	if d.ClosesAt == nil || d.Contents != "new closing" {
		t.Fatalf("draft %+v", d)
	}
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
	s := f.sheet(t)
	if s.Tender.ClosesAt == nil || s.Tender.ClosesAt.In(store.SydneyLocation()).Format("2006-01-02 15:04") != "2099-12-18 14:00" || !s.Tender.Held ||
		s.Addenda[0].ClosesBefore == nil || s.Addenda[0].ClosesBefore.In(store.SydneyLocation()).Format("2006-01-02 15:04") != "2099-12-11 17:00" {
		t.Fatalf("after the extension %+v %+v", s.Tender, s.Addenda[0])
	}
	held, err := f.a.store.FiguresHeldUntil(ctx, f.m.orgID, f.pkg, time.Now())
	if err != nil || held == nil || !held.Equal(*s.Tender.ClosesAt) {
		t.Fatalf("held until %v (%v)", held, err)
	}
	// Every live link lasts past the new closing by the award grace.
	if n := f.count(t, `SELECT count(*) FROM guest_grants WHERE org_id=$1::uuid AND package_id=$2::uuid AND expires_at < $3::timestamptz + interval '30 days'`, f.m.orgID, f.pkg, *s.Tender.ClosesAt); n != 0 {
		t.Fatalf("%d links end before the new closing plus 30 days", n)
	}
	// Chat's extension with a date and no time keeps the closing's 2:00 pm.
	f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.draft_addendum", map[string]any{"package": f.pkg, "closes_on": "2099-12-21"}))
	if d := f.sheet(t).AddendumDraft; d == nil || d.ClosesAt == nil || d.ClosesAt.In(store.SydneyLocation()).Format("2006-01-02 15:04") != "2099-12-21 14:00" {
		t.Fatalf("chat's extension %+v", d)
	}
	f.m.call(t, http.MethodDelete, f.addenda()+"/"+f.sheet(t).AddendumDraft.ReportID, nil, http.StatusNoContent, nil)
	// A draft open at closing cannot be issued, and none can be made.
	open := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Q", "answer": "A"}}}, http.StatusOK)
	if _, err := f.conn.Exec(ctx, `UPDATE package_tenders SET closes_at=now() - interval '1 minute' WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg); err != nil {
		t.Fatal(err)
	}
	if code, text := f.issue(t, open.ReportID); code != http.StatusConflict || !strings.Contains(text, "after closing is refused") {
		t.Fatalf("issue after closing = %d %s", code, text)
	}
	f.draft(t, map[string]any{"closes_on": "2099-12-30"}, http.StatusConflict)
	if s := f.sheet(t); len(s.Addenda) != 1 || s.Tender.Status != store.TenderClosed {
		t.Fatalf("after closing %+v", s.Tender)
	}
}

func TestAddendumWindow(t *testing.T) {
	syd := store.SydneyLocation()
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, syd)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		now, closes string
		left        int
		inside      bool
		extend      string
	}{
		{"2026-12-07 10:00", "2026-12-11 17:00", 4, true, "2026-12-18 17:00"}, // Monday, closing Friday
		{"2026-12-07 10:00", "2026-12-14 17:00", 5, false, ""},                // a full five working days
		{"2026-12-12 09:00", "2026-12-17 14:00", 4, true, "2026-12-24 14:00"}, // from a Saturday
		{"2026-12-11 09:00", "2026-12-11 17:00", 0, true, "2026-12-18 17:00"}, // closing today
		{"2026-12-10 09:00", "2026-12-14 17:00", 2, true, "2026-12-21 17:00"}, // over a weekend
	}
	for _, c := range cases {
		w, inside := store.AddendumWindowAt(at(c.closes), at(c.now))
		if inside != c.inside || inside && (w.WorkingDaysLeft != c.left || w.ExtendTo.In(syd).Format("2006-01-02 15:04") != c.extend) {
			t.Errorf("%s closing %s: %+v %v", c.now, c.closes, w, inside)
		}
	}
}

// Go's rule reads which addenda a tender acknowledges when its reading is
// committed; the PM ticks and unticks with Undo; a tender missing one is to
// check on the sheet, its cell and in Attention, and nothing is held.
func TestAddendumAcknowledgements(t *testing.T) {
	ctx := context.Background()
	f := releasedTender(t, 2)
	for _, q := range []string{"Q1", "Q2"} {
		d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": q, "answer": "A"}}}, http.StatusOK)
		if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
			t.Fatalf("issue = %d %s", code, text)
		}
	}
	// Firm A's tender cites Addendum 1 only; firm B's cites both.
	tender := func(firm, text string) string {
		t.Helper()
		sub := newUUID(t)
		if _, err := f.conn.Exec(ctx, `INSERT INTO submissions (org_id,id,project_id,package_id,firm_id,filename,status,received_on) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,'reading',current_date)`,
			f.m.orgID, sub, f.project, f.pkg, firm, firm[:6]+".pdf"); err != nil {
			t.Fatal(err)
		}
		out := proposals.Outcome{}
		out.Decisions = []proposals.Decision{{Field: proposals.FieldKind, Value: proposals.KindTender, Band: proposals.BandGreen, DecidedBy: proposals.ByRule},
			{Field: proposals.FieldPackage, Value: f.pkg, Band: proposals.BandGreen, DecidedBy: proposals.ByRule}}
		out.Firm = &proposals.Firm{ID: firm}
		out.Passages = []proposals.Passage{{Ordinal: 0, Heading: "Tender form", Body: text}}
		if ok, err := f.a.store.CommitSubmissionRead(ctx, f.m.orgID, sub, out, false, time.Now()); err != nil || !ok {
			t.Fatalf("commit %v %v", ok, err)
		}
		return sub
	}
	subA := tender(f.firms[0], "Our price allows for Addendum No.1 as issued.")
	tender(f.firms[1], "We acknowledge Addenda 1 and 2. The addendum process was clear.")
	state := func(s store.TenderSheet, firm string) string {
		for _, x := range s.Tenderers {
			if x.FirmID == firm {
				var parts []string
				for _, a := range x.Addenda {
					parts = append(parts, a.State+"/"+a.Source)
				}
				return strings.Join(parts, " ")
			}
		}
		return ""
	}
	s := f.sheet(t)
	if got := state(s, f.firms[0]); got != "acknowledged/rule to_check/" {
		t.Fatalf("firm A %q", got)
	}
	if got := state(s, f.firms[1]); got != "acknowledged/rule acknowledged/rule" {
		t.Fatalf("firm B %q", got)
	}
	if s.Tender.AddendaToCheck != 1 || !s.Tender.Held {
		t.Fatalf("to check %d", s.Tender.AddendaToCheck)
	}
	attention := func() string {
		for _, l := range strings.Split(f.m.plainRead(t, f.project, "attention"), "\n") {
			if strings.Contains(l, "does not acknowledge an addendum") {
				return l
			}
		}
		return ""
	}
	if w := attention(); !strings.Contains(w, "does not acknowledge an addendum") {
		t.Fatalf("attention %q", w)
	}
	var board struct {
		Packages map[string][]struct {
			SubmissionID   string `json:"submission_id"`
			AddendaToCheck []int  `json:"addenda_to_check"`
		} `json:"packages"`
	}
	f.m.getJSON(t, "/api/projects/"+f.project+"/procurement/board", &board)
	cell := false
	for _, c := range board.Packages[f.pkg] {
		cell = cell || c.SubmissionID == subA && len(c.AddendaToCheck) == 1 && c.AddendaToCheck[0] == 2
	}
	if !cell {
		t.Fatalf("board %+v", board.Packages[f.pkg])
	}
	// The PM ticks Addendum 2 on A's tender from chat; Undo takes it off.
	ticked := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.acknowledge_addendum", map[string]any{"package": f.pkg, "firm": f.names[0], "addendum": 2}))
	if got := state(f.sheet(t), f.firms[0]); got != "acknowledged/rule acknowledged/pm" || attention() != "" {
		t.Fatalf("after the tick %q", got)
	}
	f.m.undo(t, f.project, ticked.ChangeID, http.StatusOK)
	if got := state(f.sheet(t), f.firms[0]); got != "acknowledged/rule to_check/" {
		t.Fatalf("after undo %q", got)
	}
	// An untick is the PM's and a re-read's rule does not put it back.
	add1 := f.sheet(t).Addenda[0].ReportID
	f.m.call(t, http.MethodPut, "/api/projects/"+f.project+"/submissions/"+subA+"/acknowledgements", []byte(`{"addendum":"`+add1+`","acknowledged":false}`), http.StatusOK, nil)
	if got := state(f.sheet(t), f.firms[0]); got != "to_check/pm to_check/" {
		t.Fatalf("after the untick %q", got)
	}
	// Another org, or an addendum of another package, is not found.
	f.foreignTick(t, subA, add1)
	if code := f.m.status(t, http.MethodPut, "/api/projects/"+f.project+"/submissions/"+subA+"/acknowledgements", []byte(`{"addendum":"`+newUUID(t)+`","acknowledged":true}`)); code != http.StatusNotFound {
		t.Fatalf("unknown addendum = %d", code)
	}
}

func (f *tenderFixture) foreignTick(t *testing.T, sub, rep string) {
	t.Helper()
	other := f.a.member(t, newUUID(t))
	project := other.createProject(t, "Other org")
	for _, p := range []string{project, f.project} {
		if code := other.status(t, http.MethodPut, "/api/projects/"+p+"/submissions/"+sub+"/acknowledgements", []byte(`{"addendum":"`+rep+`","acknowledged":true}`)); code != http.StatusNotFound && code != http.StatusForbidden {
			t.Fatalf("another org's tick = %d", code)
		}
	}
}

// The link page lists each issued addendum newest first, "New" until the
// link is opened after it, and serves its notice and documents; a sealed
// tender listed on an addendum never shows; another firm's or another
// package's link reads none of it.
func TestAddendumOnTheLinkPage(t *testing.T) {
	f := releasedTender(t, 2)
	ms := f.released(t)
	guestOf := func(m releasedMessage) *guest {
		token := m.body[strings.Index(m.body, "/g#t=")+5:][:64]
		jar, _ := cookiejar.New(nil)
		g := &guest{f: &guestFixture{a: f.a}, client: &http.Client{Jar: jar}, token: token}
		if code, raw := g.raw(t, http.MethodPost, "/api/guest/session", []byte(`{"token":"`+token+`"}`), true); code != http.StatusNoContent {
			t.Fatalf("exchange = %d %s", code, raw)
		}
		return g
	}
	page := func(g *guest) store.GuestPageView {
		t.Helper()
		var p store.GuestPageView
		_, raw := g.raw(t, http.MethodGet, "/api/guest", nil, false)
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(raw)
		}
		g.share = p.Share
		return p
	}
	a := guestOf(ms[0])
	if p := page(a); len(p.Addenda) != 0 {
		t.Fatalf("addenda before any %+v", p.Addenda)
	}
	extra := f.doc(t, f.m, f.project, "A-301 Detail.pdf", "A-301", "C", []byte("%PDF addendum detail"))
	d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Q", "answer": "A"}}, "document_ids": []string{extra}}, http.StatusOK)
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
	d2 := f.draft(t, map[string]any{"closes_on": "2099-12-20"}, http.StatusOK)
	if code, text := f.issue(t, d2.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue 2 = %d %s", code, text)
	}
	p := page(a)
	if len(p.Addenda) != 2 || p.Addenda[0].Number != 2 || p.Addenda[1].Number != 1 || !p.Addenda[0].New || !p.Addenda[1].New ||
		len(p.Addenda[1].Documents) != 1 || p.Addenda[1].Documents[0].Number != "A-301" {
		t.Fatalf("page addenda %+v", p.Addenda)
	}
	// Opened now: no longer new, and the sheet counts the open.
	if p := page(a); p.Addenda[0].New || p.Addenda[1].New {
		t.Fatalf("still new after opening %+v", p.Addenda)
	}
	if s := f.sheet(t); s.Addenda[0].OpenedBy != 1 || s.Addenda[0].Recipients != 2 {
		t.Fatalf("opened by %d of %d", s.Addenda[0].OpenedBy, s.Addenda[0].Recipients)
	}
	resp := a.send(t, http.MethodGet, "/api/guest/addenda/"+p.Addenda[1].ID+"/file", nil, false, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") || !strings.Contains(resp.Header.Get("Content-Disposition"), "Addendum 1.pdf") {
		t.Fatalf("notice = %d %s", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}
	resp = a.send(t, http.MethodGet, "/api/guest/documents/"+extra+"/file", nil, false, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("addendum document = %d", resp.StatusCode)
	}
	// The RFT's own issue is not an addendum, and an unknown id is nothing.
	for _, id := range []string{f.rftIssue, newUUID(t)} {
		resp = a.send(t, http.MethodGet, "/api/guest/addenda/"+id+"/file", nil, false, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("addenda/%s = %d", id, resp.StatusCode)
		}
	}
	// A document issued on an addendum that is later a tender sealed until
	// closing drops off the page and is not served; and no addendum takes a
	// sealed document.
	later := f.doc(t, f.m, f.project, "Later sealed.pdf", "S-1", "A", []byte("%PDF later sealed"))
	d3 := f.draft(t, map[string]any{"document_ids": []string{later}}, http.StatusOK)
	if code, text := f.issue(t, d3.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue 3 = %d %s", code, text)
	}
	if _, err := f.conn.Exec(context.Background(), `INSERT INTO submissions (org_id,id,project_id,package_id,firm_id,document_id,filename,status,received_on,lodged_at)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6::uuid,'Later sealed.pdf','received',current_date,now())`, f.m.orgID, newUUID(t), f.project, f.pkg, f.firms[0], later); err != nil {
		t.Fatal(err)
	}
	if p := page(a); p.Addenda[0].Number != 3 || len(p.Addenda[0].Documents) != 0 {
		t.Fatalf("a sealed document on the page %+v", p.Addenda[0])
	}
	resp = a.send(t, http.MethodGet, "/api/guest/documents/"+later+"/file", nil, false, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("sealed addendum document = %d", resp.StatusCode)
	}
	f.draft(t, map[string]any{"document_ids": []string{later}}, http.StatusConflict)
	// Download all carries each addendum's notice and documents under its
	// own folder, and never the sealed one.
	zipOf := func(g *guest) []string {
		t.Helper()
		code, body := g.raw(t, http.MethodGet, "/api/guest/documents.zip", nil, false)
		if code != http.StatusOK {
			t.Fatalf("zip = %d %.200s", code, body)
		}
		return zipNames(t, body)
	}
	names := strings.Join(zipOf(a), "|")
	for _, want := range []string{"Addenda/Addendum 1/Addendum 1.pdf", "Addenda/Addendum 1/A-301 Detail.pdf", "Addenda/Addendum 2/Addendum 2.pdf", "Addenda/Addendum 3/Addendum 3.pdf"} {
		if !strings.Contains(names, want) {
			t.Fatalf("zip lacks %s: %s", want, names)
		}
	}
	if strings.Contains(names, "Later sealed") {
		t.Fatalf("zip holds a sealed tender: %s", names)
	}
	// A firm that declines reads no addendum.
	b := guestOf(ms[1])
	page(b)
	f.m.call(t, http.MethodPatch, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations/"+f.firms[1], []byte(`{"declined":true}`), http.StatusOK, nil)
	if p := page(b); len(p.Addenda) != 0 {
		t.Fatalf("declined firm's page %+v", p.Addenda)
	}
	if names := strings.Join(zipOf(b), "|"); strings.Contains(names, "Addenda/") {
		t.Fatalf("declined firm's zip %s", names)
	}
	resp = b.send(t, http.MethodGet, "/api/guest/addenda/"+p.Addenda[1].ID+"/file", nil, false, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("declined firm's notice = %d", resp.StatusCode)
	}
	// Another package's link reads none of this package's addenda.
	f.project = f.m.createProject(t, "Second project")
	f.docs = []string{f.doc(t, f.m, f.project, "B-101 Plan.pdf", "B-101", "A", []byte("%PDF second plan"))}
	f.addPackage(t, 1)
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	all := f.released(t)
	c := guestOf(all[len(all)-1])
	if p := page(c); len(p.Addenda) != 0 {
		t.Fatalf("other package's page %+v", p.Addenda)
	}
	for _, path := range []string{"/api/guest/addenda/" + p.Addenda[1].ID + "/file", "/api/guest/documents/" + extra + "/file"} {
		resp = c.send(t, http.MethodGet, path, nil, false, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("other package %s = %d", path, resp.StatusCode)
		}
	}
}

// Chat's draft is refused a new closing the PM never gave: a date in an
// operation must be in the PM's words or a tool result of the same turn.
func TestChatAddendumClosingNeedsThePMsDate(t *testing.T) {
	var pkg string
	_, m, project, model := chatApp(t, func(n int, conv llm.Conversation) llm.Turn {
		switch n {
		case 1:
			return applyCall("procurement", true, op("procurement.draft_addendum", map[string]any{"package": pkg, "closes_on": "2099-12-18"}))
		case 2:
			if last := string(conv.History[len(conv.History)-1]); !strings.Contains(last, "Say the figure") {
				t.Errorf("the refusal was not fed back: %s", last)
			}
			return llm.Turn{Text: "What should the new closing be?"}
		}
		return llm.Turn{Text: "Done."}
	})
	var row struct {
		ID string `json:"id"`
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/procurement/rows", []byte(`{"discipline_id":"consultant.town_planner"}`), http.StatusCreated, &row)
	pkg = row.ID
	m.chat(t, project, "", "Extend the planner tender")
	if model.calls() != 2 {
		t.Fatalf("%d model calls", model.calls())
	}
	var s store.TenderSheet
	m.getJSON(t, "/api/projects/"+project+"/packages/"+pkg+"/tender", &s)
	if s.AddendumDraft != nil {
		t.Fatalf("a closing nobody gave was drafted: %+v", s.AddendumDraft)
	}
}
