package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"sitewise/internal/costs"
	"sitewise/internal/llm"
	"sitewise/internal/store"
)

// Tender management, slice 5 (docs/plans/2026-11-26-tender-management.md):
// a clarification goes to one firm on its thread; close-out letters go the
// award letter first, each To one firm, an unsuccessful notice naming no
// other firm and no price, never twice, and stay sent after an Undo of the
// award; silent and declined firms get nothing; the tender record is
// refused while held and prints each section's facts in Sydney time; the
// link page after award shows only that the tender is decided. Every firm
// and figure is invented.

// awardTo awards the package to a tender as the award tests store one: a
// cost line with its commitment, the award and its source row. The tender
// must be closed: an award is refused while figures are held.
func (f *tenderFixture) awardTo(t *testing.T, sub, amount string) string {
	t.Helper()
	ctx := context.Background()
	s := f.a.store
	prep := f.m.do(t, http.MethodPost, "/api/projects/"+f.project+"/cost-plan/prepare", []byte(`{}`))
	prep.Body.Close()
	plan, err := s.ReadCostPlan(ctx, f.m.orgID, f.project, "")
	if err != nil {
		t.Fatal(err)
	}
	before := map[string]bool{}
	for _, it := range plan.Items {
		before[it.ID] = true
	}
	plan, err = s.CreateCostItem(ctx, f.m.orgID, f.project, f.user, store.CostItemInput{CostWrite: store.CostWrite{PlanVersionID: plan.ID, Version: plan.Version},
		Content: costs.Content{Label: "Planning fee " + sub[:6], LineKind: "fee", PackageID: f.pkg, Posting: true, Origin: "user", Meaning: "allowance"}})
	if err != nil {
		t.Fatal(err)
	}
	var line string
	for _, it := range plan.Items {
		if !before[it.ID] {
			line = it.ID
		}
	}
	money := costs.Money(amount)
	if _, err = s.PutCostValue(ctx, f.m.orgID, f.project, line, f.user, "commitment", store.CostValueInput{PlanVersionID: plan.ID, PlanVersion: plan.Version,
		Value: costs.Value{ValueState: "known", Amount: &money, Origin: "user", Meaning: "allowance"}}); err != nil {
		t.Fatal(err)
	}
	award := newUUID(t)
	if _, err := f.conn.Exec(ctx, `INSERT INTO awards(org_id,id,project_id,package_id,submission_id,parent_item_id,parent_created,created_by) VALUES($1,$2,$3,$4,$5,$6,false,$7)`,
		f.m.orgID, award, f.project, f.pkg, sub, line, f.user); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `INSERT INTO cost_line_sources(org_id,id,project_id,award_id,cost_item_id,item_key,label,ordinal) VALUES($1,$2,$3,$4,$5,$6,'',0)`,
		f.m.orgID, newUUID(t), f.project, award, line, "line:"+line[:8]); err != nil {
		t.Fatal(err)
	}
	return award
}

func (f *tenderFixture) undoAward(t *testing.T, award string) {
	t.Helper()
	if _, err := f.conn.Exec(context.Background(), `UPDATE awards SET undone_at=now() WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, award); err != nil {
		t.Fatal(err)
	}
}

func (f *tenderFixture) closeOut(t *testing.T, letters []map[string]string) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"letters": letters})
	resp := f.m.do(t, http.MethodPost, f.base()+"/close-out", raw)
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(text)
}

// defaultLetters are the sheet's unsent letters in Go's wording.
func defaultLetters(s store.TenderSheet) []map[string]string {
	var out []map[string]string
	for _, l := range s.CloseOut.Letters {
		if l.Sent == nil {
			out = append(out, map[string]string{"firm_id": l.FirmID, "body": l.Body})
		}
	}
	return out
}

type sentRow struct {
	firm, to, cc, subject, body, inReplyTo string
	number                                 int
}

// outSince are the messages numbered after n, in number order.
func (f *tenderFixture) outSince(t *testing.T, n int) []sentRow {
	t.Helper()
	rows, err := f.conn.Query(context.Background(), `SELECT COALESCE(firm_id::text,''), to_addrs, cc_addrs, subject, body, in_reply_to, number FROM mail_messages
WHERE org_id=$1::uuid AND project_id=$2::uuid AND number > $3 ORDER BY number`, f.m.orgID, f.project, n)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []sentRow
	for rows.Next() {
		var r sentRow
		if err := rows.Scan(&r.firm, &r.to, &r.cc, &r.subject, &r.body, &r.inReplyTo, &r.number); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func (f *tenderFixture) clarify(t *testing.T, firm string, to, cc []string) (int, store.MailMessage, string) {
	t.Helper()
	return f.send(t, map[string]any{"to": to, "cc": cc, "subject": "Clarification: planner tender", "note": "Please confirm your fee includes the heritage report.",
		"package_id": f.pkg, "firm_id": firm})
}

func TestClarificationGoesToOneFirmOnItsThread(t *testing.T) {
	ctx := context.Background()
	f := releasedTender(t, 3)
	f.lodge(t, f.firms[0])
	// Held until closing: no clarification of a sealed tender.
	if code, _, text := f.clarify(t, f.firms[0], []string{f.emails[0]}, nil); code != http.StatusConflict || !strings.Contains(text, "after closing") {
		t.Fatalf("held clarification = %d %s", code, text)
	}
	f.setClosing(t, time.Now().Add(-time.Minute))
	before := f.count(t, `SELECT count(*) FROM mail_messages WHERE org_id=$1::uuid`, f.m.orgID)
	// A second address, another firm copied in, a firm that did not tender,
	// a firm not on the package and another org's firm: nothing goes.
	for name, c := range map[string]struct {
		firm   string
		to, cc []string
		code   int
	}{
		"two addresses":   {f.firms[0], []string{f.emails[0], "someone@else.example"}, nil, http.StatusBadRequest},
		"another To":      {f.firms[0], []string{f.emails[1]}, nil, http.StatusBadRequest},
		"another firm cc": {f.firms[0], []string{f.emails[0]}, []string{f.emails[1]}, http.StatusBadRequest},
		"no tender":       {f.firms[1], []string{f.emails[1]}, nil, http.StatusConflict},
		"not on package":  {newUUID(t), []string{f.emails[0]}, nil, http.StatusConflict},
	} {
		if code, _, text := f.clarify(t, c.firm, c.to, c.cc); code != c.code {
			t.Fatalf("%s: %d %s", name, code, text)
		}
	}
	other := f.a.member(t, newUUID(t))
	var foreign string
	if err := f.conn.QueryRow(ctx, `INSERT INTO firms (org_id,id,name,name_key,status,email) VALUES ($1::uuid,gen_random_uuid(),'Elsewhere Planning','elsewhere planning','draft',$2) RETURNING id::text`, other.orgID, f.emails[0]).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if code, _, text := f.clarify(t, foreign, []string{f.emails[0]}, nil); code != http.StatusConflict {
		t.Fatalf("another org's firm: %d %s", code, text)
	}
	// Another org's member cannot reach this package at all.
	raw, _ := json.Marshal(map[string]any{"to": []string{f.emails[0]}, "subject": "x", "package_id": f.pkg, "firm_id": f.firms[0]})
	if code := other.status(t, http.MethodPost, "/api/projects/"+f.project+"/transmittals", raw); code < 400 {
		t.Fatalf("another org's clarification = %d", code)
	}
	if n := f.count(t, `SELECT count(*) FROM mail_messages WHERE org_id=$1::uuid`, f.m.orgID); n != before {
		t.Fatalf("a refused clarification queued %d messages", n-before)
	}
	// The one that goes: To the firm alone, Cc the PM, on its package and
	// firm, threaded on its Release message.
	code, m, text := f.clarify(t, f.firms[0], []string{f.emails[0]}, nil)
	if code != http.StatusAccepted || m.Number == nil {
		t.Fatalf("clarification = %d %s", code, text)
	}
	rows := f.outSince(t, *m.Number-1)
	if len(rows) != 1 || rows[0].firm != f.firms[0] || rows[0].to != f.emails[0] || !strings.EqualFold(rows[0].cc, f.email) || rows[0].inReplyTo == "" {
		t.Fatalf("clarification row %+v", rows)
	}
	var pkg, thread, releaseThread string
	if err := f.conn.QueryRow(ctx, `SELECT package_id::text, thread_id::text FROM mail_messages WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, m.ID).Scan(&pkg, &thread); err != nil || pkg != f.pkg {
		t.Fatalf("package %s: %v", pkg, err)
	}
	s := f.sheet(t)
	for _, tt := range s.Tenderers {
		if tt.FirmID == f.firms[0] {
			if err := f.conn.QueryRow(ctx, `SELECT thread_id::text FROM mail_messages WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, tt.MessageID).Scan(&releaseThread); err != nil {
				t.Fatal(err)
			}
		}
	}
	if thread != releaseThread {
		t.Fatalf("thread %s, the firm's Release thread %s", thread, releaseThread)
	}
	if len(s.Clarifications) != 1 || s.Clarifications[0].FirmID != f.firms[0] {
		t.Fatalf("clarifications %+v", s.Clarifications)
	}
	want := fmt.Sprintf("Clarification sent to %s, %s", f.names[0], store.TransmittalNumber(*m.Number))
	if !historyHas(s, want) {
		t.Fatalf("history lacks %q: %+v", want, s.History)
	}
	// Chat's read says so.
	_, read := f.m.text(t, http.MethodGet, "/api/projects/"+f.project+"/chat/read?area=tender&part="+f.pkg, nil)
	if !strings.Contains(read, "Clarifications sent") || !strings.Contains(read, f.names[0]) {
		t.Fatalf("chat read %s", read)
	}
}

// lodgeFile lodges firm i's tender by link with a filed document, as the
// receipt record reads one.
func (f *tenderFixture) lodgeFile(t *testing.T, i int) string {
	t.Helper()
	doc := f.doc(t, f.m, f.project, fmt.Sprintf("Tender %c.pdf", 'A'+i), "", "", []byte(fmt.Sprintf("%%PDF tender %d %s", i, f.pkg)))
	sub := newUUID(t)
	if _, err := f.conn.Exec(context.Background(), `INSERT INTO submissions (org_id,id,project_id,package_id,firm_id,filename,status,received_on,lodged_at,document_id)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,'received',current_date,now(),$7::uuid)`, f.m.orgID, sub, f.project, f.pkg, f.firms[i], fmt.Sprintf("Tender %c.pdf", 'A'+i), doc); err != nil {
		t.Fatal(err)
	}
	return sub
}

func historyHas(s store.TenderSheet, words string) bool {
	for _, h := range s.History {
		if strings.Contains(h.Words, words) {
			return true
		}
	}
	return false
}

func TestCloseOutLettersAwardFirstOnceEach(t *testing.T) {
	f := releasedTender(t, 4)
	// Firm C declines; firm D stays silent; A and B tender.
	f.m.call(t, http.MethodPatch, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations/"+f.firms[2], []byte(`{"declined":true,"reason":"Fully booked"}`), http.StatusOK, nil)
	subA, subB := f.lodge(t, f.firms[0]), f.lodge(t, f.firms[1])
	if code, text := f.closeOut(t, []map[string]string{{"firm_id": f.firms[0], "body": "x"}}); code != http.StatusConflict {
		t.Fatalf("close-out before award = %d %s", code, text)
	}
	f.setClosing(t, time.Now().Add(-time.Minute))
	award := f.awardTo(t, subA, "100000.00")
	s := f.sheet(t)
	co := s.CloseOut
	if co == nil || len(co.Letters) != 2 || co.Letters[0].Kind != store.LetterAward || co.Letters[0].FirmID != f.firms[0] ||
		co.Letters[1].Kind != store.LetterUnsuccessful || co.Letters[1].FirmID != f.firms[1] || co.Unsent != 2 || s.Tender.LettersUnsent != 2 {
		t.Fatalf("close-out %+v", co)
	}
	if strings.Join(co.NoLetter, ",") != f.names[2]+","+f.names[3] {
		t.Fatalf("no letter %v", co.NoLetter)
	}
	// The declined firm reads Declined and the silent one Did not tender.
	if st := s.Tenderers; st[2].Status != store.TendererDeclined || st[3].Status != store.TendererNoTender || st[3].Words != "Did not tender" || st[1].Status != store.TendererUnsuccessful {
		t.Fatalf("statuses after award %+v", st)
	}
	// Go's notice names no other firm and no price.
	if b := co.Letters[1].Body; strings.Contains(b, f.names[0]) || strings.Contains(b, "$") || !strings.Contains(b, "not successful") {
		t.Fatalf("notice wording %q", b)
	}
	last := f.count(t, `SELECT COALESCE(max(number),0) FROM mail_messages WHERE org_id=$1::uuid AND project_id=$2::uuid`, f.m.orgID, f.project)
	// Edited to name the winner, or to give a price, or not covering every
	// letter: refused, nothing queued.
	letters := defaultLetters(s)
	naming := []map[string]string{letters[0], {"firm_id": f.firms[1], "body": "Sorry, " + f.names[0] + " won."}}
	pricing := []map[string]string{letters[0], {"firm_id": f.firms[1], "body": "The winning tender was 98,500."}}
	for name, body := range map[string][]map[string]string{"names the winner": naming, "states a price": pricing, "one letter only": letters[:1]} {
		if code, text := f.closeOut(t, body); code != http.StatusUnprocessableEntity && code != http.StatusConflict {
			t.Fatalf("%s = %d %s", name, code, text)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM tender_letters WHERE org_id=$1::uuid`, f.m.orgID); n != 0 || len(f.outSince(t, last)) != 0 {
		t.Fatalf("a refused close-out left %d letters", n)
	}
	if code, text := f.closeOut(t, letters); code != http.StatusAccepted {
		t.Fatalf("close-out = %d %s", code, text)
	}
	out := f.outSince(t, last)
	if len(out) != 2 || out[0].firm != f.firms[0] || out[1].firm != f.firms[1] || out[0].number >= out[1].number {
		t.Fatalf("queued %+v", out)
	}
	for i, r := range out {
		own := f.emails[map[int]int{0: 0, 1: 1}[i]]
		if r.to != own || !strings.EqualFold(r.cc, f.email) {
			t.Fatalf("letter %d to %q cc %q", i, r.to, r.cc)
		}
		for j, e := range f.emails {
			if e != own && strings.Contains(r.to+r.cc+r.body, e) {
				t.Fatalf("letter %d names firm %d's address", i, j)
			}
		}
	}
	if strings.Contains(out[1].body, f.names[0]) || strings.Contains(out[1].body, "$") {
		t.Fatalf("the notice names the winner or a price: %s", out[1].body)
	}
	if !strings.Contains(out[0].body, "accepted") || out[0].inReplyTo == "" {
		t.Fatalf("award letter %+v", out[0])
	}
	s = f.sheet(t)
	if s.CloseOut.Unsent != 0 || s.Tender.LettersUnsent != 0 || s.CloseOut.Letters[0].Sent == nil || !historyHas(s, "Award letter sent to "+f.names[0]) || !historyHas(s, "Unsuccessful notice sent to "+f.names[1]) {
		t.Fatalf("after send %+v", s.CloseOut)
	}
	// Never twice.
	if code, text := f.closeOut(t, letters); code != http.StatusConflict {
		t.Fatalf("second close-out = %d %s", code, text)
	}
	// Undo of the award: the letters stay sent, and the sheet says so.
	f.undoAward(t, award)
	s = f.sheet(t)
	if s.Tender.Status != store.TenderClosed || s.CloseOut == nil || len(s.CloseOut.Earlier) != 2 || !historyHas(s, "stays sent") {
		t.Fatalf("after undo %+v %+v", s.Tender, s.CloseOut)
	}
	if n := f.count(t, `SELECT count(*) FROM tender_letters WHERE org_id=$1::uuid`, f.m.orgID); n != 2 {
		t.Fatalf("%d letters after undo", n)
	}
	// Awarded again, to B: no second award letter, and B's notice stands.
	f.awardTo(t, subB, "90000.00")
	s = f.sheet(t)
	if co := s.CloseOut; co.Unsent != 0 || co.AwardLetterGone == nil || co.AwardLetterGone.FirmID != f.firms[0] {
		t.Fatalf("re-award %+v", co)
	}
	// B's row is its award letter, and says the notice went instead.
	if l := s.CloseOut.Letters[0]; l.FirmID != f.firms[1] || l.Kind != store.LetterAward || !l.Other || !strings.HasPrefix(l.Words, "Unsuccessful notice sent earlier (TR-") || !strings.HasSuffix(l.Words, "write through Send.") {
		t.Fatalf("re-awarded firm's row %+v", l)
	}
	if code, text := f.closeOut(t, []map[string]string{{"firm_id": f.firms[1], "body": "Your tender is accepted."}}); code != http.StatusConflict {
		t.Fatalf("second award letter = %d %s", code, text)
	}
	if n := f.count(t, `SELECT count(*) FROM tender_letters WHERE org_id=$1::uuid AND kind='award'`, f.m.orgID); n != 1 {
		t.Fatalf("%d award letters", n)
	}
}

// The link page after award says the tender is decided and nothing else:
// no figure, no other firm, and no letter.
func TestLinkPageAfterAwardIsDecided(t *testing.T) {
	f := releasedTender(t, 2)
	sub := f.lodge(t, f.firms[1])
	g := f.firmGuest(t, 0)
	f.setClosing(t, time.Now().Add(-time.Minute))
	f.awardTo(t, sub, "123456.00")
	s := f.sheet(t)
	if code, text := f.closeOut(t, defaultLetters(s)); code != http.StatusAccepted {
		t.Fatalf("close-out = %d %s", code, text)
	}
	page, raw := guestPage(t, g)
	if page.Quote == nil || page.Quote.Closed != "This request for proposal has been decided." || page.Quote.State != "awarded" {
		t.Fatalf("page quote %+v", page.Quote)
	}
	for _, bad := range []string{f.names[1], "123,456", "123456", "$", "accepted", "not successful"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("the page shows %q: %s", bad, raw)
		}
	}
}

func TestTenderRecord(t *testing.T) {
	f := releasedTender(t, 3)
	f.m.call(t, http.MethodPatch, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations/"+f.firms[2], []byte(`{"declined":true,"reason":"Fully booked"}`), http.StatusOK, nil)
	g := f.firmGuest(t, 0)
	if code, text := ask(t, g, "Is the heritage report in the brief?"); code != http.StatusCreated {
		t.Fatalf("ask = %d %s", code, text)
	}
	d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Is scaffold by others?", "answer": "No."}}, "closes_on": "2099-12-18", "closes_time": "17:00"}, http.StatusOK)
	if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
	subA := f.lodgeFile(t, 0)
	f.lodgeFile(t, 1)
	record := f.base() + "/record"
	// Held: refused with the held words.
	if code, text := f.m.text(t, http.MethodGet, record, nil); code != http.StatusConflict || !strings.Contains(text, "held until closing") {
		t.Fatalf("held record = %d %s", code, text)
	}
	f.setClosing(t, time.Now().Add(-time.Minute))
	if code, _, text := f.clarify(t, f.firms[1], []string{f.emails[1]}, nil); code != http.StatusAccepted {
		t.Fatalf("clarification = %d %s", code, text)
	}
	f.awardTo(t, subA, "100000.00")
	if code, text := f.closeOut(t, defaultLetters(f.sheet(t))); code != http.StatusAccepted {
		t.Fatalf("close-out = %d %s", code, text)
	}
	resp := f.m.do(t, http.MethodGet, record, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/pdf" || !strings.Contains(resp.Header.Get("Content-Disposition"), "Tender record") || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("record = %d %s %.200s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	if pdf := pdfText(t, body); !strings.Contains(pdf, "Tender record") || !strings.Contains(pdf, "Lodgements") {
		t.Fatalf("the PDF reads %s", pdf)
	}
	// The record's words, cell by cell, as the PDF prints them.
	snap, err := f.a.store.TenderRecord(context.Background(), f.m.orgID, f.project, f.pkg, time.Now())
	if err != nil {
		t.Fatal(err)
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
	s := f.sheet(t)
	for _, want := range []string{
		"Lodgements", "Town planner RFP, issue 1", "Set at Release", "Extended by Addendum 1", "11 Dec 2099, 5:00 pm AEDT", "18 Dec 2099, 5:00 pm AEDT",
		f.emails[0], store.TransmittalNumber(s.Tenderers[0].Transmittal), "Declined", "Fully booked",
		"Addendum", "1 answer", "TQ-1", "Is the heritage report in the brief?", f.names[0], "asked on its link",
		"On time", "Figures were held until closing", "Awarded to " + f.names[0], "Contract sum $100,000.00",
		"Clarification", "Award letter", "Unsuccessful notice", "Sydney time",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("the record lacks %q:\n%s", want, text)
		}
	}
	// Another org reads nothing.
	other := f.a.member(t, newUUID(t))
	if code := other.status(t, http.MethodGet, "/api/projects/"+f.project+"/packages/"+f.pkg+"/tender/record", nil); code != http.StatusNotFound {
		t.Fatalf("another org's record = %d", code)
	}
}

// Chat opens Close-out letters and Send for a clarification, filled in; it
// never sends, so no message is queued by the turn.
func TestChatOpensCloseOutAndClarificationNeverSends(t *testing.T) {
	var pkg, firm string
	dialog := "closeout"
	model := &scriptModel{script: func(n int, conv llm.Conversation) llm.Turn {
		if !strings.Contains(lastUser(conv), "tool_result") {
			in := fmt.Sprintf(`{"do":"open","dialog":%q,"fields":{"package":%q,"firm":%q},"final":true}`, dialog, pkg, firm)
			return llm.Turn{Calls: []llm.ToolCall{{ID: "call-" + dialog, Name: "view", Input: []byte(in)}}, StopReason: "tool_use"}
		}
		return llm.Turn{Text: "That cannot be opened."}
	}}
	f := newTenderFixture(t, 2, withChat(t, model))
	f.m.modelSwitch(t, true, http.StatusOK)
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00", "accept_late": true}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	pkg, firm = f.pkg, f.names[0]
	sub := f.lodge(t, f.firms[0])
	f.lodge(t, f.firms[1])
	view := func(events []chatEvent) *chatEvent {
		for i := range events {
			if events[i].Type == "view" {
				return &events[i]
			}
			if events[i].Card != nil {
				t.Fatalf("opening a dialog made a %s card", events[i].Type)
			}
		}
		return nil
	}
	// Before award: Close-out letters are refused; held: no clarification.
	if v := view(f.m.chat(t, f.project, "", "Send the close-out letters")); v != nil {
		t.Fatalf("close-out opened before award: %+v", v.View)
	}
	dialog = "clarification"
	if v := view(f.m.chat(t, f.project, "", "Ask Firm A to clarify")); v != nil {
		t.Fatalf("clarification opened while held: %+v", v.View)
	}
	// Out to tender, Add addendum opens filled in; the PM presses Issue.
	dialog = "addendum"
	if v := view(f.m.chat(t, f.project, "", "Open the addendum")); v == nil || v.View.Dialog != "addendum" || v.View.Fields["package"] != f.pkg || !strings.Contains(v.View.Line, "Press Issue there") {
		t.Fatalf("addendum view %+v", v)
	}
	dialog = "clarification"
	f.setClosing(t, time.Now().Add(-time.Minute))
	before := f.count(t, `SELECT count(*) FROM mail_messages WHERE org_id=$1::uuid`, f.m.orgID)
	v := view(f.m.chat(t, f.project, "", "Ask Firm A to clarify"))
	if v == nil || v.View.Dialog != "clarification" || v.View.Fields["firm"] != f.firms[0] || v.View.Fields["package"] != f.pkg || !strings.Contains(v.View.Line, "press Send") {
		t.Fatalf("clarification view %+v", v)
	}
	f.awardTo(t, sub, "1000.00")
	dialog = "closeout"
	v = view(f.m.chat(t, f.project, "", "Send the close-out letters"))
	if v == nil || v.View.Dialog != "closeout" || v.View.Fields["package"] != f.pkg || !strings.Contains(v.View.Line, "Press Send there") {
		t.Fatalf("close-out view %+v", v)
	}
	if n := f.count(t, `SELECT count(*) FROM mail_messages WHERE org_id=$1::uuid`, f.m.orgID); n != before {
		t.Fatalf("chat queued %d messages", n-before)
	}
	// With no package named, the read is refused in words, not failed.
	if code, words := f.m.text(t, http.MethodGet, "/api/projects/"+f.project+"/chat/read?area=tender", nil); code != http.StatusBadRequest || !strings.Contains(words, "Name the package") {
		t.Fatalf("tender read with no package = %d %s", code, words)
	}
	_, read := f.m.text(t, http.MethodGet, "/api/projects/"+f.project+"/chat/read?area=tender&part="+f.pkg, nil)
	if !strings.Contains(read, "Close-out letters") || !strings.Contains(read, "award letter | "+f.names[0]+" | not sent") {
		t.Fatalf("chat read %s", read)
	}
}
