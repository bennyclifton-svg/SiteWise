package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"sitewise/internal/auth"
	psample "sitewise/internal/proposals/sample"
	"sitewise/internal/store"
	tsample "sitewise/internal/tender/sample"
)

// Tender management, slice 2 (docs/plans/2026-11-26-tender-management.md):
// receipt judged at the closing in force then, supersede before closing
// only, figures held until closing. Every firm and figure is invented.

const heldWords = "Figures are held until closing at "

// The server's clock decides on time and late, either side of the
// closing, with late tenders taken and refused; an extension (or a closing
// brought forward) after receipt changes neither.
func TestTenderLateJudgedAtReceipt(t *testing.T) {
	ctx := context.Background()
	f := newGuestFixture(t)
	closes := time.Now().Add(72 * time.Hour).Truncate(time.Second)
	set := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.conn.Exec(ctx, sql, append([]any{f.m.orgID, f.pkg}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	set(`INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,accept_late,closes_set)
SELECT $1::uuid, project_id, $2::uuid, $3, $3::timestamptz - interval '10 days', true, true FROM packages WHERE org_id=$1::uuid AND id=$2::uuid`, closes)
	grant := func(firm, email string) store.GuestGrant {
		_, token := f.share(t, map[string]any{"kind": "package", "package_id": f.pkg, "firm_id": firm, "shared_with": email})
		g, err := f.a.store.GuestGrantByToken(ctx, auth.HashToken(token), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	// Coastal is invited with no quote of its own; Bravo has the PM's drop.
	var inv struct {
		FirmID string `json:"firm_id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/invitations", []byte(`{"name":"Coastal Planning"}`), http.StatusCreated, &inv)
	firmC := inv.FirmID
	acme, coastal := grant(f.firmA, "acme@example.test"), grant(firmC, "coastal@example.test")
	lodge := func(g store.GuestGrant, name string, at time.Time) (store.GuestQuote, error) {
		return f.a.store.OpenGuestQuote(ctx, g, f.document(t, f.m, f.project, name), true, at)
	}
	onTime, err := lodge(acme, "Acme tender.pdf", closes.Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	late, err := lodge(coastal, "Coastal tender.pdf", closes.Add(time.Second))
	if err != nil {
		t.Fatalf("late, late tenders taken: %v", err)
	}
	// Refused when the switch is off, from the closing itself.
	set(`UPDATE package_tenders SET accept_late=false WHERE org_id=$1::uuid AND package_id=$2::uuid`)
	var closed store.TendersClosedError
	for _, at := range []time.Time{closes, closes.Add(time.Second)} {
		if _, err := lodge(acme, "Acme refused "+at.Format("150405")+".pdf", at); !errors.As(err, &closed) || !strings.HasPrefix(closed.Words, "Proposals closed at ") {
			t.Fatalf("late at %s, late tenders refused: %v", at, err)
		}
	}
	if _, err := lodge(acme, "Acme second.pdf", closes.Add(-time.Second)); err != nil {
		t.Fatalf("on time, late tenders refused: %v", err)
	}
	// What was recorded is the closing in force at receipt.
	var lodged, atReceipt time.Time
	if err := f.conn.QueryRow(ctx, `SELECT lodged_at, closes_at_receipt FROM submissions WHERE org_id=$1::uuid AND id::text=$2`, f.m.orgID, onTime.SubmissionID).Scan(&lodged, &atReceipt); err != nil {
		t.Fatal(err)
	}
	if !lodged.Equal(closes.Add(-time.Second)) || !atReceipt.Equal(closes) {
		t.Fatalf("lodged %s, closing at receipt %s", lodged, atReceipt)
	}
	statuses := func(now time.Time) store.TenderSheet {
		t.Helper()
		sheet, err := f.a.store.ReadTenderSheet(ctx, f.m.orgID, f.project, f.pkg, now)
		if err != nil {
			t.Fatal(err)
		}
		return sheet
	}
	check := func(sheet store.TenderSheet, why string) {
		t.Helper()
		got := map[string]string{}
		for _, firm := range sheet.Tenderers {
			got[firm.FirmID] = firm.Status
		}
		if got[f.firmA] != store.TendererTendered || got[firmC] != store.TendererLate || got[f.firmB] != store.TendererTendered {
			t.Fatalf("%s: %v", why, got)
		}
	}
	check(statuses(closes.Add(time.Minute)), "at closing")
	// Extended by ten days: Coastal's tender was late when it came.
	set(`UPDATE package_tenders SET closes_at=closes_at + interval '10 days' WHERE org_id=$1::uuid AND package_id=$2::uuid`)
	ext := statuses(closes.Add(time.Minute))
	check(ext, "after an extension")
	if len(ext.Receipt) != 0 {
		t.Fatalf("a receipt record before closing: %+v", ext.Receipt)
	}
	// Brought forward an hour: Acme's tender was on time when it came.
	set(`UPDATE package_tenders SET closes_at=$3 WHERE org_id=$1::uuid AND package_id=$2::uuid`, closes.Add(-time.Hour))
	sheet := statuses(closes.Add(time.Minute))
	check(sheet, "after a closing brought forward")
	// The receipt record at closing: Acme on time by link with both its
	// files, Coastal's late tender by link, and Bravo's quote the PM filed,
	// which has no lodgement time and is never judged.
	var acmeRow, coastalRow, bravoPM *store.TenderReceipt
	for i, r := range sheet.Receipt {
		switch r.FirmID {
		case f.firmA:
			acmeRow = &sheet.Receipt[i]
		case firmC:
			coastalRow = &sheet.Receipt[i]
		case f.firmB:
			bravoPM = &sheet.Receipt[i]
		}
	}
	if len(sheet.Receipt) != 3 || acmeRow == nil || acmeRow.Late || !acmeRow.ByLink || len(acmeRow.Files) != 2 || coastalRow == nil || !coastalRow.Late || !coastalRow.ByLink ||
		len(coastalRow.Files) != 1 || coastalRow.Files[0].SubmissionID != late.SubmissionID || bravoPM == nil || bravoPM.ByLink || bravoPM.Late {
		t.Fatalf("receipt %+v", sheet.Receipt)
	}
}

// A firm lodging again before closing replaces its tender; after closing a
// second lodgement is late and both stand.
func TestTenderSupersedeBeforeClosingOnly(t *testing.T) {
	ctx := context.Background()
	f := newGuestFixture(t)
	if _, err := f.conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,accept_late,closes_set)
SELECT org_id, project_id, id, now() + interval '1 hour', now() - interval '1 day', true, true FROM packages WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, f.pkg); err != nil {
		t.Fatal(err)
	}
	_, token := f.share(t, map[string]any{"kind": "package", "package_id": f.pkg, "firm_id": f.firmA, "shared_with": "acme@example.test"})
	acme := f.guest(t, token)
	lodge := func(name string, cents int64) string {
		t.Helper()
		pdf := psample.PDF(psample.Proposal{Firm: "Acme Planning", Lines: []psample.Line{{Label: "Fee", Cents: cents}}})
		if code, body := acme.raw(t, http.MethodPost, "/api/guest/quote?name="+name, pdf, true); code != http.StatusCreated {
			t.Fatalf("%s = %d %s", name, code, body)
		}
		var id string
		if err := f.conn.QueryRow(ctx, `SELECT id::text FROM submissions WHERE org_id=$1::uuid AND filename=$2`, f.m.orgID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		f.waitRead(t, id) // read on arrival though the figures are held
		return id
	}
	status := func(id string) string {
		t.Helper()
		var s string
		if err := f.conn.QueryRow(ctx, `SELECT status FROM submissions WHERE org_id=$1::uuid AND id::text=$2`, f.m.orgID, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := lodge("first.pdf", 101)
	second := lodge("second.pdf", 102)
	if status(first) != store.SubmissionSuperseded || status(second) == store.SubmissionSuperseded {
		t.Fatalf("before closing: first %s, second %s", status(first), status(second))
	}
	if _, err := f.conn.Exec(ctx, `UPDATE package_tenders SET closes_at=now() - interval '1 minute' WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg); err != nil {
		t.Fatal(err)
	}
	third := lodge("third.pdf", 103)
	if status(second) == store.SubmissionSuperseded || status(third) == store.SubmissionSuperseded {
		t.Fatalf("after closing: second %s, third %s", status(second), status(third))
	}
	var board struct {
		Packages map[string][]struct {
			SubmissionID string  `json:"submission_id"`
			TenderStatus string  `json:"tender_status"`
			TenderWords  string  `json:"tender_words"`
			BaseTotal    *string `json:"base_total"`
		} `json:"packages"`
	}
	f.m.getJSON(t, "/api/projects/"+f.project+"/procurement/board", &board)
	got := map[string]string{}
	for _, c := range board.Packages[f.pkg] {
		got[c.SubmissionID] = c.TenderStatus + " " + c.TenderWords
	}
	if !strings.HasPrefix(got[second], "tendered Tendered ") || !strings.HasPrefix(got[third], "late Late ") || got[first] != "" {
		t.Fatalf("cells %v", got)
	}
	lateCount := func() int {
		t.Helper()
		sheet, err := f.a.store.ReadTenderSheet(ctx, f.m.orgID, f.project, f.pkg, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return sheet.Tender.Late
	}
	if n := lateCount(); n != 1 {
		t.Fatalf("late firms %d", n)
	}
	// The late tender withdrawn: no firm has a late tender standing, though
	// Acme's on-time one stands.
	f.m.call(t, http.MethodPatch, "/api/projects/"+f.project+"/submissions/"+third, []byte(`{"status":"withdrawn"}`), http.StatusOK, nil)
	if n := lateCount(); n != 0 {
		t.Fatalf("late firms after withdrawing the late tender: %d", n)
	}
	// A PM's own drop after closing on Acme's cell is never late, and never
	// replaces the tender Acme lodged on time.
	pdf := psample.PDF(psample.Proposal{Firm: "Acme Planning", Lines: []psample.Line{{Label: "Fee", Cents: 104}}})
	var up struct {
		SubmissionID string `json:"submission_id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/packages/"+f.pkg+"/submissions?firm_id="+f.firmA+"&name=emailed.pdf", pdf, http.StatusCreated, &up)
	f.waitRead(t, up.SubmissionID)
	if status(second) == store.SubmissionSuperseded {
		t.Fatalf("a PM drop after closing replaced the on-time tender")
	}
}

// A held tender's document is sealed until closing (owner, 26 November
// 2026): it shows in Documents with when it came, its size and whether it
// could be read, and nothing opens, downloads, shares, deletes or reads it,
// chat included. After closing, everything as before.
func TestTenderDocumentSealedUntilClosing(t *testing.T) {
	ctx := context.Background()
	f := newGuestFixture(t)
	if _, err := f.conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,accept_late,closes_set)
SELECT org_id, project_id, id, now() + interval '1 hour', now() - interval '1 day', true, true FROM packages WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, f.pkg); err != nil {
		t.Fatal(err)
	}
	_, token := f.share(t, map[string]any{"kind": "package", "package_id": f.pkg, "firm_id": f.firmA, "shared_with": "acme@example.test"})
	acme := f.guest(t, token)
	pdf := psample.PDF(psample.Proposal{Firm: "Acme Planning", Lines: []psample.Line{{Label: "Fee for the sealed study", Cents: 4242}}})
	if code, body := acme.raw(t, http.MethodPost, "/api/guest/quote?name=sealed.pdf", pdf, true); code != http.StatusCreated {
		t.Fatalf("lodge = %d %s", code, body)
	}
	var sub, doc string
	if err := f.conn.QueryRow(ctx, `SELECT id::text, document_id::text FROM submissions WHERE org_id=$1::uuid AND filename='sealed.pdf'`, f.m.orgID).Scan(&sub, &doc); err != nil {
		t.Fatal(err)
	}
	f.waitRead(t, sub)
	setClosing := func(at string) {
		t.Helper()
		if _, err := f.conn.Exec(ctx, `UPDATE package_tenders SET closes_at=now() + $3::interval WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg, at); err != nil {
			t.Fatal(err)
		}
	}
	// A link to the document made while nothing was held, then held again.
	setClosing("-1 minute")
	docShare, docToken := f.share(t, map[string]any{"kind": "documents", "document_ids": []string{doc}, "shared_with": "someone@example.test"})
	setClosing("1 hour")
	// One sheet split from it: its own document, sealed with it.
	sheet := f.document(t, f.m, f.project, "sealed sheet 1.pdf")
	if _, err := f.conn.Exec(ctx, `INSERT INTO drawing_expansions (org_id,source_id,page_count,status,reason) VALUES ($1::uuid,$2::uuid,2,'review','')`, f.m.orgID, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `INSERT INTO drawing_sheets (org_id,source_id,page_number,document_id) VALUES ($1::uuid,$2::uuid,1,$3::uuid)`, f.m.orgID, doc, sheet); err != nil {
		t.Fatal(err)
	}
	project := "/api/projects/" + f.project
	sealedWords := "This tender is sealed until closing at "
	refused := func(method, path string, body []byte, why string) {
		t.Helper()
		if code, words := f.m.text(t, method, path, body); code != http.StatusConflict || !strings.HasPrefix(words, sealedWords) {
			t.Fatalf("%s: %d %q", why, code, words)
		}
	}
	refused(http.MethodGet, "/api/documents/"+doc+"/file", nil, "download")
	refused(http.MethodGet, project+"/submissions/"+sub+"/file", nil, "submission file")
	refused(http.MethodGet, "/api/documents/"+doc+"/visual-review", nil, "visual review")
	refused(http.MethodPost, project+"/shares", []byte(`{"kind":"documents","document_ids":["`+doc+`"],"shared_with":"someone@example.test"}`), "share")
	refused(http.MethodPost, project+"/documents/delete", []byte(`{"document_ids":["`+doc+`"]}`), "delete")
	refused(http.MethodPost, "/api/documents/"+doc+"/split", nil, "split")
	refused(http.MethodPost, "/api/documents/"+doc+"/filing", nil, "retry filing")
	refused(http.MethodPost, "/api/documents/"+doc+"/details/reprocess", nil, "reprocess")
	refused(http.MethodGet, "/api/documents/"+sheet+"/file", nil, "a sheet's download")
	// The same file as a part of a message that carried it in.
	mailID := newUUID(t)
	if _, err := f.conn.Exec(ctx, `INSERT INTO mail_messages (org_id,id,project_id,message_id,webhook_token,sender,status,thread_id) VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$4,'acme@example.test','filed',$2::uuid)`,
		f.m.orgID, mailID, f.project, "<"+mailID+"@example.test>"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `INSERT INTO mail_parts (org_id,message_id,n,filename,sha256,byte_size,document_id)
SELECT d.org_id,$2::uuid,1,'sealed.pdf',fl.sha256,fl.byte_size,d.id FROM documents d JOIN files fl ON fl.org_id=d.org_id AND fl.id=d.file_id WHERE d.org_id=$1::uuid AND d.id=$3::uuid`, f.m.orgID, mailID, doc); err != nil {
		t.Fatal(err)
	}
	refused(http.MethodGet, project+"/mail/"+mailID+"/parts/1", nil, "a message's part")
	// The guest link made before the seal neither lists nor gives it.
	guest := f.guest(t, docToken)
	if code, body := guest.raw(t, http.MethodGet, "/api/guest", nil, false); code != http.StatusOK || strings.Contains(body, doc) {
		t.Fatalf("guest page while sealed: %d %s", code, body)
	}
	if code, _ := guest.raw(t, http.MethodGet, "/api/guest/documents/"+doc+"/file?share="+docShare.Share.ID, nil, false); code != http.StatusNotFound {
		t.Fatalf("guest download while sealed: %d", code)
	}
	if code, _ := guest.raw(t, http.MethodGet, "/api/guest/documents.zip?share="+docShare.Share.ID, nil, false); code != http.StatusNotFound {
		t.Fatalf("guest zip while sealed: %d", code)
	}
	// Seen in Documents and on its own: its name, when it came, its size,
	// whether read; no field read from it.
	var one store.DocumentView
	f.m.getJSON(t, "/api/documents/"+doc, &one)
	var list struct {
		Documents []store.DocumentView `json:"documents"`
	}
	f.m.getJSON(t, project+"/documents", &list)
	var listed *store.DocumentView
	for i := range list.Documents {
		if list.Documents[i].ID == doc {
			listed = &list.Documents[i]
		}
	}
	var listedSheet *store.DocumentView
	for i := range list.Documents {
		if list.Documents[i].ID == sheet {
			listedSheet = &list.Documents[i]
		}
	}
	if listedSheet == nil || listedSheet.Sealed == nil {
		t.Fatalf("a sheet of a sealed tender is not sealed: %+v", listedSheet)
	}
	for _, v := range []*store.DocumentView{&one, listed} {
		if v == nil || v.Sealed == nil || v.Filename != "sealed.pdf" || len(v.Fields) != 0 || v.Sealed.Bytes == 0 || v.Sealed.Read == "" ||
			!strings.HasPrefix(v.Sealed.Words(), "Tender received ") {
			t.Fatalf("sealed view %+v", v)
		}
	}
	// Chat's document tools never see it.
	chatSees := func() bool {
		t.Helper()
		withText, err := f.a.store.ChatDocumentsWithText(ctx, f.m.orgID, f.project)
		if err != nil {
			t.Fatal(err)
		}
		hits, err := f.a.store.ChatSearchPassages(ctx, f.m.orgID, f.project, "sealed study", "", 20)
		if err != nil {
			t.Fatal(err)
		}
		read, err := f.a.store.ChatDocumentPassages(ctx, f.m.orgID, f.project, doc, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		counts, err := f.a.store.ChatDocumentHits(ctx, f.m.orgID, f.project, "sealed study", nil)
		if err != nil {
			t.Fatal(err)
		}
		found := withText[doc] || len(read) > 0 || counts[doc].Passages > 0
		for _, h := range hits {
			found = found || h.DocumentID == doc
		}
		return found
	}
	// A passage of its text, so the check below is not empty either way.
	if _, err := f.conn.Exec(ctx, `INSERT INTO passages (org_id,id,document_id,ordinal,body) VALUES ($1::uuid,gen_random_uuid(),$2::uuid,9999,'Fee for the sealed study')`, f.m.orgID, doc); err != nil {
		t.Fatal(err)
	}
	if chatSees() {
		t.Fatal("chat sees a sealed tender")
	}
	// Nor do the profile's source records (each passage's text).
	sourcesShow := func() bool {
		t.Helper()
		code, body := f.m.text(t, http.MethodGet, project+"/profile/sources", nil)
		if code != http.StatusOK {
			t.Fatalf("profile sources = %d %s", code, body)
		}
		return strings.Contains(body, "sealed study")
	}
	if sourcesShow() {
		t.Fatal("the profile's sources show a sealed tender's text")
	}
	// The profile never reads it while sealed, even set to read.
	labels := func() int {
		t.Helper()
		if _, err := f.a.store.RequestProfileRead(ctx, f.m.orgID, f.project, nil); err != nil {
			t.Fatal(err)
		}
		return f.count(t, `SELECT count(*) FROM jobs WHERE org_id=$1::uuid AND document_id=$2::uuid AND kind='label'`, f.m.orgID, doc)
	}
	if _, err := f.conn.Exec(ctx, `UPDATE documents SET profile_read='read' WHERE id=$1::uuid`, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `INSERT INTO jobs (org_id,id,document_id,kind,status) VALUES ($1::uuid,gen_random_uuid(),$2::uuid,'full_text','done') ON CONFLICT DO NOTHING`, f.m.orgID, doc); err != nil {
		t.Fatal(err)
	}
	if n := labels(); n != 0 {
		t.Fatalf("profile reading queued for a sealed tender: %d", n)
	}
	// Closed: it opens, and chat reads it.
	if _, err := f.conn.Exec(ctx, `UPDATE package_tenders SET closes_at=now() - interval '1 minute' WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.m.text(t, http.MethodGet, "/api/documents/"+doc+"/file", nil); code != http.StatusOK {
		t.Fatalf("download after closing: %d", code)
	}
	if code, _ := f.m.text(t, http.MethodGet, "/api/documents/"+sheet+"/file", nil); code != http.StatusOK {
		t.Fatalf("sheet download after closing: %d", code)
	}
	if code, _ := guest.raw(t, http.MethodGet, "/api/guest/documents/"+doc+"/file?share="+docShare.Share.ID, nil, false); code != http.StatusOK {
		t.Fatalf("guest download after closing: %d", code)
	}
	if code, _ := f.m.text(t, http.MethodGet, project+"/submissions/"+sub+"/file", nil); code != http.StatusOK {
		t.Fatalf("submission file after closing: %d", code)
	}
	if code, _ := f.m.text(t, http.MethodGet, project+"/mail/"+mailID+"/parts/1", nil); code != http.StatusOK {
		t.Fatalf("message part after closing: %d", code)
	}
	if !chatSees() {
		t.Fatal("chat does not see the tender after closing")
	}
	if !sourcesShow() {
		t.Fatal("the profile's sources do not show the tender after closing")
	}
	if n := labels(); n != 1 {
		t.Fatalf("profile reading after closing: %d label jobs", n)
	}
	one = store.DocumentView{}
	f.m.getJSON(t, "/api/documents/"+doc, &one)
	if one.Sealed != nil {
		t.Fatalf("still sealed after closing: %+v", one.Sealed)
	}
}

// Held until closing: a released package with a closing to come shows no
// figure on the board, the price table, the report or the export, and
// every write to its figures is refused, by the Go check with a 409 and by
// the database itself; the reading on arrival is let through. No closing,
// not released, or past closing: nothing is held.
func TestTenderFiguresHeldUntilClosing(t *testing.T) {
	ctx := context.Background()
	_, m, project, base, labels := tenderSetup(t, withTender(tsample.Model{}, tinyRender))
	m.modelSwitch(t, true, http.StatusOK)
	sub := m.dropTender(t, base, "Invented Planning Pty Ltd", labels, psample.Line{Label: "Zebra crossing study", Cents: 50000})
	table := m.waitTender(t, base, sub, "read")
	pkg := table.PackageID
	var line, from, to string
	for _, l := range table.column(sub).Lines {
		if l.Counted && l.Row != "" && line == "" {
			line, from = l.ID, l.Row
		}
	}
	for _, r := range table.Tender.Rows {
		if !r.System && r.Key != from && to == "" {
			to = r.Key
		}
	}
	ops := base + "/tender/ops"
	var moved tenderTableBody
	m.call(t, http.MethodPost, ops, opsBody(table.Tender.Version, map[string]any{"op": "move_line", "line": line, "row": to}), http.StatusOK, &moved)
	// An add with this firm's amount, so every figure table has a row.
	var added, amounted tenderTableBody
	m.call(t, http.MethodPost, ops, opsBody(moved.Tender.Version, map[string]any{"op": "add_adjustment", "label": "Site shed"}), http.StatusOK, &added)
	adj := ""
	for _, a := range added.Tender.Adjustments {
		if a.Label == "Site shed" {
			adj = a.ID
		}
	}
	m.call(t, http.MethodPost, ops, opsBody(added.Tender.Version, map[string]any{"op": "set_adjustment_amount", "adjustment": adj, "submission": sub, "amount": "500"}), http.StatusOK, &amounted)

	conn, err := pgx.Connect(ctx, os.Getenv("SITEWISE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var org string
	if err := conn.QueryRow(ctx, `SELECT org_id::text FROM packages WHERE id::text=$1`, pkg).Scan(&org); err != nil {
		t.Fatal(err)
	}
	// An alignment record and a price decision, seeded before the hold.
	if _, err := conn.Exec(ctx, `INSERT INTO comparison_alignment (org_id,submission_id,prices,decisions,version) VALUES ($1::uuid,$2::uuid,'[]','[]',1)
ON CONFLICT DO NOTHING`, org, sub); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO submission_decisions (org_id,project_id,submission_id,field,value,band,decided_by) VALUES ($1::uuid,$2::uuid,$3::uuid,'price:held-test','1','green','user')`, org, project, sub); err != nil {
		t.Fatal(err)
	}
	// tender sets the package's closing and Release, "" for none, as
	// intervals from now.
	tender := func(closes, released string) {
		t.Helper()
		if _, err := conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,closes_set)
VALUES ($1::uuid,$2::uuid,$3::uuid,now()+NULLIF($4,'')::interval,now()+NULLIF($5,'')::interval,true)
ON CONFLICT (org_id,package_id) DO UPDATE SET closes_at=EXCLUDED.closes_at, released_at=EXCLUDED.released_at`, org, project, pkg, closes, released); err != nil {
			t.Fatal(err)
		}
	}
	held := func(want bool, why string) {
		t.Helper()
		var body struct {
			tenderTableBody
			HeldUntil *time.Time `json:"held_until"`
		}
		m.getJSON(t, base+"/prices", &body)
		// The firm keeps its column, held or not.
		listed := false
		for _, c := range body.Columns {
			listed = listed || c.Submission.ID == sub
		}
		if want != (body.HeldUntil != nil) || !listed {
			t.Fatalf("%s: held_until %v, column listed %v", why, body.HeldUntil, listed)
		}
		for _, c := range body.Columns {
			if want && (c.Totals.BaseTotal != nil || len(c.Cells) > 0) {
				t.Fatalf("%s: a held column shows a figure %+v", why, c)
			}
		}
		if want && body.Tender != nil && len(body.Tender.Columns) > 0 {
			t.Fatalf("%s: held tender columns %+v", why, body.Tender.Columns)
		}
		if !want && body.Tender != nil && len(body.Tender.Columns) == 0 {
			t.Fatalf("%s: no tender columns", why)
		}
	}

	// Not released, with a closing to come: the PM's own drops show.
	tender("2 days", "")
	held(false, "not released")
	// Released with no closing: nothing to hold until.
	tender("", "-1 day")
	held(false, "no closing")

	// Released, closing in two days: held.
	tender("2 days", "-1 day")
	held(true, "held")
	var board struct {
		Packages map[string][]struct {
			SubmissionID string     `json:"submission_id"`
			BaseTotal    *string    `json:"base_total"`
			KnownBase    *string    `json:"known_base"`
			StatedTotal  *string    `json:"stated_total"`
			HeldUntil    *time.Time `json:"held_until"`
		} `json:"packages"`
	}
	m.getJSON(t, "/api/projects/"+project+"/procurement/board", &board)
	for _, c := range board.Packages[pkg] {
		if c.SubmissionID == sub && (c.HeldUntil == nil || c.BaseTotal != nil || c.KnownBase != nil || c.StatedTotal != nil) {
			t.Fatalf("board card %+v", c)
		}
	}
	refused := func(method, path, body, why string) {
		t.Helper()
		if code, words := m.text(t, method, path, []byte(body)); code != http.StatusConflict || !strings.HasPrefix(words, heldWords) {
			t.Fatalf("%s: %d %q", why, code, words)
		}
	}
	refused(http.MethodGet, base+"/report", "", "comparison report")
	refused(http.MethodGet, base+"/prices/export", "", "export")
	v := amounted.Tender.Version
	refused(http.MethodPost, ops, string(opsBody(v, map[string]any{"op": "move_line", "line": line, "row": from})), "line move")
	refused(http.MethodPost, ops, string(opsBody(v, map[string]any{"op": "check_column", "submission": sub, "checked": true})), "check")
	refused(http.MethodPost, ops, string(opsBody(v, map[string]any{"op": "add_adjustment", "label": "Scaffold"})), "add")
	refused(http.MethodPost, ops, string(opsBody(v, map[string]any{"op": "set_adjustment_amount", "adjustment": adj, "submission": sub, "amount": "900"})), "sub amount")
	refused(http.MethodPost, "/api/projects/"+project+"/submissions/"+sub+"/alignment", `{"target":"`+table.Items[0].Key+`","price_ids":["`+newUUID(t)+`"],"version":1}`, "alignment")
	refused(http.MethodPost, "/api/projects/"+project+"/submissions/"+sub+"/tender-read", "", "read again")
	refused(http.MethodPost, "/api/projects/"+project+"/changes/"+moved.Change+"/undo", "", "undo")
	refused(http.MethodPut, "/api/projects/"+project+"/submissions/"+sub+"/cells/"+table.Items[0].Key, `{"state":"priced","amount":"1.00"}`, "cell")
	award := `{"submission_id":"` + sub + `","lines":[{"label":"All","item_keys":["` + table.Items[0].Key + `"]}]}`
	refused(http.MethodPost, base+"/award/preview", award, "award preview")
	refused(http.MethodPost, base+"/award", award, "award")

	// The database refuses what no Go check stopped.
	for _, sql := range []string{
		`UPDATE tender_lines SET note='x' WHERE submission_id::text=$1`,
		`DELETE FROM submission_prices WHERE submission_id::text=$1`,
		`UPDATE tender_adjustment_amounts SET updated_at=now() WHERE submission_id::text=$1`,
		`UPDATE comparison_alignment SET version=version+1 WHERE submission_id::text=$1`,
		`UPDATE tender_adjustments SET note='x' WHERE package_id=(SELECT package_id FROM submissions WHERE id::text=$1)`,
		`UPDATE submission_decisions SET value='2' WHERE submission_id::text=$1 AND field='price:held-test'`,
		`UPDATE submissions SET stated_total_cents=COALESCE(stated_total_cents,0)+1 WHERE id::text=$1`,
	} {
		_, err := conn.Exec(ctx, sql, sub)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "SWH01" {
			t.Fatalf("%s: %v", sql, err)
		}
		if h, ok := store.AsFiguresHeld(err); !ok || h.ClosesAt.Before(time.Now().Add(47*time.Hour)) {
			t.Fatalf("%s: held error %+v", sql, h)
		}
	}
	if _, err := conn.Exec(ctx, `INSERT INTO awards (org_id,id,project_id,package_id,submission_id,parent_item_id,parent_created,created_by)
SELECT org_id, gen_random_uuid(), project_id, package_id, id, gen_random_uuid(), true, gen_random_uuid() FROM submissions WHERE id::text=$1`, sub); !isHeld(err) {
		t.Fatalf("award insert: %v", err)
	}
	// Every other edit of the held submission and its other decisions goes.
	if _, err := conn.Exec(ctx, `UPDATE submissions SET updated_at=now() WHERE id::text=$1`, sub); err != nil {
		t.Fatalf("a non-figure edit refused: %v", err)
	}
	if _, err := conn.Exec(ctx, `UPDATE submission_decisions SET updated_at=now() WHERE submission_id::text=$1 AND field NOT LIKE 'price:%'`, sub); err != nil {
		t.Fatalf("a non-price decision refused: %v", err)
	}
	// The reading on arrival is let through, in its own transaction only.
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('sitewise.tender_reading','on',true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE tender_lines SET updated_at=now() WHERE submission_id::text=$1`, sub); err != nil {
		t.Fatalf("the reading refused: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `UPDATE tender_lines SET note='x' WHERE submission_id::text=$1`, sub); !isHeld(err) {
		t.Fatalf("the reading's switch outlived its transaction: %v", err)
	}

	// Past closing: everything shows and is editable again.
	tender("-1 minute", "-1 day")
	held(false, "closed")
	m.call(t, http.MethodPost, "/api/projects/"+project+"/changes/"+amounted.Change+"/undo", nil, http.StatusOK, nil)

	// Held again: a pass that never completed may be tried again, and it
	// writes through the hold.
	tender("2 days", "-1 day")
	if _, err := conn.Exec(ctx, `UPDATE submissions SET tender_state='failed', tender_prompt='' WHERE id::text=$1`, sub); err != nil {
		t.Fatal(err)
	}
	if code, words := m.text(t, http.MethodPost, "/api/projects/"+project+"/submissions/"+sub+"/tender-read", nil); code != http.StatusOK {
		t.Fatalf("retry of a failed read while held: %d %q", code, words)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		var state, prompt string
		if err := conn.QueryRow(ctx, `SELECT tender_state, tender_prompt FROM submissions WHERE id::text=$1`, sub).Scan(&state, &prompt); err != nil {
			t.Fatal(err)
		}
		if state == "read" && prompt != "" {
			break
		}
		if state == "failed" || time.Now().After(deadline) {
			t.Fatalf("retried read while held ended %q", state)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func isHeld(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "SWH01"
}

// Chat reads the board and the tender as the screens do: no figure of a
// held tender reaches the model, and the read says why.
func TestChatReadsNoHeldFigure(t *testing.T) {
	ctx := context.Background()
	ta := newToolApp(t, greenProposals)
	var pkg struct {
		ID string `json:"id"`
	}
	ta.m.call(t, http.MethodPost, "/api/projects/"+ta.project+"/procurement/rows", []byte(`{"discipline_id":"consultant.town_planner"}`), http.StatusCreated, &pkg)
	base := "/api/projects/" + ta.project + "/procurement/packages/" + pkg.ID
	var table priceTableBody
	ta.m.getJSON(t, base+"/prices", &table)
	var lines []psample.Line
	for _, it := range table.Items {
		if it.Base {
			lines = append(lines, psample.Line{Label: it.Label, Cents: 7654300})
		}
	}
	sub := ta.m.dropTender(t, base, "Invented Planning Pty Ltd", nil, lines...)
	ta.m.waitTender(t, base, sub, "", "none", "read", "failed", "off")
	conn, err := pgx.Connect(ctx, os.Getenv("SITEWISE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	read := func() string {
		t.Helper()
		ta.run(t, "What did the planners quote?", tool("read", map[string]any{"area": "procurement"}), tool("read", map[string]any{"area": "procurement", "part": pkg.ID}))
		return strings.Join(ta.results, "\n")
	}
	if got := read(); !strings.Contains(got, "Invented Planning Pty Ltd | quoted ") {
		t.Fatalf("before release the figure should read: %s", got)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,closes_set)
SELECT org_id, project_id, id, now() + interval '2 days', now() - interval '1 day', true FROM packages WHERE id=$1::uuid`, pkg.ID); err != nil {
		t.Fatal(err)
	}
	got := read()
	if strings.Contains(got, "quoted ") || strings.Contains(got, "[f") || strings.Count(got, "held until closing") < 2 {
		t.Fatalf("held, chat read: %s", got)
	}
}

// A transmittal that lists a sealed tender is refused, in the held words.
func TestTransmittalRefusesSealedTender(t *testing.T) {
	ctx := context.Background()
	f := newSendFixture(t, withPaidBilling)
	f.paid(t)
	doc := f.doc(t, f.m, f.project, "Tender.pdf", "T-1", "A", []byte("%PDF sealed tender"))
	var pkg struct {
		ID string `json:"id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/procurement/rows", []byte(`{"discipline_id":"consultant.town_planner"}`), http.StatusCreated, &pkg)
	if _, err := f.conn.Exec(ctx, `INSERT INTO submissions (org_id,id,project_id,package_id,document_id,filename,status,received_on)
VALUES ($1::uuid,gen_random_uuid(),$2::uuid,$3::uuid,$4::uuid,'Tender.pdf','received',current_date)`, f.m.orgID, f.project, pkg.ID, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,closes_set) VALUES ($1::uuid,$2::uuid,$3::uuid,now()+interval '1 day',now()-interval '1 day',true)`, f.m.orgID, f.project, pkg.ID); err != nil {
		t.Fatal(err)
	}
	status, _, text := f.send(t, map[string]any{"to": []string{"eng@consult.example"}, "subject": "Tender", "document_ids": []string{doc}})
	if status != http.StatusConflict || !strings.HasPrefix(text, "This tender is sealed until closing at ") {
		t.Fatalf("send of a sealed tender = %d %s", status, text)
	}
	if _, err := f.conn.Exec(ctx, `UPDATE package_tenders SET closes_at=now()-interval '1 minute' WHERE package_id=$1::uuid`, pkg.ID); err != nil {
		t.Fatal(err)
	}
	if status, _, text := f.send(t, map[string]any{"to": []string{"eng@consult.example"}, "subject": "Tender", "document_ids": []string{doc}}); status != http.StatusAccepted {
		t.Fatalf("send after closing = %d %s", status, text)
	}
}
