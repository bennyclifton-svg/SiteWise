package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/goregular"

	"sitewise/internal/delivery"
	"sitewise/internal/files"
	"sitewise/internal/httpapi"
	"sitewise/internal/identity"
	"sitewise/internal/latency"
	"sitewise/internal/markup"
	"sitewise/internal/store"
)

// Sending comments (plan 2026-12-05, section 8, "The send"): marked against
// pack, the marks frozen only with a queued message, a second send carrying
// only newer marks, every refusal leaving nothing frozen and no copy kept,
// the tracking letter, chat's press card and its refusal once the comments
// move, and the two budget rows. Fixtures are made here with code.

const csW, csH = 2384.0, 1684.0 // an A1 sheet, landscape, in points

// csSheet is a PDF of A1 sheets, each with its label in words ("SHEET-A-P2")
// and, like a CAD sheet, a few thousand strokes.
func csSheet(t testing.TB, label string, pages, strokes int) []byte {
	t.Helper()
	gp := &gopdf.GoPdf{}
	gp.Start(gopdf.Config{PageSize: gopdf.Rect{W: csW, H: csH}})
	if err := gp.AddTTFFontData("go", goregular.TTF); err != nil {
		t.Fatal(err)
	}
	for p := 1; p <= pages; p++ {
		gp.AddPage()
		if err := gp.SetFont("go", "", 24); err != nil {
			t.Fatal(err)
		}
		gp.SetLineWidth(0.3)
		for i := 0; i < strokes; i++ {
			x, y := float64(40+(i*37)%2280), float64(40+(i*53)%1560)
			gp.Line(x, y, x+float64(20+i%90), y+float64(10+i%40))
		}
		gp.SetXY(100, 1620)
		if err := gp.Text(fmt.Sprintf("SHEET-%s-P%d", label, p)); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if _, err := gp.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// csComment is a comment placed on an A1 sheet as the screen saves it.
func csComment(page int, words string, x, y float64) map[string]any {
	return map[string]any{"kind": "comment", "page": page, "body": words, "colour": "red",
		"shape": map[string]any{"tip": []float64{x - 80, y - 60}, "at": []float64{x, y}, "lines": []string{words}, "size": 18, "width": 2.5, "page_w": csW, "page_h": csH}}
}

// csText is a PDF's page count and its words, by filing's own extractor.
func csText(t *testing.T, pdf []byte) (int, string) {
	t.Helper()
	got, err := identity.Extract(context.Background(), "pdf", bytes.NewReader(pdf), int64(len(pdf)), identity.Limits{MaxBytes: 64 << 20, MaxPages: 100, MaxRuns: 50000})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, r := range got.Runs {
		b.WriteString(r.Text + "\n")
	}
	return got.PageCount, b.String()
}

// csFixture is a send fixture whose blob store's folder the test can count.
type csFixture struct {
	*sendFixture
	dir   string
	store *files.Store
}

func newCSFixture(t *testing.T, adjust ...func(*httpapi.Options)) *csFixture {
	t.Helper()
	dir := t.TempDir()
	blobs, err := files.Open(dir, 100<<20)
	if err != nil {
		t.Fatal(err)
	}
	opts := append([]func(*httpapi.Options){withPaidBilling, func(o *httpapi.Options) {
		o.Blobs = blobs
		// The shared test database counts every org's mail of the day.
		o.MailGlobalPerDay, o.MailFreeGlobalPerDay = 1_000_000, 1_000_000
	}}, adjust...)
	f := &csFixture{sendFixture: newSendFixture(t, opts...), dir: dir, store: blobs}
	f.paid(t)
	return f
}

// doc files a document of the project with real bytes, as f.doc does, in
// the server's own blob store.
func (f *csFixture) doc(t *testing.T, m *member, project, name, number, revision string, body []byte) string {
	t.Helper()
	ctx := context.Background()
	blob, err := f.store.Put(ctx, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	id, fileID := newUUID(t), newUUID(t)
	if err := f.a.store.CreateFile(ctx, m.orgID, store.File{ID: fileID, ProjectID: project, SHA256: blob.SHA256, ByteSize: blob.Size, MediaType: "application/pdf"}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.store.CreateDocument(ctx, m.orgID, store.Document{ID: id, ProjectID: project, FileID: fileID, Filename: name, Status: "filed", Number: number, Revision: revision}); err != nil {
		t.Fatal(err)
	}
	return id
}

// blobs counts the files the blob store holds.
func (f *csFixture) blobCount(t *testing.T) int {
	t.Helper()
	n := 0
	if err := filepath.WalkDir(f.dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

type csReply struct {
	store.MailMessage
	Letter      string `json:"letter"`
	LetterError string `json:"letter_error"`
}

func (f *csFixture) sendComments(t *testing.T, body map[string]any) (int, csReply, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	resp := f.m.do(t, http.MethodPost, "/api/projects/"+f.project+"/transmittals", raw)
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	var r csReply
	_ = json.Unmarshal(text, &r)
	return resp.StatusCode, r, string(text)
}

// part is one part's bytes as Messages downloads it.
func (f *csFixture) part(t *testing.T, message string, n int) []byte {
	t.Helper()
	resp := f.m.do(t, http.MethodGet, fmt.Sprintf("/api/projects/%s/mail/%s/parts/%d", f.project, message, n), nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("part %d = %d", n, resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	return b
}

func (f *csFixture) mailOf(t *testing.T, id string) store.MailMessage {
	t.Helper()
	var m store.MailMessage
	f.m.getJSON(t, "/api/projects/"+f.project+"/mail/"+id, &m)
	return m
}

// frozen counts the document's marks sent on a message.
func frozen(t *testing.T, m *member, project, doc string) (sent, unsent int) {
	t.Helper()
	for _, mk := range m.marks(t, project, doc) {
		if mk.SentMessageID != "" {
			sent++
		} else {
			unsent++
		}
	}
	return sent, unsent
}

func TestSendCommentsMarkedThenPack(t *testing.T) {
	f := newCSFixture(t)
	p := f.project
	a := f.doc(t, f.m, p, "A-101 Basement.pdf", "A-101", "A", csSheet(t, "A", 3, 200))
	b := f.doc(t, f.m, p, "A-102 Section.pdf", "A-102", "B", csSheet(t, "B", 2, 200))
	c := f.doc(t, f.m, p, "A-103 Roof.pdf", "A-103", "C", csSheet(t, "C", 1, 200))
	f.m.correct(t, a, "title", "Basement plan", http.StatusOK)
	f.m.addMark(t, p, a, csComment(2, "CHECKFALL to the outlet", 600, 500))
	f.m.addMark(t, p, a, map[string]any{"kind": "comment", "body": "Revise the set to suit the survey."})
	f.m.addMark(t, p, c, map[string]any{"kind": "cloud", "page": 1, "shape": map[string]any{"rect": []float64{300, 300, 400, 200}, "width": 2.5, "page_w": csW, "page_h": csH}})

	// marked: a goes as its page 2 alone, c as its sheet, b is left out.
	status, sent, text := f.sendComments(t, map[string]any{"to": []string{"arch@studio.example"}, "subject": "Comments on the basement", "note": "Please see my comments.",
		"document_ids": []string{a, b, c}, "comments": "marked"})
	if status != http.StatusAccepted || sent.Number == nil {
		t.Fatalf("send = %d %s", status, text)
	}
	msg := f.mailOf(t, sent.ID)
	if len(msg.Parts) != 3 {
		t.Fatalf("parts %+v, want the sheet and two copies", msg.Parts)
	}
	copyA, copyC := msg.Parts[1], msg.Parts[2]
	if copyA.Filename != "A-101 Basement plan - comments.pdf" || copyA.Number != "A-101" || copyA.Revision != "A" || copyA.Title != "Basement plan - comments" || copyA.DocumentID != "" {
		t.Fatalf("the copy of a: %+v", copyA)
	}
	if copyC.Filename != "A-103 - comments.pdf" || copyC.Number != "A-103" || copyC.DocumentID != "" {
		t.Fatalf("the copy of c: %+v", copyC)
	}
	pages, words := csText(t, f.part(t, sent.ID, 1))
	if pages != 1 || !strings.Contains(words, "SHEET-A-P2") || strings.Contains(words, "SHEET-A-P1") || !strings.Contains(words, "CHECKFALL") || strings.Contains(words, "Revise the set") {
		t.Fatalf("a's copy: %d pages, words %q", pages, words)
	}
	if pages, words := csText(t, f.part(t, sent.ID, 2)); pages != 1 || !strings.Contains(words, "SHEET-C-P1") {
		t.Fatalf("c's copy: %d pages, words %q", pages, words)
	}
	// The sheet lists what went.
	if _, words := csText(t, f.part(t, sent.ID, 0)); !strings.Contains(words, "A-101") || !strings.Contains(words, "A-103") || strings.Contains(words, "A-102") {
		t.Fatalf("the transmittal sheet: %q", words)
	}
	// Every unsent mark drawn on a page of a and c went with the message; the
	// general comment is not drawn, so it was not sent and stays the PM's to
	// edit (independent review, 6 December 2026); b had none.
	for _, d := range []string{a, c} {
		for _, mk := range f.m.marks(t, p, d) {
			general := mk.Page == nil
			if general && mk.SentMessageID != "" || !general && mk.SentMessageID != sent.ID {
				t.Fatalf("mark %+v on %s", mk, sent.ID)
			}
		}
	}
	if n := f.m.unsentComments(t, p, a); n != 0 {
		t.Fatalf("a still counts %d unsent comments", n)
	}
	// A frozen mark cannot be edited or removed through the routes.
	placed := f.m.marks(t, p, a)[0]
	if code, words := f.m.text(t, http.MethodPatch, marksPath(p, a)+"/"+placed.ID, jsonBody(map[string]any{"version": placed.Version, "body": "Moved"})); code != http.StatusConflict || !strings.Contains(words, "was sent") {
		t.Fatalf("editing a sent comment = %d %q", code, words)
	}
	if code := f.m.status(t, http.MethodDelete, marksPath(p, a)+"/"+placed.ID, nil); code != http.StatusConflict {
		t.Fatalf("removing a sent comment = %d", code)
	}
	// The marks read names the message: its number for the fold.
	var read struct {
		Marks []struct {
			SentNumber *int `json:"sent_number"`
		} `json:"marks"`
	}
	f.m.getJSON(t, marksPath(p, a), &read)
	if read.Marks[0].SentNumber == nil || *read.Marks[0].SentNumber != *sent.Number {
		t.Fatalf("the marks read gives no transmittal number: %+v", read.Marks[0])
	}

	// pack: a again, whole, with only its new comment drawn; b as filed.
	f.m.addMark(t, p, a, csComment(3, "NEWDOOR swing", 900, 700))
	status, again, text := f.sendComments(t, map[string]any{"to": []string{"arch@studio.example"}, "subject": "More comments", "document_ids": []string{a, b}, "comments": "pack"})
	if status != http.StatusAccepted {
		t.Fatalf("second send = %d %s", status, text)
	}
	msg = f.mailOf(t, again.ID)
	if len(msg.Parts) != 3 || msg.Parts[1].DocumentID != "" || msg.Parts[2].DocumentID != b || msg.Parts[2].Filename != "A-102 Section.pdf" {
		t.Fatalf("pack parts %+v", msg.Parts)
	}
	pages, words = csText(t, f.part(t, again.ID, 1))
	if pages != 3 || !strings.Contains(words, "SHEET-A-P1") || !strings.Contains(words, "NEWDOOR") || strings.Contains(words, "CHECKFALL") {
		t.Fatalf("the pack's copy of a: %d pages, words %q", pages, words)
	}
	if sentN, unsent := frozen(t, f.m, p, a); sentN != 2 || unsent != 1 {
		t.Fatalf("a: %d sent, %d unsent (the general comment)", sentN, unsent)
	}
	// Messages' record of who holds a's revision counts the copies.
	var holders struct {
		Sends []struct {
			Number int `json:"number"`
		} `json:"sends"`
	}
	f.m.getJSON(t, "/api/projects/"+p+"/mail?document="+a, &holders)
	if len(holders.Sends) != 2 {
		t.Fatalf("a's sends %+v, want both copies", holders.Sends)
	}
}

func TestSendCommentsRefusalsFreezeNothing(t *testing.T) {
	ctx := context.Background()
	f := newCSFixture(t, withProfile(t))
	p := f.project
	a := f.doc(t, f.m, p, "A-201.pdf", "A-201", "A", csSheet(t, "R", 1, 50))
	f.m.addMark(t, p, a, csComment(1, "Fix the set-out", 600, 500))
	plain := f.doc(t, f.m, p, "A-202.pdf", "A-202", "A", csSheet(t, "S", 1, 50))
	to := []string{"arch@studio.example"}
	refused := func(name string, body map[string]any, wantStatus int, wantWords string) {
		t.Helper()
		before := f.blobCount(t)
		status, _, text := f.sendComments(t, body)
		if status != wantStatus || !strings.Contains(text, wantWords) {
			t.Fatalf("%s = %d %q, want %d %q", name, status, text, wantStatus, wantWords)
		}
		if sent, _ := frozen(t, f.m, p, a); sent != 0 {
			t.Fatalf("%s froze %d marks", name, sent)
		}
		if after := f.blobCount(t); after != before {
			t.Fatalf("%s left %d files in the blob store", name, after-before)
		}
	}
	refused("a bad choice", map[string]any{"to": to, "subject": "x", "document_ids": []string{a}, "comments": "all"}, http.StatusBadRequest, "comments is marked or pack")
	refused("no comments", map[string]any{"to": to, "subject": "x", "document_ids": []string{plain}, "comments": "marked"}, http.StatusBadRequest, "None of these documents has comments")

	// A page past the document's last refuses, naming the document.
	past := f.doc(t, f.m, p, "A-203.pdf", "A-203", "A", csSheet(t, "P", 1, 10))
	f.m.addMark(t, p, past, csComment(4, "Off the end", 600, 500))
	refused("a page past the last", map[string]any{"to": to, "subject": "x", "document_ids": []string{a, past}, "comments": "marked"}, http.StatusUnprocessableEntity, "A comment on A-203 is on a page the document does not have")
	if sent, _ := frozen(t, f.m, p, past); sent != 0 {
		t.Fatal("the refused document's marks froze")
	}
	f.m.call(t, http.MethodDelete, marksPath(p, past)+"/"+f.m.marks(t, p, past)[0].ID, nil, http.StatusNoContent, nil)

	// The 10 MB cap counts the copies with the documents; the copy made is not kept.
	big := f.doc(t, f.m, p, "Big.pdf", "BIG", "A", append([]byte("%PDF-1.4 "), make([]byte, 11<<20)...))
	refused("the cap", map[string]any{"to": to, "subject": "x", "document_ids": []string{a, big}, "comments": "pack"}, http.StatusRequestEntityTooLarge, "more than the 10 MB")

	// A queue that fails (an archived project) freezes nothing and keeps no copy.
	if _, err := f.conn.Exec(ctx, `UPDATE projects SET archived_at=now() WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, p); err != nil {
		t.Fatal(err)
	}
	refused("an archived project", map[string]any{"to": to, "subject": "x", "document_ids": []string{a}, "comments": "marked"}, http.StatusConflict, "archived")
	if _, err := f.conn.Exec(ctx, `UPDATE projects SET archived_at=NULL WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, p); err != nil {
		t.Fatal(err)
	}

	// Another org's document is not this project's.
	stranger := f.a.member(t, newUUID(t))
	theirProject := stranger.createProject(t, "Theirs")
	theirs := f.doc(t, stranger, theirProject, "T-1.pdf", "T-1", "A", csSheet(t, "T", 1, 10))
	stranger.addMark(t, theirProject, theirs, csComment(1, "Their comment", 600, 500))
	refused("another org's document", map[string]any{"to": to, "subject": "x", "document_ids": []string{a, theirs}, "comments": "marked"}, http.StatusBadRequest, "not in this project")
	if sent, _ := frozen(t, stranger, theirProject, theirs); sent != 0 {
		t.Fatal("another org's mark froze")
	}

	// A tender sealed until closing is sent to nobody, comments or not.
	sealed := f.doc(t, f.m, p, "Tender.pdf", "TEN-1", "A", csSheet(t, "Q", 1, 10))
	f.m.addMark(t, p, sealed, csComment(1, "Too early", 600, 500))
	var pkg struct {
		ID string `json:"id"`
	}
	f.m.call(t, http.MethodPost, "/api/projects/"+p+"/procurement/rows", []byte(`{"discipline_id":"consultant.town_planner"}`), http.StatusCreated, &pkg)
	if _, err := f.conn.Exec(ctx, `INSERT INTO submissions (org_id,id,project_id,package_id,document_id,filename,status,received_on)
VALUES ($1::uuid,gen_random_uuid(),$2::uuid,$3::uuid,$4::uuid,'Tender.pdf','received',current_date)`, f.m.orgID, p, pkg.ID, sealed); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,closes_set) VALUES ($1::uuid,$2::uuid,$3::uuid,now()+interval '1 day',now()-interval '1 day',true)`, f.m.orgID, p, pkg.ID); err != nil {
		t.Fatal(err)
	}
	refused("a sealed tender", map[string]any{"to": to, "subject": "x", "document_ids": []string{a, sealed}, "comments": "marked"}, http.StatusConflict, "sealed until closing")

	// A mark that moves between the drawing and the queue refuses the queue.
	mk := f.m.marks(t, p, a)[0]
	_, err := f.a.store.QueueOutbound(ctx, f.m.orgID, store.Outbound{ProjectID: p, From: "SiteWise <" + mailTestFrom + ">", To: to, Subject: "x", DocumentIDs: []string{a},
		Freeze: []store.MarkSeal{{ID: mk.ID, Version: mk.Version - 1 + 7}}}, time.Now())
	if !errors.Is(err, store.ErrMarksMoved) {
		t.Fatalf("a moved mark: %v", err)
	}
	if n := f.messages(t); n != 0 {
		t.Fatalf("%d messages queued by refused sends", n)
	}

	// And with it all, one send goes: a's mark alone, frozen on it.
	status, sent, text := f.sendComments(t, map[string]any{"to": to, "subject": "Set-out", "document_ids": []string{a, plain}, "comments": "marked"})
	if status != http.StatusAccepted {
		t.Fatalf("send = %d %s", status, text)
	}
	if got := f.m.marks(t, p, a)[0]; got.SentMessageID != sent.ID {
		t.Fatalf("mark %+v", got)
	}
}

// Sending is off: Send says so and no mark is frozen.
func TestSendCommentsWithMailOff(t *testing.T) {
	f := &sendFixture{mailFixture: newMailFixture(t)} // no sender: sending is off
	doc := f.doc(t, f.m, f.project, "A-1.pdf", "A-1", "A", []byte("%PDF-1.4 a"))
	f.m.addMark(t, f.project, doc, map[string]any{"kind": "comment", "body": "General"})
	raw := jsonBody(map[string]any{"to": []string{"x@y.example"}, "subject": "x", "document_ids": []string{doc}, "comments": "marked"})
	if code, words := f.m.text(t, http.MethodPost, "/api/projects/"+f.project+"/transmittals", raw); code != http.StatusServiceUnavailable || !strings.Contains(words, "not set up") {
		t.Fatalf("send with mail off = %d %q", code, words)
	}
	if sent, _ := frozen(t, f.m, f.project, doc); sent != 0 {
		t.Fatal("a mark froze with mail off")
	}
}

// track raises one letter linked to the message; a letter that cannot be
// raised leaves the send standing and says so.
func TestSendCommentsTracksAReply(t *testing.T) {
	ctx := context.Background()
	f := newCSFixture(t)
	p := f.project
	doc := f.doc(t, f.m, p, "C-1.pdf", "C-1", "A", csSheet(t, "K", 1, 20))
	f.m.addMark(t, p, doc, csComment(1, "Confirm the slab level", 600, 500))
	status, sent, text := f.sendComments(t, map[string]any{"to": []string{"Eng <eng@consult.example>"}, "subject": "Slab level", "note": "Please confirm the level.",
		"document_ids": []string{doc}, "comments": "marked", "track": true})
	if status != http.StatusAccepted || sent.Letter == "" || sent.LetterError != "" {
		t.Fatalf("send = %d %s", status, text)
	}
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	f.m.getJSON(t, "/api/projects/"+p+"/delivery", &view)
	var letters []delivery.Item
	for _, it := range view.Items {
		if it.Kind == delivery.KindLetter {
			letters = append(letters, it)
		}
	}
	if len(letters) != 1 {
		t.Fatalf("%d letters raised", len(letters))
	}
	l := letters[0]
	d := delivery.Letter(l.Content)
	if l.ID != sent.Letter || l.Title != "Slab level" || d.Direction != "out" || d.Body != "Please confirm the level." || delivery.SentMessage(l.Content) != sent.ID || l.TargetDate == nil {
		t.Fatalf("letter %+v details %+v", l, d)
	}

	// The register refuses the letter: the message still goes.
	trigger := "cs_refuse_" + strings.ReplaceAll(newUUID(t), "-", "")
	if _, err := f.conn.Exec(ctx, `CREATE OR REPLACE FUNCTION cs_refuse_letter() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused by the test'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.Exec(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON project_delivery_items FOR EACH ROW WHEN (NEW.project_id = '%s'::uuid) EXECUTE FUNCTION cs_refuse_letter()`, trigger, p)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.conn.Exec(context.Background(), `DROP TRIGGER IF EXISTS `+trigger+` ON project_delivery_items`) })
	f.m.addMark(t, p, doc, csComment(1, "And the step", 900, 700))
	status, again, text := f.sendComments(t, map[string]any{"to": []string{"eng@consult.example"}, "subject": "Step", "document_ids": []string{doc}, "comments": "marked", "track": true})
	if status != http.StatusAccepted || again.Letter != "" || !strings.Contains(again.LetterError, "was not raised") {
		t.Fatalf("send with the letter refused = %d %s", status, text)
	}
	if sentN, unsent := frozen(t, f.m, p, doc); sentN != 2 || unsent != 0 {
		t.Fatalf("%d sent, %d unsent: the send did not stand", sentN, unsent)
	}
}

// Chat's press card names each marked document and the choice, says a reply
// is tracked, and is refused once a comment is added after it was made.
func TestChatSendsCommentsOnAPressCard(t *testing.T) {
	p := newPlanFixture(t)
	doc := p.doc(t, p.m, p.project, "A-101.pdf", "A-101", "A", csSheet(t, "W", 2, 20))
	other := p.doc(t, p.m, p.project, "A-102.pdf", "A-102", "A", csSheet(t, "X", 1, 20))
	p.m.addMark(t, p.project, doc, csComment(2, "Waterproofing lap", 600, 500))
	p.m.addMark(t, p.project, doc, map[string]any{"kind": "comment", "body": "Coordinate with the hydraulic set."})
	send := func() map[string]any {
		return op("mail.send", map[string]any{"to": "arch@studio.example", "subject": "Comments on the waterproofing", "note": "Please see my comments.",
			"documents": []string{doc, other}, "comments": "marked", "track": true})
	}
	ask := "Send my comments on the waterproofing plans to arch@studio.example and track a reply"
	p.next("mail", send())
	card := cardOf(t, p.m.chat(t, p.project, "", ask), "prepared")
	lines := strings.Join(card.Card.Lines, "\n")
	// The general comment is not drawn, so the card does not count it.
	for _, want := range []string{"To: arch@studio.example", "A-101 Rev A: 1 comment", "Left out, no comments: A-102.pdf, revision A", "Commented sheets only", "A reply is tracked in the Register"} {
		if !strings.Contains(lines, want) {
			t.Fatalf("card %q lacks %q", lines, want)
		}
	}
	if strings.Contains(lines, "@") && strings.Count(lines, "Comments: ") > 0 {
		t.Fatalf("the card shows its seal: %q", lines)
	}
	// A comment added after the card was made refuses the press.
	p.m.addMark(t, p.project, doc, csComment(1, "Later", 900, 700))
	path := "/api/projects/" + p.project + "/chat/prepared/" + card.Card.Prepared + "/apply"
	if status, body := p.m.text(t, http.MethodPost, path, []byte(`{}`)); status != http.StatusConflict || !strings.Contains(body, "changed since") {
		t.Fatalf("a stale press = %d %s", status, body)
	}
	// So does one removed.
	p.next("mail", send())
	card = cardOf(t, p.m.chat(t, p.project, "", ask), "prepared")
	if !strings.Contains(strings.Join(card.Card.Lines, "\n"), "A-101 Rev A: 2 comments") {
		t.Fatalf("card %q", card.Card.Lines)
	}
	last := p.m.marks(t, p.project, doc)
	p.m.call(t, http.MethodDelete, marksPath(p.project, doc)+"/"+last[len(last)-1].ID, nil, http.StatusNoContent, nil)
	if status, body := p.m.text(t, http.MethodPost, "/api/projects/"+p.project+"/chat/prepared/"+card.Card.Prepared+"/apply", []byte(`{}`)); status != http.StatusConflict || !strings.Contains(body, "changed since") {
		t.Fatalf("a press after a removal = %d %s", status, body)
	}
	if n := p.messages(t); n != 0 {
		t.Fatalf("%d messages went before a good press", n)
	}
	// A card as things stand, pressed, sends and freezes the comments.
	p.next("mail", send())
	card = cardOf(t, p.m.chat(t, p.project, "", ask), "prepared")
	p.m.call(t, http.MethodPost, "/api/projects/"+p.project+"/chat/prepared/"+card.Card.Prepared+"/apply", []byte(`{}`), http.StatusOK, nil)
	if n := p.messages(t); n != 1 {
		t.Fatalf("%d messages after the press", n)
	}
	// The press froze exactly what the card counted: the placed comments,
	// not the general one.
	for _, mk := range p.m.marks(t, p.project, doc) {
		if (mk.SentMessageID == "") != (mk.Page == nil) {
			t.Fatalf("mark %+v after the press", mk)
		}
	}
	if it := p.register(t); len(it) != 1 || it[0].Kind != delivery.KindLetter {
		t.Fatalf("register after a tracked press: %+v", it)
	}
}

// TestCommentsSendBudgets holds comments_copy (one A1 sheet with 20
// comments, to the stored copy) and comments_send (five marked A1 sheets,
// press to the 202) on the local test database. Mail leaves through a sink.
func TestCommentsSendBudgets(t *testing.T) {
	if testing.Short() {
		t.Skip("budget fixture")
	}
	ctx := context.Background()
	f := newCSFixture(t)
	budgets, err := latency.LoadBudgets(filepath.Join("..", "..", "bench", "budgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	n := budgets.MinSamples
	samples := map[string][]int64{}
	timed := func(path string, run func()) {
		start := time.Now()
		run()
		samples[path] = append(samples[path], time.Since(start).Microseconds())
	}
	// 40,000 strokes is a busy CAD sheet's linework (about 400 KB here).
	sheet := csSheet(t, "BUDGET", 1, 40000)
	t.Logf("the A1 sheet is %d bytes", len(sheet))
	comment := func(i, j int) map[string]any {
		return csComment(1, fmt.Sprintf("Comment %d on sheet %d: check the set-out", j, i), float64(200+(j%5)*420), float64(200+(j/5)*330))
	}
	for i := 0; i < n; i++ {
		var marks []markup.Mark
		for j := 0; j < 20; j++ {
			c := comment(i, j)
			shape, _ := json.Marshal(c["shape"])
			marks = append(marks, markup.Mark{Page: 1, Kind: "comment", Shape: shape, Body: c["body"].(string), Colour: "red", Number: j + 1})
		}
		timed("comments_copy", func() {
			out, err := markup.Build(ctx, sheet, marks, true)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.store.Put(ctx, bytes.NewReader(out)); err != nil {
				t.Fatal(err)
			}
		})
	}
	var docs []string
	for i := 0; i < 5; i++ {
		docs = append(docs, f.doc(t, f.m, f.project, fmt.Sprintf("A-%d.pdf", 300+i), fmt.Sprintf("A-%d", 300+i), "A", csSheet(t, fmt.Sprintf("S%d", i), 1, 40000)))
	}
	for i := 0; i < n; i++ {
		for _, d := range docs {
			for j := 0; j < 4; j++ {
				f.m.addMark(t, f.project, d, comment(i, j))
			}
		}
		timed("comments_send", func() {
			status, _, text := f.sendComments(t, map[string]any{"to": []string{"arch@studio.example"}, "subject": fmt.Sprintf("Comments %d", i), "document_ids": docs, "comments": "marked"})
			if status != http.StatusAccepted {
				t.Fatalf("send = %d %s", status, text)
			}
		})
	}
	var scoped latency.Budgets
	scoped.MinSamples = budgets.MinSamples
	for _, p := range budgets.Paths {
		if _, ok := samples[p.Name]; ok {
			scoped.Paths = append(scoped.Paths, p)
		}
	}
	if len(scoped.Paths) != 2 {
		t.Fatalf("budgets.json has %d of the two rows", len(scoped.Paths))
	}
	for _, p := range scoped.Paths {
		p50, _ := latency.Percentile(samples[p.Name], 0.5)
		p90, _ := latency.Percentile(samples[p.Name], 0.9)
		t.Logf("%s: %d samples, p50 %d us, p90 %d us (budget %d / %d)", p.Name, len(samples[p.Name]), p50, p90, p.P50US, p.P90US)
	}
	if code, report := latency.Gate(scoped, samples, true); code != 0 {
		t.Fatal(report)
	}
}
