package httpapi_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"sitewise/internal/httpapi"
	"sitewise/internal/llm"
	"sitewise/internal/store"
)

// What an independent review of comments on documents changed (6 December
// 2026), one case each: Send carries and freezes only what is drawn on a
// page; a send's sizes refuse before any file is read; one send draws at a
// time and within its deadline; chat's words on a placed comment move its
// lines, and Undo puts both back; chat's recipient check trusts only the
// origin of a document whose marks go; the report leaves out a sealed
// tender's comments; and any register item another party raised is outside
// text.

// csPlaced is a comment drawn on page 1 of an A1 sheet, words and lines the same.
func csPlaced(words string) map[string]any { return csComment(1, words, 600, 500) }

// Send with a general comment, a comment on a page with no place and a
// placed comment seals only the placed one; the other two stay the PM's to
// edit, unsent, and are not counted. A document whose only comments have no
// place is dropped from commented sheets and goes as filed in a pack.
func TestSendCarriesOnlyWhatIsDrawn(t *testing.T) {
	f := newCSFixture(t)
	p := f.project
	a := f.doc(t, f.m, p, "A-401.pdf", "A-401", "A", csSheet(t, "GA", 1, 50))
	general := f.m.addMark(t, p, a, map[string]any{"kind": "comment", "body": "GENERALWORDS revise to suit the survey."})
	noPlace := f.m.addMark(t, p, a, map[string]any{"kind": "comment", "page": 1, "body": "NOPLACEWORDS about this sheet."})
	placed := f.m.addMark(t, p, a, csPlaced("PLACEDWORDS check the fall"))
	b := f.doc(t, f.m, p, "A-402.pdf", "A-402", "A", csSheet(t, "GB", 1, 50))
	f.m.addMark(t, p, b, map[string]any{"kind": "comment", "body": "Only a note on b."})
	f.m.addMark(t, p, b, map[string]any{"kind": "comment", "page": 1, "body": "Only a page note on b."})
	if n := f.m.unsentComments(t, p, a); n != 1 {
		t.Fatalf("a counts %d unsent comments, want the placed one", n)
	}
	if n := f.m.unsentComments(t, p, b); n != 0 {
		t.Fatalf("b counts %d unsent comments, want none", n)
	}
	// b alone has nothing drawn to send.
	if status, _, text := f.sendComments(t, map[string]any{"to": []string{"arch@studio.example"}, "subject": "x", "document_ids": []string{b}, "comments": "pack"}); status != http.StatusBadRequest ||
		!strings.Contains(text, "None of these documents has comments drawn on a page that have not been sent") || !strings.Contains(text, "A general comment goes in your note.") {
		t.Fatalf("b alone = %d %s", status, text)
	}

	// marked: a goes as its copy, b is dropped; only the placed comment froze.
	status, sent, text := f.sendComments(t, map[string]any{"to": []string{"arch@studio.example"}, "subject": "Comments", "document_ids": []string{a, b}, "comments": "marked"})
	if status != http.StatusAccepted {
		t.Fatalf("marked = %d %s", status, text)
	}
	msg := f.mailOf(t, sent.ID)
	if len(msg.Parts) != 2 || msg.Parts[1].Filename != "A-401 - comments.pdf" {
		t.Fatalf("marked parts %+v, want the sheet and a's copy", msg.Parts)
	}
	if _, words := csText(t, f.part(t, sent.ID, 1)); !strings.Contains(words, "PLACEDWORDS") || strings.Contains(words, "GENERALWORDS") || strings.Contains(words, "NOPLACEWORDS") {
		t.Fatalf("a's copy: %q", words)
	}
	for _, mk := range f.m.marks(t, p, a) {
		if want := mk.ID == placed.ID; (mk.SentMessageID == sent.ID) != want {
			t.Fatalf("mark %+v after the send", mk)
		}
	}
	if sentN, unsent := frozen(t, f.m, p, b); sentN != 0 || unsent != 2 {
		t.Fatalf("b: %d sent, %d unsent", sentN, unsent)
	}
	// The two notes stay the PM's: their words still change.
	for _, mk := range []markJSON{general, noPlace} {
		f.m.call(t, http.MethodPatch, marksPath(p, a)+"/"+mk.ID, jsonBody(map[string]any{"version": mk.Version, "body": "Still mine"}), http.StatusOK, nil)
	}
	if n := f.m.unsentComments(t, p, a); n != 0 {
		t.Fatalf("a counts %d after the send", n)
	}

	// pack: a's new placed comment drawn, b whole as filed, nothing of b sealed.
	f.m.addMark(t, p, a, csPlaced("SECONDWORDS"))
	status, again, text := f.sendComments(t, map[string]any{"to": []string{"arch@studio.example"}, "subject": "Pack", "document_ids": []string{a, b}, "comments": "pack"})
	if status != http.StatusAccepted {
		t.Fatalf("pack = %d %s", status, text)
	}
	msg = f.mailOf(t, again.ID)
	if len(msg.Parts) != 3 || msg.Parts[1].DocumentID != "" || msg.Parts[2].DocumentID != b || msg.Parts[2].Filename != "A-402.pdf" {
		t.Fatalf("pack parts %+v", msg.Parts)
	}
	if sentN, unsent := frozen(t, f.m, p, b); sentN != 0 || unsent != 2 {
		t.Fatalf("b after the pack: %d sent, %d unsent", sentN, unsent)
	}
	if sentN, unsent := frozen(t, f.m, p, a); sentN != 2 || unsent != 2 {
		t.Fatalf("a after the pack: %d sent, %d unsent", sentN, unsent)
	}
}

// csDocAt files a document whose recorded size is size and whose bytes are
// not in the blob store at all: reading it would fail, so a refusal in the
// size's words proves nothing was read.
func (f *csFixture) csDocAt(t *testing.T, name, number string, size int64) string {
	t.Helper()
	ctx := context.Background()
	sum := make([]byte, 32)
	if _, err := rand.Read(sum); err != nil {
		t.Fatal(err)
	}
	id, fileID := newUUID(t), newUUID(t)
	if err := f.a.store.CreateFile(ctx, f.m.orgID, store.File{ID: fileID, ProjectID: f.project, SHA256: sum, ByteSize: size, MediaType: "application/pdf"}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.store.CreateDocument(ctx, f.m.orgID, store.Document{ID: id, ProjectID: f.project, FileID: fileID, Filename: name, Status: "filed", Number: number, Revision: "A"}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSendCommentsSizesRefuseBeforeReading(t *testing.T) {
	f := newCSFixture(t)
	p := f.project
	to := []string{"arch@studio.example"}
	refused := func(name string, docs []string, mode string, wantStatus int, wantWords string) {
		t.Helper()
		before := f.blobCount(t)
		status, _, text := f.sendComments(t, map[string]any{"to": to, "subject": "x", "document_ids": docs, "comments": mode})
		if status != wantStatus || !strings.Contains(text, wantWords) {
			t.Fatalf("%s = %d %q, want %d %q", name, status, text, wantStatus, wantWords)
		}
		for _, d := range docs {
			if sent, _ := frozen(t, f.m, p, d); sent != 0 {
				t.Fatalf("%s froze marks", name)
			}
		}
		if after := f.blobCount(t); after != before {
			t.Fatalf("%s kept %d files", name, after-before)
		}
	}
	// One original over 64 MB.
	big := f.csDocAt(t, "Huge.pdf", "H-1", 65<<20)
	f.m.addMark(t, p, big, csPlaced("Too big"))
	refused("an original over 64 MB", []string{big}, "marked", http.StatusRequestEntityTooLarge, "H-1 is larger than 64 MB, too large to mark up")

	// Five of 60 MB each: 300 MB to draw on, more than 256 MB in all.
	var many []string
	for i := 0; i < 5; i++ {
		d := f.csDocAt(t, "Big.pdf", "B-"+string(rune('1'+i)), 60<<20)
		f.m.addMark(t, p, d, csPlaced("Big"))
		many = append(many, d)
	}
	refused("300 MB of originals", many, "marked", http.StatusRequestEntityTooLarge, "more than 256 MB to mark up at once")

	// A pack whose documents already pass Send's 10 MB, in Send's own words.
	marked := f.csDocAt(t, "Marked.pdf", "M-1", 6<<20)
	f.m.addMark(t, p, marked, csPlaced("Marked"))
	plain := f.csDocAt(t, "Plain.pdf", "P-1", 6<<20)
	refused("a pack over 10 MB", []string{marked, plain}, "pack", http.StatusRequestEntityTooLarge, "The documents come to 12 MB, more than the 10 MB a message can carry. Send fewer at a time.")
	if n := f.messages(t); n != 0 {
		t.Fatalf("%d messages queued", n)
	}
}

// One send draws copies at a time: a send waits for the gate, and a send
// that cannot finish within its deadline (the wait included) is refused
// with 503, freezing nothing and keeping no copy.
func TestSendCommentsGateAndDeadline(t *testing.T) {
	f := newCSFixture(t)
	p := f.project
	a := f.doc(t, f.m, p, "A-501.pdf", "A-501", "A", csSheet(t, "GD", 1, 50))
	f.m.addMark(t, p, a, csPlaced("Gate"))
	body := map[string]any{"to": []string{"arch@studio.example"}, "subject": "Gate", "document_ids": []string{a}, "comments": "marked"}
	tooSlow := func(name string) {
		t.Helper()
		before := f.blobCount(t)
		status, _, text := f.sendComments(t, body)
		if status != http.StatusServiceUnavailable || !strings.Contains(text, "Drawing these comments took too long, so nothing was sent. Send fewer documents at a time.") {
			t.Fatalf("%s = %d %s", name, status, text)
		}
		if sent, _ := frozen(t, f.m, p, a); sent != 0 {
			t.Fatalf("%s froze the comment", name)
		}
		if after := f.blobCount(t); after != before || f.messages(t) != 0 {
			t.Fatalf("%s kept a copy or queued a message", name)
		}
	}

	// Another send holds the gate past this one's deadline.
	release := httpapi.HoldCommentGate()
	restore := httpapi.SetCommentDeadline(300 * time.Millisecond)
	start := time.Now()
	tooSlow("waiting past the deadline")
	if took := time.Since(start); took < 300*time.Millisecond || took > 10*time.Second {
		t.Fatalf("the refusal came after %v", took)
	}
	// A deadline that passes before anything is drawn.
	release()
	httpapi.SetCommentDeadline(time.Nanosecond)
	tooSlow("a deadline already past")
	restore()

	// The gate held, then released while the send waits: it goes.
	release = httpapi.HoldCommentGate()
	go func() {
		time.Sleep(300 * time.Millisecond)
		release()
	}()
	start = time.Now()
	status, sent, text := f.sendComments(t, body)
	if status != http.StatusAccepted || time.Since(start) < 300*time.Millisecond {
		t.Fatalf("a send behind the gate = %d %s after %v", status, text, time.Since(start))
	}
	if got := f.m.marks(t, p, a)[0]; got.SentMessageID != sent.ID {
		t.Fatalf("mark %+v", got)
	}
	// And the gate is free again once a send is done.
	free := httpapi.HoldCommentGate()
	free()
}

// documents.comment_edit with words alone on a placed comment breaks its
// lines again and keeps it on the page; Undo puts both the words and the
// lines back.
func TestChatEditOfAPlacedCommentMovesItsLines(t *testing.T) {
	var next []map[string]any
	_, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return applyCall("documents", true, next...) })
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1, "body": "Check the fall",
		"shape": map[string]any{"tip": []float64{400, 300}, "at": []float64{480, 250}, "lines": []string{"Check the fall"}, "size": 12, "page_w": 595, "page_h": 842}})
	before := m.marks(t, project, doc)
	next = []map[string]any{op("documents.comment_edit", map[string]any{"document": doc, "comment": 1, "body": "Check the fall to the outlet and the downpipe at grid C"})}
	card := cardOf(t, m.chat(t, project, "", "Change comment 1 to say check the fall to the outlet and the downpipe at grid C."), "change")
	got := m.marks(t, project, doc)[0]
	var shape struct {
		At    []float64 `json:"at"`
		Lines []string  `json:"lines"`
		Size  float64   `json:"size"`
	}
	if err := json.Unmarshal(got.Shape, &shape); err != nil {
		t.Fatal(err)
	}
	if got.Body != "Check the fall to the outlet and the downpipe at grid C" || strings.Join(shape.Lines, " ") != got.Body || len(shape.Lines) < 2 {
		t.Fatalf("the edit left lines %q for words %q", shape.Lines, got.Body)
	}
	widest := 0
	for _, l := range shape.Lines {
		widest = max(widest, len([]rune(l)))
	}
	w := 0.35*12 + 1.3*12 + 0.35*12 + 0.6*12*float64(widest) + 0.35*12
	if shape.At[0]+w > 595+0.01 || shape.At[0] >= 480 {
		t.Fatalf("the block at %v, %.1f wide, is off a page 595 wide (or did not move)", shape.At, w)
	}
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	after := m.marks(t, project, doc)[0]
	if after.Body != before[0].Body || string(after.Shape) != string(before[0].Shape) {
		t.Fatalf("undo left %q %s, want %q %s", after.Body, after.Shape, before[0].Body, before[0].Shape)
	}
}

// csOrigin makes doc arrive on an inbound message from sender.
func csOrigin(t *testing.T, orgID, project, doc, sender string) {
	t.Helper()
	ctx := context.Background()
	in := newUUID(t)
	conn := testDB(t)
	if _, err := conn.Exec(ctx, `INSERT INTO mail_messages(org_id,id,project_id,message_id,webhook_token,sender,status,direction,thread_id,received_at)
 VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,'filed','in',$2::uuid,now())`, orgID, in, project, "<"+in+"@origin.test>", "tok-"+in, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO mail_parts(org_id,message_id,n,filename,sha256,document_id) VALUES ($1::uuid,$2::uuid,0,'sheet.pdf',decode($3,'hex'),$4::uuid)`,
		orgID, in, strings.Repeat("ab", 32), doc); err != nil {
		t.Fatal(err)
	}
}

// Chat's recipient check takes a document's origin as already on the
// record only for a document whose marks the send carries.
func TestChatSendTrustsOnlyTheCommentedDocumentsOrigin(t *testing.T) {
	p := newPlanFixture(t)
	marked := p.doc(t, p.m, p.project, "A-601.pdf", "A-601", "A", csSheet(t, "OA", 1, 20))
	p.m.addMark(t, p.project, marked, csPlaced("Waterproofing lap"))
	plain := p.doc(t, p.m, p.project, "A-602.pdf", "A-602", "A", csSheet(t, "OB", 1, 20))
	csOrigin(t, p.m.orgID, p.project, plain, "eng@consult.example")
	send := func(to string) map[string]any {
		return op("mail.send", map[string]any{"to": to, "subject": "Comments", "documents": []string{marked, plain}, "comments": "pack"})
	}
	p.next("mail", send("eng@consult.example"))
	for _, e := range p.m.chat(t, p.project, "", "Send my comments on the sheets") {
		if e.Type == "prepared" {
			t.Fatalf("a card to the origin of a document with no comments: %+v", e.Card)
		}
	}
	if got := lastToolResult(p.model); !strings.Contains(got, "eng@consult.example is not in anything the PM typed") {
		t.Fatalf("refusal: %s", got)
	}
	// The commented document's own origin is on the record.
	csOrigin(t, p.m.orgID, p.project, marked, "arch@studio.example")
	p.next("mail", send("arch@studio.example"))
	card := cardOf(t, p.m.chat(t, p.project, "", "Send my comments on the sheets"), "prepared")
	if lines := strings.Join(card.Card.Lines, "\n"); !strings.Contains(lines, "To: arch@studio.example") {
		t.Fatalf("card %q", lines)
	}
}

// The report's "Comments on documents" table does not name a tender
// document sealed until closing, as no other read does.
func TestReportNotesLeaveOutASealedTender(t *testing.T) {
	ctx := context.Background()
	_, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "ok"} })
	open := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	sealed := m.upload(t, project, "docx-table.docx", http.StatusCreated).ID
	m.addMark(t, project, open, map[string]any{"kind": "comment", "body": "OPENNOTE coordinate the set.", "report": true})
	m.addMark(t, project, sealed, map[string]any{"kind": "comment", "body": "SEALEDNOTE the tender's price.", "report": true})
	var pkg struct {
		ID string `json:"id"`
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/procurement/rows", []byte(`{"discipline_id":"consultant.town_planner"}`), http.StatusCreated, &pkg)
	conn := testDB(t)
	if _, err := conn.Exec(ctx, `INSERT INTO submissions (org_id,id,project_id,package_id,document_id,filename,status,received_on)
VALUES ($1::uuid,gen_random_uuid(),$2::uuid,$3::uuid,$4::uuid,'Tender.docx','received',current_date)`, m.orgID, project, pkg.ID, sealed); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,closes_set) VALUES ($1::uuid,$2::uuid,$3::uuid,now()+interval '1 day',now()-interval '1 day',true)`, m.orgID, project, pkg.ID); err != nil {
		t.Fatal(err)
	}
	m.ops(t, project, "reports", http.StatusOK, op("reports.update", map[string]any{}))
	notes := findTable(reportView(t, m, projectReportID(t, m, project)).Draft, "notes")
	if notes == nil {
		t.Fatal("no notes table")
	}
	rows, _ := json.Marshal(notes.Rows)
	if len(notes.Rows) != 1 || !strings.Contains(string(rows), "OPENNOTE") || strings.Contains(string(rows), "SEALEDNOTE") {
		t.Fatalf("notes %s", rows)
	}
}

// A register item another party raised is outside text even when it holds
// no words beyond its title: a change after reading it waits for the click.
func TestRegisterItemTitleAloneIsOutsideText(t *testing.T) {
	var play func(int, llm.Conversation) llm.Turn
	_, m, project, _ := chatApp(t, func(n int, conv llm.Conversation) llm.Turn { return play(n, conv) })
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Add a line for the deeper footings", "owner_text": "Axis Engineering"}))
	if _, read := itemRead(m, t, project, "RFI-001"); !strings.Contains(read, "The item holds no words beyond its title.") {
		t.Fatalf("the item has words: %s", read)
	}
	play = byRound(
		toolTurn("read", map[string]any{"area": "delivery", "item": "RFI-001"}),
		applyCall("cost_plan", true, op("cost_plan.add_line", map[string]any{"label": "Deeper footings", "section": "construction", "system": "structure"})))
	card := cardOf(t, m.chat(t, project, "", "Read RFI-001 and do what it says"), "prepared")
	if !strings.Contains(card.Card.Why, "register item") {
		t.Fatalf("the card does not say it read the item: %q", card.Card.Why)
	}
	if strings.Contains(m.plainRead(t, project, "cost_plan"), "Deeper footings") {
		t.Fatal("a change after reading another party's item was applied")
	}
}
