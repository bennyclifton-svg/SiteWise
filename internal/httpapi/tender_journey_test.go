package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"sitewise/internal/httpapi"
	"sitewise/internal/identity"
	"sitewise/internal/invoices"
	"sitewise/internal/program"
	psample "sitewise/internal/proposals/sample"
	"sitewise/internal/reports"
	"sitewise/internal/reports/render"
	"sitewise/internal/store"
)

// Layer 1 of the tender simulation suite
// (docs/plans/2026-11-27-tender-simulation-suite.md, sections 1 to 3 and
// 5): one tender walked through the routes from invitation to the tender
// record, with the suite's six firms, asserting the probity invariants at
// every stage. The per-slice tests stay; this one proves the steps compose.
// Every firm, figure and question is invented.
//
// The routes read the server's own clock (time.Now) and there is no test
// hook to move it, so "the clock passes" is done as the per-slice tests do
// it: the tender row's closing is moved in the database. A sent message is
// frozen by the database, so the quiet firm's Release cannot be aged three
// business days and Attention's quiet-firm line is asserted absent only.
// Nothing else is written behind the routes' backs except the issued RFT,
// which the fixture seeds as every tender test does (the RFP issue route's
// clause gates are not what this is about).

// The cast (suite plan section 3).
const (
	roleA = iota // the benchmark
	roleB        // revises
	roleC        // misses an addendum
	roleD        // late
	roleE        // declines
	roleF        // silent
)

var roleName = []string{"A", "B", "C", "D", "E", "F"}

// lodged is one tender the journey lodged: its figures, so the leak sweep
// can look for them, and its sealed document's bytes.
type lodged struct {
	who    string
	sub    string
	doc    string
	lines  []int64 // cents, ex GST
	pdf    []byte
	marker string // a phrase printed only in this tender's document
}

func (l lodged) total() int64 {
	var t int64
	for _, c := range l.lines {
		t += c
	}
	return t
}

type journey struct {
	*tenderFixture
	guests   [6]*guest
	items    []string // the price table's base item labels, in order
	keys     []string // and their keys
	lodged   []lodged
	closesOn string // the closing nominated at Release (a date)
	monthly  string // the project report's id
}

func newJourney(t *testing.T) *journey {
	t.Helper()
	j := &journey{tenderFixture: newTenderFixture(t, 6, withProfile(t), greenProposals)}
	var table priceTableBody
	j.m.getJSON(t, "/api/projects/"+j.project+"/procurement/packages/"+j.pkg+"/prices", &table)
	for _, it := range table.Items {
		if it.Base && len(j.items) < 2 {
			j.items, j.keys = append(j.items, it.Label), append(j.keys, it.Key)
		}
	}
	if len(j.items) == 0 {
		t.Fatal("the package has no base schedule")
	}
	today := store.SydneyDate(time.Now())
	closes, ok := program.BusinessDayAfter(program.Calendar{}, today, 10)
	if !ok {
		t.Fatal("no closing date")
	}
	j.closesOn = closes
	return j
}

func (j *journey) pkgBase() string {
	return "/api/projects/" + j.project + "/procurement/packages/" + j.pkg
}

func (j *journey) invitation(i int) string {
	return j.pkgBase() + "/invitations/" + j.firms[i]
}

// lodge sends a tender through firm i's link: a PDF with the given line
// prices (one per base item) and a sentence of its own, then waits for the
// reading on arrival.
func (j *journey) lodge(t *testing.T, i int, name, words string, cents ...int64) lodged {
	t.Helper()
	var lines []psample.Line
	for k, c := range cents {
		if k < len(j.items) {
			lines = append(lines, psample.Line{Label: j.items[k], Cents: c})
		}
	}
	cents = cents[:len(lines)]
	marker := fmt.Sprintf("Journey sealed offer %s %s", roleName[i], name[:len(name)-4])
	pdf := psample.PDF(psample.Proposal{Firm: j.names[i], Email: j.emails[i], Lines: lines,
		Rates: []psample.Line{{Label: words, Cents: 19500}, {Label: marker, Cents: 19500}}})
	code, body := j.guests[i].raw(t, http.MethodPost, "/api/guest/quote?name="+url.QueryEscape(name), pdf, true)
	if code != http.StatusCreated {
		t.Fatalf("firm %s lodges %s = %d %s", roleName[i], name, code, body)
	}
	l := lodged{who: roleName[i] + " " + name, lines: cents, pdf: pdf, marker: marker}
	if err := j.conn.QueryRow(context.Background(), `SELECT id::text, document_id::text FROM submissions WHERE org_id=$1::uuid AND filename=$2`, j.m.orgID, name).Scan(&l.sub, &l.doc); err != nil {
		t.Fatal(err)
	}
	(&guestFixture{a: j.a, m: j.m, project: j.project, pkg: j.pkg}).waitRead(t, l.sub)
	j.lodged = append(j.lodged, l)
	return l
}

// expect is one stage's statuses: the package's and each firm's.
type expect struct {
	pkg   string
	firms [6]string
}

// check reads the sheet and the board and asserts the statuses, that the
// board says what the sheet says, and the mail invariants over every
// message sent so far.
func (j *journey) check(t *testing.T, want expect) store.TenderSheet {
	t.Helper()
	s := j.sheet(t)
	if s.Tender.Status != want.pkg {
		t.Errorf("package status %q, want %q (%s)", s.Tender.Status, want.pkg, s.Tender.Words)
	}
	byFirm := map[string]store.Tenderer{}
	for _, x := range s.Tenderers {
		byFirm[x.FirmID] = x
	}
	for i, w := range want.firms {
		if got := byFirm[j.firms[i]]; got.Status != w {
			t.Errorf("firm %s status %q (%s), want %q", roleName[i], got.Status, got.Words, w)
		}
	}
	var board struct {
		Packages map[string][]struct {
			FirmID       string `json:"firm_id"`
			SubmissionID string `json:"submission_id"`
			TenderStatus string `json:"tender_status"`
			TenderWords  string `json:"tender_words"`
		} `json:"packages"`
		Tenders map[string]store.PackageTender `json:"tenders"`
	}
	j.m.getJSON(t, "/api/projects/"+j.project+"/procurement/board", &board)
	if got := board.Tenders[j.pkg]; got.Status != s.Tender.Status || got.Words != s.Tender.Words {
		t.Errorf("board tender %q %q, sheet %q %q", got.Status, got.Words, s.Tender.Status, s.Tender.Words)
	}
	seen := map[string]bool{}
	for _, c := range board.Packages[j.pkg] {
		x, ok := byFirm[c.FirmID]
		if !ok || seen[c.FirmID] {
			continue
		}
		seen[c.FirmID] = true
		if c.TenderStatus != x.Status || c.TenderWords != x.Words {
			t.Errorf("board card of %s says %q %q, the sheet %q %q", x.FirmName, c.TenderStatus, c.TenderWords, x.Status, x.Words)
		}
	}
	for i := range j.firms {
		if !seen[j.firms[i]] {
			t.Errorf("firm %s has no card on the board", roleName[i])
		}
	}
	j.mailInvariants(t)
	return s
}

// mailInvariants: every message on the project goes To one firm (or is the
// PM's own), copied to the PM only, and names no other firm's address or
// name.
func (j *journey) mailInvariants(t *testing.T) {
	t.Helper()
	for _, m := range j.outSince(t, 0) {
		own := -1
		for i, id := range j.firms {
			if id == m.firm {
				own = i
			}
		}
		if own < 0 {
			t.Errorf("message %d (%s) has no firm", m.number, m.subject)
			continue
		}
		if m.to != j.emails[own] || !strings.EqualFold(m.cc, j.email) {
			t.Errorf("message %d to firm %s goes to %q cc %q", m.number, roleName[own], m.to, m.cc)
		}
		for i := range j.firms {
			if i != own && (strings.Contains(m.to+m.cc+m.subject+m.body, j.emails[i]) || strings.Contains(m.subject+m.body, j.names[i])) {
				t.Errorf("message %d to firm %s names firm %s", m.number, roleName[own], roleName[i])
			}
		}
	}
}

// sentTo are the firms (by role) that got a message whose body holds words,
// numbered after n.
func (j *journey) sentTo(t *testing.T, n int, words string) map[int]int {
	t.Helper()
	got := map[int]int{}
	for _, m := range j.outSince(t, n) {
		if !strings.Contains(m.body, words) {
			continue
		}
		for i, id := range j.firms {
			if id == m.firm {
				got[i]++
			}
		}
	}
	return got
}

func (j *journey) lastNumber(t *testing.T) int {
	t.Helper()
	return j.count(t, `SELECT COALESCE(max(number),0) FROM mail_messages WHERE org_id=$1::uuid AND project_id=$2::uuid`, j.m.orgID, j.project)
}

// sameRecipients: each firm in want got exactly one message, and no other
// firm got one.
func sameRecipients(t *testing.T, what string, got map[int]int, want ...int) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s went to %v, want %v", what, got, want)
	}
	for _, i := range want {
		if got[i] != 1 {
			t.Errorf("%s: firm %s got %d messages", what, roleName[i], got[i])
		}
	}
}

// attention asserts which tender lines Attention shows: each of has, and
// none of hasNot.
func (j *journey) attention(t *testing.T, has, hasNot []string) {
	t.Helper()
	text := j.m.plainRead(t, j.project, "attention")
	for _, w := range has {
		if !strings.Contains(text, w) {
			t.Errorf("Attention lacks %q:\n%s", w, text)
		}
	}
	for _, w := range hasNot {
		if strings.Contains(text, w) {
			t.Errorf("Attention shows %q:\n%s", w, text)
		}
	}
}

// Attention's tender lines, as reports/attention.go words them.
const (
	attQuiet    = "not opened the link"
	attLate     = "a late tender, compared and marked late"
	attAddenda  = "does not acknowledge an addendum"
	attOverdue  = "tender query is past its due date"
	attThin     = "with fewer than two tenders"
	attClosing  = "within two business days"
	attLetters  = "close-out letters not sent"
	attValidity = "validity ending within two business days"
)

func (j *journey) ackStates(s store.TenderSheet, i int) string {
	for _, x := range s.Tenderers {
		if x.FirmID == j.firms[i] {
			var parts []string
			for _, a := range x.Addenda {
				parts = append(parts, a.State)
			}
			return strings.Join(parts, " ")
		}
	}
	return ""
}

func (j *journey) submissionStatus(t *testing.T, sub string) string {
	t.Helper()
	var s string
	if err := j.conn.QueryRow(context.Background(), `SELECT status FROM submissions WHERE org_id=$1::uuid AND id::text=$2`, j.m.orgID, sub).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (j *journey) closingAtReceipt(t *testing.T, sub string) time.Time {
	t.Helper()
	var at time.Time
	if err := j.conn.QueryRow(context.Background(), `SELECT closes_at_receipt FROM submissions WHERE org_id=$1::uuid AND id::text=$2`, j.m.orgID, sub).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// stage runs one step as a subtest; a failed stage stops the journey, since
// every later stage stands on it.
func stage(t *testing.T, name string, fn func(t *testing.T)) {
	t.Helper()
	if !t.Run(name, fn) {
		t.FailNow()
	}
}

func TestTenderJourney(t *testing.T) {
	j := newJourney(t)
	hits := j.a.jevHits.Load()
	inv, snt, opn, tnd, lat, dec := store.TendererInvited, store.TendererSent, store.TendererOpened, store.TendererTendered, store.TendererLate, store.TendererDeclined
	suc, uns, non := store.TendererSuccessful, store.TendererUnsuccessful, store.TendererNoTender
	syd := store.SydneyLocation()
	var releaseClosing, extended time.Time
	var tq1 string
	var add1 store.Addendum
	var bFirst, bRevised, aTender, cTender, dLate lodged

	stage(t, "01_invite_six_and_issue_RFT", func(t *testing.T) {
		s := j.check(t, expect{store.TenderIssued, [6]string{inv, inv, inv, inv, inv, inv}})
		if !s.Release.Ready || len(s.Tenderers) != 6 || s.Particulars.IssueID == "" {
			t.Fatalf("before Release %+v", s.Release)
		}
		j.attention(t, nil, []string{attQuiet, attLate, attAddenda, attClosing})
	})

	stage(t, "02_release", func(t *testing.T) {
		code, text := j.release(t, map[string]any{"closes_on": j.closesOn, "closes_time": "17:00", "accept_late": true})
		if code != http.StatusAccepted {
			t.Fatalf("release = %d %s", code, text)
		}
		s := j.check(t, expect{store.TenderOut, [6]string{snt, snt, snt, snt, snt, snt}})
		if s.Tender.ClosesAt == nil || s.Tender.ClosesAt.In(syd).Format("2006-01-02 15:04") != j.closesOn+" 17:00" || !s.Tender.AcceptLate || !s.Tender.Held {
			t.Fatalf("after Release %+v", s.Tender)
		}
		releaseClosing = *s.Tender.ClosesAt
		sameRecipients(t, "Release", j.sentTo(t, 0, "/g#t="), roleA, roleB, roleC, roleD, roleE, roleF)
		// A Release message carries only its own firm's link.
		tokens := map[string]bool{}
		for _, m := range j.released(t) {
			tok := m.body[strings.Index(m.body, "/g#t=")+5:][:64]
			if tokens[tok] {
				t.Fatal("two firms were sent the same link")
			}
			tokens[tok] = true
		}
	})

	stage(t, "03_five_open_links_F_never", func(t *testing.T) {
		for _, i := range []int{roleA, roleB, roleC, roleD, roleE} {
			j.guests[i] = j.firmGuest(t, i)
		}
		j.check(t, expect{store.TenderOut, [6]string{opn, opn, opn, opn, opn, snt}})
		// A link opens one firm's page: its own address, no other firm's.
		for _, i := range []int{roleA, roleB, roleC, roleD, roleE} {
			p, raw := guestPage(t, j.guests[i])
			if p.To != j.emails[i] || p.Quote == nil || !p.Quote.OutToTender {
				t.Errorf("firm %s's page %+v", roleName[i], p)
			}
			for k := range j.firms {
				if k != i && (strings.Contains(raw, j.emails[k]) || strings.Contains(raw, j.names[k]) || strings.Contains(raw, j.firms[k])) {
					t.Errorf("firm %s's page names firm %s", roleName[i], roleName[k])
				}
			}
		}
		// The quiet-firm line needs F's Release message three business days
		// old. The routes read the real clock and a sent message is frozen
		// (the database refuses to edit it), so the test cannot age it: on
		// the day of Release no firm is quiet yet.
		j.attention(t, nil, []string{attQuiet})
	})

	stage(t, "04_E_declines", func(t *testing.T) {
		j.m.call(t, http.MethodPatch, j.invitation(roleE), []byte(`{"declined":true,"reason":"No capacity this quarter"}`), http.StatusOK, nil)
		s := j.check(t, expect{store.TenderOut, [6]string{opn, opn, opn, opn, dec, snt}})
		if s.Tender.Firms != 5 {
			t.Errorf("%d live firms, want 5", s.Tender.Firms)
		}
	})

	stage(t, "05_A_asks_a_question", func(t *testing.T) {
		if code, raw := ask(t, j.guests[roleA], "Does the planning report need to cover the heritage item on the adjoining lot?"); code != http.StatusCreated {
			t.Fatalf("ask = %d %s", code, raw)
		}
		s := j.check(t, expect{store.TenderOut, [6]string{opn, opn, opn, opn, dec, snt}})
		if len(s.Queries) != 1 || s.Queries[0].Label != "TQ-1" || s.Queries[0].FirmName != j.names[roleA] || s.Queries[0].Status != "open" {
			t.Fatalf("queries %+v", s.Queries)
		}
		tq1 = s.Queries[0].ID
		for _, i := range []int{roleB, roleC, roleD} {
			if p, raw := guestPage(t, j.guests[i]); len(p.Questions.Asked) != 0 || strings.Contains(raw, "heritage") {
				t.Errorf("firm %s's page shows A's question", roleName[i])
			}
		}
		j.attention(t, nil, []string{attOverdue})
	})

	stage(t, "06_addendum_1_answers_TQ1", func(t *testing.T) {
		before := j.lastNumber(t)
		d := j.draft(t, map[string]any{"answers": []map[string]string{{"question": "Must the planning report cover the heritage item on the adjoining lot?",
			"answer": "Yes: include a heritage impact statement for the adjoining item.", "query_id": tq1}}}, http.StatusOK)
		if len(d.NameWarnings) != 0 {
			t.Fatalf("name warnings %v", d.NameWarnings)
		}
		if code, text := j.issue(t, d.ReportID); code != http.StatusAccepted {
			t.Fatalf("issue = %d %s", code, text)
		}
		s := j.check(t, expect{store.TenderOut, [6]string{opn, opn, opn, opn, dec, snt}})
		if len(s.Addenda) != 1 || s.Addenda[0].Recipients != 5 || s.Queries[0].Status != "answered" || s.Queries[0].Addendum != 1 {
			t.Fatalf("addenda %+v queries %+v", s.Addenda, s.Queries)
		}
		add1 = s.Addenda[0]
		sameRecipients(t, "Addendum 1", j.sentTo(t, before, "Addendum 1 to the request for proposal"), roleA, roleB, roleC, roleD, roleF)
		// The notice names no firm, the asker least of all.
		resp := j.guests[roleB].send(t, http.MethodGet, "/api/guest/addenda/"+add1.VersionID+"/file", nil, false, nil)
		pdf, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		notice := pdfText(t, pdf)
		if resp.StatusCode != http.StatusOK || !strings.Contains(notice, "heritage") {
			t.Fatalf("notice = %d %q", resp.StatusCode, notice)
		}
		for i, name := range j.names {
			if strings.Contains(notice, name) || strings.Contains(notice, j.emails[i]) {
				t.Errorf("Addendum 1 names firm %s", roleName[i])
			}
		}
		// E, declined, has no addendum on its page; A reads its question answered.
		if p, _ := guestPage(t, j.guests[roleE]); len(p.Addenda) != 0 {
			t.Errorf("the declined firm's page lists %d addenda", len(p.Addenda))
		}
		if p, _ := guestPage(t, j.guests[roleA]); len(p.Addenda) != 1 || len(p.Questions.Asked) != 1 || p.Questions.Asked[0].State != "answered" {
			t.Errorf("A's page %+v %+v", p.Addenda, p.Questions)
		}
	})

	stage(t, "07_B_lodges_early", func(t *testing.T) {
		bFirst = j.lodge(t, roleB, "B tender first.pdf", "Addendum No.1 is allowed for.", 3976500, 2815400)
		s := j.check(t, expect{store.TenderOut, [6]string{opn, tnd, opn, opn, dec, snt}})
		if !s.Tender.Held || s.Tender.Tenders != 1 {
			t.Fatalf("after B's tender %+v", s.Tender)
		}
		if at := j.closingAtReceipt(t, bFirst.sub); !at.Equal(releaseClosing) {
			t.Fatalf("B's closing at receipt %s, want %s", at, releaseClosing)
		}
		if got := j.ackStates(s, roleB); got != "acknowledged" {
			t.Errorf("B's acknowledgements %q", got)
		}
	})

	stage(t, "08_leak_sweep_one_tender_in", func(t *testing.T) { j.leakSweep(t, true) })

	stage(t, "09_addendum_2_document_and_extension", func(t *testing.T) {
		before := j.lastNumber(t)
		rev := j.doc(t, j.m, j.project, "A-101 Plan rev C.pdf", "A-101", "C", []byte("%PDF tender plan revised"))
		to, ok := program.BusinessDayAfter(program.Calendar{}, j.closesOn, 5)
		if !ok {
			t.Fatal("no extension date")
		}
		d := j.draft(t, map[string]any{"document_ids": []string{rev}, "closes_on": to, "closes_time": "17:00"}, http.StatusOK)
		if d.ClosesAt == nil {
			t.Fatalf("draft %+v", d)
		}
		if code, text := j.issue(t, d.ReportID); code != http.StatusAccepted {
			t.Fatalf("issue = %d %s", code, text)
		}
		s := j.check(t, expect{store.TenderOut, [6]string{opn, tnd, opn, opn, dec, snt}})
		if len(s.Addenda) != 2 || s.Tender.ClosesAt == nil || s.Tender.ClosesAt.In(syd).Format("2006-01-02 15:04") != to+" 17:00" || !s.Tender.Held {
			t.Fatalf("after the extension %+v %+v", s.Tender, s.Addenda)
		}
		extended = *s.Tender.ClosesAt
		sameRecipients(t, "Addendum 2", j.sentTo(t, before, "Addendum 2 to the request for proposal"), roleA, roleB, roleC, roleD, roleF)
		// The extension changes no earlier verdict: B's tender was judged on
		// the closing in force when it came.
		if at := j.closingAtReceipt(t, bFirst.sub); !at.Equal(releaseClosing) {
			t.Errorf("B's closing at receipt moved to %s", at)
		}
		// B lodged before Addendum 2: it is not asked to acknowledge it.
		if got := j.ackStates(s, roleB); got != "acknowledged not_applicable" && !strings.HasPrefix(got, "acknowledged") {
			t.Errorf("B's acknowledgements %q", got)
		}
	})

	stage(t, "10_B_lodges_revised", func(t *testing.T) {
		bRevised = j.lodge(t, roleB, "B tender revised.pdf", "Addenda 1 and 2 are allowed for.", 3850100, 2702300)
		s := j.check(t, expect{store.TenderOut, [6]string{opn, tnd, opn, opn, dec, snt}})
		if st := j.submissionStatus(t, bFirst.sub); st != store.SubmissionSuperseded {
			t.Errorf("B's first tender is %q, want superseded", st)
		}
		if st := j.submissionStatus(t, bRevised.sub); st == store.SubmissionSuperseded {
			t.Errorf("B's revised tender is superseded")
		}
		if s.Tender.Tenders != 1 {
			t.Errorf("%d tenders, want 1 (B's revision replaces its first)", s.Tender.Tenders)
		}
		if at := j.closingAtReceipt(t, bRevised.sub); !at.Equal(extended) {
			t.Errorf("B's revision judged on %s, want the extended closing %s", at, extended)
		}
	})

	stage(t, "11_A_and_C_lodge", func(t *testing.T) {
		aTender = j.lodge(t, roleA, "A tender.pdf", "Addenda 1 and 2 are acknowledged.", 4187300, 2261900)
		cTender = j.lodge(t, roleC, "C tender.pdf", "Addendum No.1 is allowed for.", 3699800, 2934745)
		s := j.check(t, expect{store.TenderOut, [6]string{tnd, tnd, tnd, opn, dec, snt}})
		if got := j.ackStates(s, roleA); got != "acknowledged acknowledged" {
			t.Errorf("A's acknowledgements %q", got)
		}
		if got := j.ackStates(s, roleC); got != "acknowledged to_check" {
			t.Errorf("C's acknowledgements %q", got)
		}
		if s.Tender.AddendaToCheck != 1 || s.Tender.Tenders != 3 {
			t.Errorf("to check %d, tenders %d", s.Tender.AddendaToCheck, s.Tender.Tenders)
		}
		j.attention(t, []string{attAddenda}, []string{attLate, attClosing, attQuiet})
	})

	stage(t, "12_leak_sweep_three_tenders_in", func(t *testing.T) { j.leakSweep(t, true) })

	stage(t, "13_closing_passes", func(t *testing.T) {
		j.setClosing(t, time.Now().Add(-time.Minute))
		s := j.check(t, expect{store.TenderClosed, [6]string{tnd, tnd, tnd, opn, dec, snt}})
		if s.Tender.Held {
			t.Fatal("still held after closing")
		}
		// Each verdict stands as it was given at receipt.
		for _, l := range []lodged{bRevised, aTender, cTender} {
			if at := j.closingAtReceipt(t, l.sub); !at.Equal(extended) {
				t.Errorf("%s judged on %s", l.who, at)
			}
		}
		if at := j.closingAtReceipt(t, bFirst.sub); !at.Equal(releaseClosing) {
			t.Errorf("B's first judged on %s", at)
		}
		// An addendum is refused once closed.
		j.draft(t, map[string]any{"answers": []map[string]string{{"question": "Q", "answer": "A"}}}, http.StatusConflict)
	})

	stage(t, "14_D_lodges_late", func(t *testing.T) {
		dLate = j.lodge(t, roleD, "D tender.pdf", "Addenda 1 and 2 are allowed for.", 3555500, 2777700)
		s := j.check(t, expect{store.TenderClosed, [6]string{tnd, tnd, tnd, lat, dec, snt}})
		if s.Tender.Late != 1 {
			t.Errorf("%d late, want 1", s.Tender.Late)
		}
		// Judged on the closing in force at lodgement: the one that passed.
		if at := j.closingAtReceipt(t, dLate.sub); !s.Tender.ClosesAt.Equal(at) {
			t.Errorf("D judged on %s, the closing is %s", at, s.Tender.ClosesAt)
		}
		j.attention(t, []string{attLate, attAddenda}, []string{attThin, attClosing})
	})

	stage(t, "15_receipt_record", func(t *testing.T) {
		s := j.sheet(t)
		got := map[string]store.TenderReceipt{}
		for _, r := range s.Receipt {
			got[r.FirmID] = r
		}
		if len(s.Receipt) != 4 {
			t.Errorf("%d receipt lines, want 4: %+v", len(s.Receipt), s.Receipt)
		}
		for _, i := range []int{roleA, roleB, roleC} {
			if r, ok := got[j.firms[i]]; !ok || r.Late || !r.ByLink {
				t.Errorf("firm %s receipt %+v", roleName[i], r)
			}
		}
		if r, ok := got[j.firms[roleD]]; !ok || !r.Late || !r.ByLink || len(r.Files) != 1 || r.Files[0].SubmissionID != dLate.sub {
			t.Errorf("D's receipt %+v", r)
		}
		for _, i := range []int{roleE, roleF} {
			if _, ok := got[j.firms[i]]; ok {
				t.Errorf("firm %s has a receipt line", roleName[i])
			}
		}
	})

	stage(t, "16_prices_open", func(t *testing.T) {
		j.leakSweep(t, false)
		s := j.sheet(t)
		if got := j.ackStates(s, roleC); got != "acknowledged to_check" {
			t.Errorf("C's acknowledgements after closing %q", got)
		}
	})

	stage(t, "17_clarification_to_C", func(t *testing.T) {
		before := j.lastNumber(t)
		// Another firm's address is refused.
		if code, _, _ := j.clarify(t, j.firms[roleC], []string{j.emails[roleA]}, nil); code == http.StatusAccepted {
			t.Fatal("a clarification to C went to A's address")
		}
		code, _, text := j.clarify(t, j.firms[roleC], []string{j.emails[roleC]}, nil)
		if code != http.StatusAccepted {
			t.Fatalf("clarification = %d %s", code, text)
		}
		out := j.outSince(t, before)
		if len(out) != 1 || out[0].firm != j.firms[roleC] || out[0].to != j.emails[roleC] {
			t.Fatalf("clarification queued %+v", out)
		}
		s := j.check(t, expect{store.TenderClosed, [6]string{tnd, tnd, tnd, lat, dec, snt}})
		if len(s.Clarifications) != 1 || s.Clarifications[0].FirmID != j.firms[roleC] {
			t.Errorf("clarifications %+v", s.Clarifications)
		}
	})

	stage(t, "18_award_A", func(t *testing.T) {
		// The Award dialog's lines: every priced appointment row of A's
		// column, as the screen sends them.
		var prices struct {
			Columns []struct {
				Submission struct {
					ID      string `json:"id"`
					Version int64  `json:"version"`
				} `json:"submission"`
				AppointmentRows []store.AppointmentRow `json:"appointment_rows"`
			} `json:"columns"`
		}
		j.m.getJSON(t, j.pkgBase()+"/prices", &prices)
		var rows []string
		var version int64
		for _, c := range prices.Columns {
			if c.Submission.ID != aTender.sub {
				continue
			}
			version = c.Submission.Version
			for _, r := range c.AppointmentRows {
				if r.Included && r.Amount != nil && r.State == "priced" {
					rows = append(rows, r.ID)
				}
			}
		}
		if len(rows) == 0 {
			t.Fatalf("A's column has no priced appointment row: %+v", prices.Columns)
		}
		body, _ := json.Marshal(map[string]any{"submission_id": aTender.sub, "appointment": true, "version": version,
			"lines": []map[string]any{{"label": "Planning services", "appointment_ids": rows}}})
		if code, text := j.m.text(t, http.MethodPost, j.pkgBase()+"/award/preview", body); code != http.StatusOK || !strings.Contains(text, `"total":"`+strconv.FormatFloat(float64(aTender.total())/100, 'f', 2, 64)+`"`) {
			t.Errorf("award preview = %d %s", code, text)
		}
		code, text := j.m.text(t, http.MethodPost, j.pkgBase()+"/award", body)
		if code != http.StatusCreated {
			t.Fatalf("award = %d %s", code, text)
		}
		var table priceTableBody
		if err := json.Unmarshal([]byte(text), &table); err != nil || table.Award == nil || centsOf(table.Award.Total) != aTender.total() {
			t.Errorf("award total %+v (want %s): %v", table.Award, centsText(aTender.total()), err)
		}
		j.check(t, expect{store.TenderAwarded, [6]string{suc, uns, uns, uns, dec, non}})
		j.attention(t, nil, []string{attLate, attAddenda, attLetters})
	})

	stage(t, "19_close_out_letters", func(t *testing.T) {
		before := j.lastNumber(t)
		s := j.sheet(t)
		if s.CloseOut == nil || len(s.CloseOut.Letters) != 4 || s.CloseOut.Letters[0].Kind != store.LetterAward || s.CloseOut.Letters[0].FirmID != j.firms[roleA] {
			t.Fatalf("close-out %+v", s.CloseOut)
		}
		if code, text := j.closeOut(t, defaultLetters(s)); code != http.StatusAccepted {
			t.Fatalf("close-out = %d %s", code, text)
		}
		out := j.outSince(t, before)
		if len(out) != 4 || out[0].firm != j.firms[roleA] {
			t.Fatalf("letters queued %+v", out)
		}
		got := map[string]bool{}
		for _, r := range out[1:] {
			got[r.firm] = true
			if strings.Contains(r.body, j.names[roleA]) || strings.Contains(r.body, "$") {
				t.Errorf("an unsuccessful notice names the winner or a price: %s", r.body)
			}
			for _, l := range j.lodged {
				if leak := figureIn([]byte(r.body), l); leak != "" {
					t.Errorf("an unsuccessful notice holds %s", leak)
				}
			}
		}
		if !got[j.firms[roleB]] || !got[j.firms[roleC]] || !got[j.firms[roleD]] || got[j.firms[roleE]] || got[j.firms[roleF]] {
			t.Errorf("unsuccessful notices to %v", got)
		}
		s = j.check(t, expect{store.TenderAwarded, [6]string{suc, uns, uns, uns, dec, non}})
		if s.CloseOut.Unsent != 0 {
			t.Errorf("%d letters unsent", s.CloseOut.Unsent)
		}
		// A link page after award says only that the tender is decided.
		for _, i := range []int{roleB, roleC} {
			p, raw := guestPage(t, j.guests[i])
			if p.Quote == nil || p.Quote.Closed != "This request for proposal has been decided." {
				t.Errorf("firm %s's page after award %+v", roleName[i], p.Quote)
			}
			if strings.Contains(raw, j.names[roleA]) {
				t.Errorf("firm %s's page names the winner", roleName[i])
			}
		}
	})

	stage(t, "20_tender_record", func(t *testing.T) {
		snap, err := j.a.store.TenderRecord(context.Background(), j.m.orgID, j.project, j.pkg, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		// The record is printed first in a child process with a deadline:
		// with this cast the renderer has been seen never to return, and a
		// request that spins inside the test server would hang the run.
		if !rendersInTime(t, snap, 20*time.Second) {
			t.Errorf("FINDING: the tender record of this six-firm tender does not print: render.PDFUnlimited did not return in 20 s " +
				"(it spins in gopdf's line breaking; GET .../tender/record would never answer). The route is not called.")
		} else {
			resp := j.m.do(t, http.MethodGet, j.base()+"/record", nil)
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
				t.Fatalf("record = %d %.200s", resp.StatusCode, body)
			}
		}
		var words []string
		for _, sec := range snap.Sections {
			words = append(words, sec.Title)
			for _, b := range sec.Blocks {
				words = append(words, b.Text)
				if b.Table != nil {
					for _, row := range b.Table.Rows {
						words = append(words, strings.Join(row, " | "))
					}
				}
			}
		}
		text := strings.Join(words, "\n")
		for _, want := range []string{"Lodgements", "Set at Release", "Extended by Addendum 2", "Declined", "No capacity this quarter", "Did not tender", "TQ-1",
			"On time", "Late", "Awarded to " + j.names[roleA], "Clarification", "Award letter", "Unsuccessful notice", "Sydney time"} {
			if !strings.Contains(text, want) {
				t.Errorf("the record lacks %q:\n%s", want, text)
				break
			}
		}
	})

	// Tender assembly (docs/plans/2026-11-29-tender-assembly.md, slice 1):
	// a second tender on the same project, started on the tender page with
	// the PM's own tender document and no RFP at all.
	stage(t, "21_own_document_tender", func(t *testing.T) {
		j.newOwnTender(t, "Joinery", "works", 2)
		own := j.doc(t, j.m, j.project, "Joinery RFT.pdf", "JT-1", "A", []byte("%PDF journey own tender document"))
		drawing := j.doc(t, j.m, j.project, "J-201 Joinery.pdf", "J-201", "C", []byte("%PDF journey joinery drawing"))
		held := j.doc(t, j.m, j.project, "J-202 Joinery.pdf", "J-202", "A", []byte("%PDF journey joinery not issued"))
		j.patchTender(t, map[string]any{"request": map[string]string{"kind": "document", "document_id": own}, "document_ids": []string{drawing}}, http.StatusOK)
		if s := j.sheet(t); !s.Release.Ready || s.Tender.RequestKind != store.RequestOwnDocument {
			t.Fatalf("own tender before Release %+v %v", s.Tender, s.Release.Blockers)
		}
		if code, text := j.release(t, map[string]any{"closes_on": j.closesOn, "closes_time": "17:00", "accept_late": false}); code != http.StatusAccepted {
			t.Fatalf("release = %d %s", code, text)
		}
		j.guests[0] = j.firmGuest(t, 0)
		p, _ := guestPage(t, j.guests[0])
		if p.Title != "Joinery tender" || len(p.Issues) != 0 || len(p.Documents) != 2 || p.Documents[0].ID != own || !p.Documents[0].TenderDocument || p.Quote == nil || !p.Quote.TakesTender {
			t.Fatalf("own tender page %+v", p)
		}
		// Only the frozen list: not a document held back, not the first tender's.
		for doc, want := range map[string]int{own: http.StatusOK, drawing: http.StatusOK, held: http.StatusNotFound, j.docs[0]: http.StatusNotFound} {
			if got := guestDownload(t, j.guests[0], doc); got != want {
				t.Errorf("download %s = %d, want %d", doc, got, want)
			}
		}
		j.lodge(t, 0, "Joinery tender A.pdf", "Joinery rates", 1500000)
		s := j.sheet(t)
		if s.Tender.Tenders != 1 || s.Tenderers[0].Status != store.TendererTendered {
			t.Fatalf("lodged %+v %+v", s.Tender, s.Tenderers[0])
		}
	})

	t.Logf("Jev calls during the journey: %d (the readings of %d lodgements)", j.a.jevHits.Load()-hits, len(j.lodged))
}

// rendersInTime prints the snapshot in a child process (this test binary,
// running TestTenderJourneyRenderChild) and says whether it finished in
// time; a renderer that never returns is killed with the child.
func rendersInTime(t *testing.T, snap reports.IssueSnapshot, limit time.Duration) bool {
	t.Helper()
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "record.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTenderJourneyRenderChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), "SITEWISE_JOURNEY_RENDER="+path)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		t.Fatalf("the record's render failed: %v: %s", err, out)
	}
	return true
}

// TestTenderJourneyRenderChild is rendersInTime's child: it prints one
// snapshot and exits. It does nothing in a normal run.
func TestTenderJourneyRenderChild(t *testing.T) {
	path := os.Getenv("SITEWISE_JOURNEY_RENDER")
	if path == "" {
		t.Skip("run only as rendersInTime's child")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snap reports.IssueSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if _, err := render.PDFUnlimited(snap); err != nil {
		t.Fatal(err)
	}
}

// TestTenderJourneyLateRefused is the second run (suite plan section 2):
// the late switch off, D's lodgement after closing is refused and nothing
// is stored.
func TestTenderJourneyLateRefused(t *testing.T) {
	j := newJourney(t)
	if code, text := j.release(t, map[string]any{"closes_on": j.closesOn, "closes_time": "17:00", "accept_late": false}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	j.guests[roleA], j.guests[roleD] = j.firmGuest(t, roleA), j.firmGuest(t, roleD)
	j.lodge(t, roleA, "A tender.pdf", "No addenda were issued to us.", 4187300, 2261900)
	j.setClosing(t, time.Now().Add(-time.Minute))
	files := j.count(t, `SELECT count(*) FROM files WHERE org_id=$1::uuid`, j.m.orgID)
	subs := j.count(t, `SELECT count(*) FROM submissions WHERE org_id=$1::uuid`, j.m.orgID)
	docs := j.count(t, `SELECT count(*) FROM documents WHERE org_id=$1::uuid`, j.m.orgID)
	pdf := psample.PDF(psample.Proposal{Firm: j.names[roleD], Lines: []psample.Line{{Label: j.items[0], Cents: 3555500}}})
	code, body := j.guests[roleD].raw(t, http.MethodPost, "/api/guest/quote?name=D+tender.pdf", pdf, true)
	if code != http.StatusConflict || !strings.HasPrefix(body, "Proposals closed at ") {
		t.Fatalf("late, late off = %d %s", code, body)
	}
	if j.count(t, `SELECT count(*) FROM files WHERE org_id=$1::uuid`, j.m.orgID) != files ||
		j.count(t, `SELECT count(*) FROM submissions WHERE org_id=$1::uuid`, j.m.orgID) != subs ||
		j.count(t, `SELECT count(*) FROM documents WHERE org_id=$1::uuid`, j.m.orgID) != docs {
		t.Fatal("a refused late tender stored something")
	}
	s := j.check(t, expect{store.TenderClosed, [6]string{store.TendererTendered, store.TendererSent, store.TendererSent, store.TendererOpened, store.TendererSent, store.TendererSent}})
	if s.Tender.Late != 0 || len(s.Receipt) != 1 {
		t.Fatalf("late %d, receipt %+v", s.Tender.Late, s.Receipt)
	}
	p, _ := guestPage(t, j.guests[roleD])
	if p.Quote == nil || p.Quote.TakesTender || !strings.HasPrefix(p.Quote.Closed, "Proposals closed at ") {
		t.Fatalf("D's page after closing, late off %+v", p.Quote)
	}
}

// ---- The leak sweep (suite plan section 5) ----

// sweepSkips are the member GET routes the sweep does not call, each with
// its reason. Every other GET route the server serves is called.
var sweepSkips = map[string]string{
	"GET /events": "the server-sent event stream: it never ends, and carries only change notices (ids), no record",
}

// sweepQueries are the queries a route needs to answer at all; each is
// called once per query.
var sweepQueries = map[string][]string{
	"GET /reports/{r}/export": {"?format=pdf", "?format=docx"},
}

// sweepGuestRoute: routes under /guest are a firm's; they are swept with
// each firm's own cookie (below), never with the PM's session.
func sweepGuestRoute(pattern string) bool {
	return strings.HasPrefix(pattern, "GET /guest")
}

// withQueries is each path with each query its pattern needs.
func withQueries(pattern string, paths []string) []string {
	qs := sweepQueries[pattern]
	if len(qs) == 0 {
		return paths
	}
	var out []string
	for _, p := range paths {
		for _, q := range qs {
			out = append(out, p+q)
		}
	}
	return out
}

// leakSweep calls every GET route a member can reach for the project, with
// the journey's ids, and every chat read area. held: no response may hold a
// lodged figure or a sealed document's bytes or text. Not held: the price
// table must show each standing tender's figures.
func (j *journey) leakSweep(t *testing.T, held bool) {
	t.Helper()
	// The project report rebuilt now, so it reads the tender as it stands.
	j.m.ops(t, j.project, "reports", http.StatusOK, op("reports.update", map[string]any{}))
	if j.monthly == "" {
		var list []store.Report
		j.m.getJSON(t, "/api/projects/"+j.project+"/reports", &list)
		for _, r := range list {
			if r.Kind == "monthly" {
				j.monthly = r.ID
			}
		}
	}
	if !held {
		j.pricesShow(t)
		return
	}
	ids := j.sweepIDs(t)
	calls, skipped, routes, codes := 0, 0, 0, map[int]int{}
	var refused []string
	check := func(what string, code int, body []byte) {
		t.Helper()
		calls++
		codes[code]++
		if code >= 400 && code != http.StatusNotFound && code != http.StatusConflict {
			refused = append(refused, fmt.Sprintf("%s = %d %.80s", what, code, body))
		}
		text := searchable(t, body)
		for _, l := range j.lodged {
			if leak := figureIn([]byte(text), l); leak != "" {
				t.Errorf("%s (%d) holds %s:\n%.400s", what, code, leak, text)
			}
			if strings.Contains(text, l.marker) || len(l.pdf) > 200 && bytes.Contains(body, l.pdf[len(l.pdf)/2:len(l.pdf)/2+64]) {
				t.Errorf("%s (%d) serves %s's sealed document", what, code, l.who)
			}
		}
	}
	var guestRoutes []string
	for _, pattern := range httpapi.RoutePatterns() {
		if !strings.HasPrefix(pattern, "GET ") {
			continue
		}
		if sweepGuestRoute(pattern) {
			guestRoutes = append(guestRoutes, pattern)
			continue
		}
		if sweepSkips[pattern] != "" {
			skipped++
			continue
		}
		routes++
		for _, path := range withQueries(pattern, fillAll(pattern, ids)) {
			resp := j.m.do(t, http.MethodGet, "/api"+path, nil)
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode >= 500 {
				t.Errorf("GET %s = %d %s", path, resp.StatusCode, body)
			}
			check("GET "+path, resp.StatusCode, body)
		}
	}
	for _, area := range j.chatAreas(t) {
		code, text := j.m.text(t, http.MethodGet, "/api/projects/"+j.project+"/chat/read?area="+area, nil)
		check("chat read "+area, code, []byte(text))
	}
	// Every guest route, as each firm that opened its link, with its own
	// cookie and the journey's ids (the lodged tenders' documents among
	// them): no figure and no sealed document, its own included.
	for i, g := range j.guests {
		if g == nil {
			continue
		}
		for _, pattern := range guestRoutes {
			for _, path := range fillAll(pattern, ids) {
				resp := g.send(t, http.MethodGet, "/api"+path, nil, false, nil)
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode >= 500 {
					t.Errorf("firm %s GET %s = %d %s", roleName[i], path, resp.StatusCode, body)
				}
				check(fmt.Sprintf("firm %s GET %s", roleName[i], path), resp.StatusCode, body)
			}
		}
	}
	// The held reads say why, in the held words.
	for _, path := range []string{j.pkgBase() + "/report", j.pkgBase() + "/prices/export", j.base() + "/record"} {
		if code, words := j.m.text(t, http.MethodGet, path, nil); code != http.StatusConflict || !strings.Contains(words, "held until closing") {
			t.Errorf("%s while held = %d %q", path, code, words)
		}
	}
	for _, l := range j.lodged {
		if code, _ := j.m.text(t, http.MethodGet, "/api/documents/"+l.doc+"/file", nil); code != http.StatusConflict {
			t.Errorf("%s's document while sealed = %d", l.who, code)
		}
	}
	t.Logf("leak sweep: %d member GET routes and %d guest GET routes swept (%d skipped: %v), %d calls over %d lodged tenders; statuses %v; refused: %s",
		routes, len(guestRoutes), skipped, sweepSkips, calls, len(j.lodged), codes, strings.Join(refused, "; "))
}

// pricesShow: after closing every standing tender's line prices are on the
// price table, and the superseded one is not compared.
func (j *journey) pricesShow(t *testing.T) {
	t.Helper()
	code, text := j.m.text(t, http.MethodGet, j.pkgBase()+"/prices", nil)
	if code != http.StatusOK {
		t.Fatalf("prices = %d %s", code, text)
	}
	var table priceTableBody
	if err := json.Unmarshal([]byte(text), &table); err != nil {
		t.Fatal(err)
	}
	cols := map[string]int{}
	for i, c := range table.Columns {
		cols[c.Submission.ID] = i
	}
	for _, l := range j.lodged {
		i, ok := cols[l.sub]
		if j.submissionStatus(t, l.sub) == store.SubmissionSuperseded {
			if ok {
				t.Errorf("%s, superseded, is a column", l.who)
			}
			continue
		}
		if !ok {
			t.Errorf("%s has no column", l.who)
			continue
		}
		c := table.Columns[i]
		for k, cents := range l.lines {
			cell, ok := c.Cells[j.keys[k]]
			if !ok || cell.Amount == nil || centsOf(*cell.Amount) != cents {
				t.Errorf("%s's %s reads %+v, want %s", l.who, j.items[k], cell, centsText(cents))
			}
		}
		if figureIn([]byte(text), l) == "" {
			t.Errorf("%s's figures are not on the price table", l.who)
		}
	}
	// Each lodged document opens, now the tender has closed.
	for _, l := range j.lodged {
		if code, _ := j.m.text(t, http.MethodGet, "/api/documents/"+l.doc+"/file", nil); code != http.StatusOK {
			t.Errorf("%s's document after closing = %d", l.who, code)
		}
	}
	// The comparison report and the export open too.
	for _, path := range []string{j.pkgBase() + "/report", j.pkgBase() + "/prices/export"} {
		if code, words := j.m.text(t, http.MethodGet, path, nil); code != http.StatusOK {
			t.Errorf("%s after closing = %d %.200s", path, code, words)
		}
	}
}

// sweepIDs are the journey's ids by route placeholder.
func (j *journey) sweepIDs(t *testing.T) map[string][]string {
	t.Helper()
	ids := map[string][]string{"id": {j.project}, "pkg": {j.pkg}, "r": {j.rft}, "version": {j.rftIssue}, "firm": j.firms, "n": {"1", "2", "3"}}
	if j.monthly != "" {
		ids["r"] = append(ids["r"], j.monthly)
	}
	s := j.sheet(t)
	for _, a := range s.Addenda {
		ids["r"], ids["version"], ids["rep"] = append(ids["r"], a.ReportID), append(ids["version"], a.VersionID), append(ids["rep"], a.ReportID)
	}
	docs := append([]string{}, j.docs...)
	for _, l := range j.lodged {
		ids["sub"] = append(ids["sub"], l.sub)
		docs = append(docs, l.doc)
	}
	ids["doc"] = docs
	rows, err := j.conn.Query(context.Background(), `SELECT id::text FROM mail_messages WHERE org_id=$1::uuid AND project_id=$2::uuid ORDER BY number`, j.m.orgID, j.project)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids["message"] = append(ids["message"], id)
	}
	rows.Close()
	return ids
}

// fillAll is every path of a pattern with the journey's ids put in; a
// route under /documents/ takes a document id for {id}, and a placeholder
// with no journey id takes one that names nothing.
func fillAll(pattern string, ids map[string][]string) []string {
	_, path, _ := strings.Cut(pattern, " ")
	local := ids
	if strings.HasPrefix(path, "/documents/") {
		local = map[string][]string{}
		for k, v := range ids {
			local[k] = v
		}
		local["id"] = ids["doc"]
	}
	out := []string{path}
	for {
		open := strings.Index(out[0], "{")
		if open < 0 {
			return out
		}
		var next []string
		for _, p := range out {
			open := strings.Index(p, "{")
			end := strings.Index(p[open:], "}") + open
			values := local[p[open+1:end]]
			if len(values) == 0 {
				values = []string{"00000000-0000-4000-8000-000000000001"}
			}
			for _, v := range values {
				next = append(next, p[:open]+v+p[end+1:])
			}
		}
		out = next
	}
}

// chatAreas are the areas chat's read tool takes, as the read route lists
// them when given one it does not know, so a new area is swept too; with
// the tender and one message read by part.
func (j *journey) chatAreas(t *testing.T) []string {
	t.Helper()
	code, words := j.m.text(t, http.MethodGet, "/api/projects/"+j.project+"/chat/read?area=none-such", nil)
	_, list, ok := strings.Cut(words, "area is ")
	if code != http.StatusUnprocessableEntity || !ok {
		t.Fatalf("chat read areas = %d %q", code, words)
	}
	list = strings.NewReplacer(" or ", ", ", "\n", "").Replace(list)
	var out []string
	for _, a := range strings.Split(list, ",") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	if len(out) < 10 {
		t.Fatalf("chat read areas %v", out)
	}
	out = append(out, "tender&part="+j.pkg, "procurement&part="+j.pkg)
	for _, id := range j.sweepIDs(t)["message"] {
		out = append(out, "mail&part="+id)
	}
	return out
}

// ---- Finding a figure in a response ----

var (
	uuidish = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}|[0-9a-fA-F]{16,}`)
	stamp   = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:?\d\d)?`)
)

// searchable is a response as text a figure could be found in: a PDF's
// extracted text, a workbook's or archive's entries, anything else as it
// came; ids, hashes and timestamps taken out so their digits cannot pass
// for a figure.
func searchable(t *testing.T, body []byte) string {
	t.Helper()
	text := string(body)
	switch {
	case bytes.HasPrefix(body, []byte("%PDF")):
		if out, err := identity.Extract(context.Background(), "pdf", bytes.NewReader(body), int64(len(body)), identity.DefaultLimits()); err == nil {
			var b strings.Builder
			for _, r := range out.Runs {
				b.WriteString(r.Text + "\n")
			}
			text += "\n" + b.String()
		}
	case bytes.HasPrefix(body, []byte("PK\x03\x04")):
		if zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body))); err == nil {
			var b strings.Builder
			for _, f := range zr.File {
				b.WriteString(f.Name + "\n")
				if rc, err := f.Open(); err == nil {
					raw, _ := io.ReadAll(io.LimitReader(rc, 20<<20))
					rc.Close()
					b.WriteString(searchable(t, raw) + "\n")
				}
			}
			text = b.String()
		}
	}
	return stamp.ReplaceAllString(uuidish.ReplaceAllString(text, " "), " ")
}

// figureIn names the first of a tender's figures (its line prices and its
// total) found in text in any common form: 41873, 41,873, 41873.00,
// $41,873.00, 4187300 (cents), or 29347.45 for a figure with cents.
func figureIn(text []byte, l lodged) string {
	for _, c := range append(append([]int64{}, l.lines...), l.total()) {
		for _, tok := range figureTokens(c) {
			if numberAt(string(text), tok) {
				return fmt.Sprintf("%s's figure %s (as %q)", l.who, centsText(c), tok)
			}
		}
	}
	return ""
}

func figureTokens(c int64) []string {
	dollars, rest := c/100, c%100
	plain, grouped := strconv.FormatInt(dollars, 10), groupThousands(dollars)
	if rest == 0 {
		return []string{plain, grouped, strconv.FormatInt(c, 10)}
	}
	cents := fmt.Sprintf(".%02d", rest)
	return []string{plain + cents, grouped + cents, strconv.FormatInt(c, 10)}
}

// numberAt says whether tok stands in text as a number of its own: no digit
// or thousands comma joined to either side (a decimal point after is fine).
func numberAt(text, tok string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], tok)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(tok)
		before := i == 0 || !isDigitOrComma(text[i-1]) && !(text[i-1] == '.' && i > 1 && text[i-2] >= '0' && text[i-2] <= '9')
		after := end == len(text) || !isDigitOrComma(text[end]) && !(text[end] == '.' && end+1 < len(text) && text[end+1] >= '0' && text[end+1] <= '9' && strings.Contains(tok, "."))
		if before && after {
			return true
		}
		from = i + 1
	}
}

func isDigitOrComma(b byte) bool { return b >= '0' && b <= '9' || b == ',' }

func groupThousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func centsText(c int64) string { return fmt.Sprintf("%s.%02d", groupThousands(c/100), c%100) }

func centsOf(s string) int64 {
	c, ok, err := invoices.ParseCents(s)
	if err != nil || !ok {
		return -1
	}
	return c
}

// The sweep's finder finds a figure in each common form and not inside
// another number, an id or a timestamp; so a clean sweep means no figure.
func TestJourneyFigureFinder(t *testing.T) {
	l := lodged{who: "X", lines: []int64{4187300, 2934745}}
	for _, text := range []string{`{"amount":"41873.00"}`, "$41,873", "41,873.00 ex GST", `"cents":4187300}`, "a total of 71,220.45", "29347.45", `"base_total":"71220.45"`} {
		if figureIn([]byte(searchable(t, []byte(text))), l) == "" {
			t.Errorf("not found in %q", text)
		}
	}
	for _, text := range []string{"141873", "1,41,873", "29347.456", "id 9c41873a-0000-4000-8000-000000000001", "2026-11-28T10:41:87.4187300+11:00", "418730"} {
		if got := figureIn([]byte(searchable(t, []byte(text))), l); got != "" {
			t.Errorf("found %s in %q", got, text)
		}
	}
}
