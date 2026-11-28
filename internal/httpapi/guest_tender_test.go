package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	psample "sitewise/internal/proposals/sample"
	"sitewise/internal/store"
)

// The late switch (decision D1), either side of closing: off, the link
// refuses a tender after closing with the closing in words; on, it takes
// it. Late is judged on lodgement through the link only: the PM's own drop
// of an emailed quote is never marked late.
func TestGuestLateTenders(t *testing.T) {
	ctx := context.Background()
	f := newGuestFixture(t)
	_, token := f.share(t, map[string]any{"kind": "package", "package_id": f.pkg, "firm_id": f.firmA, "shared_with": "acme@example.test"})
	acme := f.guest(t, token)
	set := func(closes string, late bool) {
		t.Helper()
		if _, err := f.conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,accept_late) VALUES ($1::uuid,$2::uuid,$3::uuid,now()+$4::interval,now()-interval '20 days',$5)
ON CONFLICT (org_id,package_id) DO UPDATE SET closes_at=EXCLUDED.closes_at, accept_late=EXCLUDED.accept_late`, f.m.orgID, f.project, f.pkg, closes, late); err != nil {
			t.Fatal(err)
		}
	}
	quote := func(firm string, cents int64) []byte {
		return psample.PDF(psample.Proposal{Firm: firm, Lines: []psample.Line{{Label: "Fee", Cents: cents}}})
	}
	// Off, before closing: taken.
	set("2 days", false)
	before := time.Now().Add(-time.Second)
	code, body := acme.raw(t, http.MethodPost, "/api/guest/quote?name=early.pdf", quote("Acme Planning", 101), true)
	if code != http.StatusCreated {
		t.Fatalf("on time, late off = %d %s", code, body)
	}
	// The receipt carries the server's time, for the page's minute; the
	// page's list of received tenders carries it too.
	var got store.GuestQuote
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.ReceivedAt.Before(before) || time.Since(got.ReceivedAt) > time.Minute {
		t.Fatalf("receipt %s", body)
	}
	var early store.GuestPageView
	_, raw := acme.raw(t, http.MethodGet, "/api/guest", nil, false)
	if err := json.Unmarshal([]byte(raw), &early); err != nil || early.Quote == nil || len(early.Quote.Received) != 1 || early.Quote.Received[0].ReceivedAt.Before(before) {
		t.Fatalf("page receipt %s", raw)
	}
	// Off, after closing: refused in words, before a byte lands.
	set("-1 hour", false)
	files := f.count(t, `SELECT count(*) FROM files WHERE org_id=$1::uuid`, f.m.orgID)
	code, body = acme.raw(t, http.MethodPost, "/api/guest/quote?name=late.pdf", quote("Acme Planning", 102), true)
	if code != http.StatusConflict || !strings.HasPrefix(body, "Proposals closed at ") || !strings.Contains(body, " pm on ") && !strings.Contains(body, " am on ") {
		t.Fatalf("late, late off = %d %s", code, body)
	}
	if f.count(t, `SELECT count(*) FROM files WHERE org_id=$1::uuid`, f.m.orgID) != files {
		t.Fatal("a refused late tender stored a file")
	}
	var page store.GuestPageView
	_, raw = acme.raw(t, http.MethodGet, "/api/guest", nil, false)
	if err := json.Unmarshal([]byte(raw), &page); err != nil || page.Quote == nil || !strings.HasPrefix(page.Quote.Closed, "Proposals closed at ") || page.Quote.OutToTender ||
		page.Quote.State != "closed" || page.Quote.TakesTender {
		t.Fatalf("page after closing, late off: %s", raw)
	}
	// On, after closing: taken, and marked Late on the sheet. Firm B's quote
	// was the PM's own drop: it stays Tendered, though it came in after the
	// closing in the record.
	set("-1 hour", true)
	if code, body := acme.raw(t, http.MethodPost, "/api/guest/quote?name=late.pdf", quote("Acme Planning", 103), true); code != http.StatusCreated {
		t.Fatalf("late, late on = %d %s", code, body)
	}
	if _, err := f.conn.Exec(ctx, `UPDATE package_tenders SET closes_at=now()-interval '10 days' WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg); err != nil {
		t.Fatal(err)
	}
	var sheet store.TenderSheet
	f.m.getJSON(t, "/api/projects/"+f.project+"/packages/"+f.pkg+"/tender", &sheet)
	status := map[string]store.Tenderer{}
	for _, firm := range sheet.Tenderers {
		status[firm.FirmID] = firm
	}
	// Acme lodged on time, then late: the on-time tender is its tender and
	// stands beside the late one (slice 2: a late lodgement never replaces
	// an on-time one); the firm's words name the late one too. The closing
	// moved after receipt changes neither: each was judged at its receipt.
	if a := status[f.firmA]; a.Status != store.TendererTendered || a.LateAt == nil || !strings.Contains(a.Words, "late tender") || status[f.firmB].Status != store.TendererTendered {
		t.Fatalf("statuses %+v (A %s, B %s)", status, f.firmA, f.firmB)
	}
	if sheet.Tender.Late != 1 {
		t.Fatalf("late count %d", sheet.Tender.Late)
	}
}

// A link made on a package before it was combined answers to the group's
// tender: the group's closing and late switch hold for it.
func TestGuestLinkAnswersToItsGroupsTender(t *testing.T) {
	ctx := context.Background()
	f := newGuestFixture(t)
	_, token := f.share(t, map[string]any{"kind": "package", "package_id": f.pkg, "firm_id": f.firmA, "shared_with": "acme@example.test"})
	acme := f.guest(t, token)
	var other, group struct {
		ID string `json:"id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/rows", []byte(`{"discipline_id":"consultant.architect"}`), http.StatusCreated, &other)
	body, _ := json.Marshal(map[string]any{"package_ids": []string{f.pkg, other.ID}, "title": "Design team"})
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/packages/combine", body, http.StatusCreated, &group)
	if _, err := f.conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,accept_late,closes_set) VALUES ($1::uuid,$2::uuid,$3::uuid,now()-interval '1 hour',now()-interval '9 days',false,true)`,
		f.m.orgID, f.project, group.ID); err != nil {
		t.Fatal(err)
	}
	code, msg := acme.raw(t, http.MethodPost, "/api/guest/quote?name=late.pdf", psample.PDF(psample.Proposal{Firm: "Acme Planning", Lines: []psample.Line{{Label: "Fee", Cents: 7}}}), true)
	if code != http.StatusConflict || !strings.HasPrefix(msg, "Proposals closed at ") {
		t.Fatalf("late on a member link of a group's tender = %d %s", code, msg)
	}
	var page store.GuestPageView
	_, raw := acme.raw(t, http.MethodGet, "/api/guest", nil, false)
	if err := json.Unmarshal([]byte(raw), &page); err != nil || page.Quote == nil || !page.Quote.Released || !page.UntilDecided {
		t.Fatalf("member link page %s", raw)
	}
}
