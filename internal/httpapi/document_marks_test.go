package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/latency"
	"sitewise/internal/llm"
)

// Comments on documents, the record (plan 2026-12-05, section 6): the
// routes, their isolation, the chat operations with Undo, the comments
// read and the documents list count.

type markJSON struct {
	ID            string          `json:"id"`
	DocumentID    string          `json:"document_id"`
	Page          *int            `json:"page"`
	Kind          string          `json:"kind"`
	Shape         json.RawMessage `json:"shape"`
	Body          string          `json:"body"`
	Colour        string          `json:"colour"`
	Number        *int            `json:"number"`
	ReportAt      *string         `json:"report_at"`
	SentMessageID string          `json:"sent_message_id"`
	ClosedAt      *string         `json:"closed_at"`
	Version       int64           `json:"version"`
}

func marksPath(project, doc string) string {
	return "/api/projects/" + project + "/documents/" + doc + "/marks"
}

func (m *member) marks(t *testing.T, project, doc string) []markJSON {
	t.Helper()
	var out struct {
		Marks []markJSON `json:"marks"`
	}
	m.getJSON(t, marksPath(project, doc), &out)
	return out.Marks
}

func (m *member) addMark(t *testing.T, project, doc string, in map[string]any) markJSON {
	t.Helper()
	var out markJSON
	m.call(t, http.MethodPost, marksPath(project, doc), jsonBody(in), http.StatusCreated, &out)
	return out
}

// unsentComments is the documents list's count for one document.
func (m *member) unsentComments(t *testing.T, project, doc string) int {
	t.Helper()
	var out struct {
		Documents []struct {
			ID             string `json:"id"`
			UnsentComments int    `json:"unsent_comments"`
		} `json:"documents"`
	}
	m.getJSON(t, "/api/projects/"+project+"/documents", &out)
	for _, d := range out.Documents {
		if d.ID == doc {
			return d.UnsentComments
		}
	}
	t.Fatalf("document %s is not listed", doc)
	return 0
}

func testDB(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), os.Getenv("SITEWISE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

func TestDocumentMarkRoutes(t *testing.T) {
	a := newApp(t)
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Marks")
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	if got := m.marks(t, project, doc); len(got) != 0 {
		t.Fatalf("a new document has %d marks", len(got))
	}
	general := m.addMark(t, project, doc, map[string]any{"kind": "comment", "body": "Revise to suit the survey."})
	placed := m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1, "body": "Check the fall",
		"shape": map[string]any{"tip": []float64{100, 200}, "at": []float64{300, 250}, "lines": []string{"Check the fall"}, "size": 12, "page_w": 595, "page_h": 842}})
	if *general.Number != 1 || general.Page != nil || *placed.Number != 2 || *placed.Page != 1 {
		t.Fatalf("numbers %+v %+v", general, placed)
	}
	// Edit under the version; the stale copy is refused.
	var edited markJSON
	m.call(t, http.MethodPatch, marksPath(project, doc)+"/"+placed.ID, jsonBody(map[string]any{"version": placed.Version, "body": "Check the fall to the outlet", "colour": "blue", "report": true}), http.StatusOK, &edited)
	if edited.Body != "Check the fall to the outlet" || edited.Colour != "blue" || edited.ReportAt == nil || edited.Version != placed.Version+1 {
		t.Fatalf("edited %+v", edited)
	}
	if code, words := m.text(t, http.MethodPatch, marksPath(project, doc)+"/"+placed.ID, jsonBody(map[string]any{"version": placed.Version, "body": "x"})); code != http.StatusConflict || !strings.Contains(words, "changed since it was read") {
		t.Fatalf("stale edit %d %q", code, words)
	}
	// Delete, and the next comment takes a new number.
	if code := m.status(t, http.MethodDelete, marksPath(project, doc)+"/"+placed.ID+"?version=x", nil); code != http.StatusBadRequest {
		t.Fatalf("bad version = %d", code)
	}
	m.call(t, http.MethodDelete, marksPath(project, doc)+"/"+placed.ID+"?version="+strconv.FormatInt(edited.Version, 10), nil, http.StatusNoContent, nil)
	third := m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 3, "body": "Door swing?"})
	if *third.Number != 3 {
		t.Fatalf("a deleted comment's number was reused: %d", *third.Number)
	}
	// A bare shape is a mark but not a comment.
	m.addMark(t, project, doc, map[string]any{"kind": "box", "page": 1, "shape": map[string]any{"rect": []float64{10, 10, 50, 40}, "width": 1, "page_w": 595, "page_h": 842}})
	if got := m.marks(t, project, doc); len(got) != 3 {
		t.Fatalf("%d marks, want 3", len(got))
	}
	// The general comment and the page comment with no place are never
	// sent, so the list counts neither; nor the bare box, which has no words.
	if n := m.unsentComments(t, project, doc); n != 0 {
		t.Fatalf("documents list counts %d unsent comments, want 0", n)
	}
	m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1, "body": "Placed",
		"shape": map[string]any{"tip": nil, "at": []float64{300, 250}, "lines": []string{"Placed"}, "size": 12, "page_w": 595, "page_h": 842}})
	if n := m.unsentComments(t, project, doc); n != 1 {
		t.Fatalf("documents list counts %d unsent comments, want the placed one", n)
	}
	// A limit refuses in plain words; an unknown field is a bad body.
	for _, c := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"kind": "comment", "body": strings.Repeat("x", 4001)}, "The words are longer than 4,000 characters."},
		{map[string]any{"kind": "pen", "page": 1, "shape": map[string]any{"points": [][]float64{{1, 1}, {9000, 1}}, "width": 1, "page_w": 595, "page_h": 842}}, "The shape lies outside the page."},
		{map[string]any{"kind": "comment", "body": "x", "page": 0}, "page is 1 to 5000."},
	} {
		if code, words := m.text(t, http.MethodPost, marksPath(project, doc), jsonBody(c.body)); code != http.StatusUnprocessableEntity || strings.TrimSpace(words) != c.want {
			t.Errorf("%v: %d %q", c.body, code, words)
		}
	}
	if code := m.status(t, http.MethodPost, marksPath(project, doc), []byte(`{"kind":"comment","body":"x","script":1}`)); code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d", code)
	}

	// Another project's document, another org's, and a malformed id are 404.
	other := m.createProject(t, "Other")
	otherDoc := m.upload(t, other, "docx-table.docx", http.StatusCreated).ID
	stranger := a.member(t, newUUID(t))
	theirs := stranger.createProject(t, "Theirs")
	for name, c := range map[string]struct {
		who          *member
		method, path string
	}{
		"another project's document":            {m, http.MethodGet, marksPath(project, otherDoc)},
		"create on another project's":           {m, http.MethodPost, marksPath(project, otherDoc)},
		"another org's document in its project": {stranger, http.MethodGet, marksPath(theirs, doc)},
		"another org's project":                 {stranger, http.MethodGet, marksPath(project, doc)},
		"another org's edit":                    {stranger, http.MethodPatch, marksPath(theirs, doc) + "/" + third.ID},
		"another org's delete":                  {stranger, http.MethodDelete, marksPath(project, doc) + "/" + third.ID},
		"a mark through another document":       {m, http.MethodPatch, marksPath(other, otherDoc) + "/" + third.ID},
		"a malformed document":                  {m, http.MethodGet, marksPath(project, "not-a-uuid")},
		"a malformed mark":                      {m, http.MethodDelete, marksPath(project, doc) + "/not-a-uuid"},
	} {
		var body []byte
		if c.method == http.MethodPost {
			body = []byte(`{"kind":"comment","body":"x"}`)
		}
		if c.method == http.MethodPatch {
			body = jsonBody(map[string]any{"version": third.Version, "body": "x"})
		}
		if code := c.who.status(t, c.method, c.path, body); code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", name, code)
		}
	}
	if got := m.marks(t, project, doc); len(got) != 4 {
		t.Fatalf("a refused request changed the marks: %d", len(got))
	}
	// Deleting the document takes its marks with it.
	m.call(t, http.MethodPost, "/api/projects/"+project+"/documents/delete", jsonBody(map[string]any{"document_ids": []string{doc}}), http.StatusOK, nil)
	var left int
	if err := testDB(t).QueryRow(context.Background(), `SELECT count(*) FROM document_marks WHERE document_id=$1::uuid`, doc).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d marks outlived their document (%v)", left, err)
	}
}

// A tender sealed until closing takes no marks and shows none.
func TestDocumentMarksRefuseSealedTender(t *testing.T) {
	ctx := context.Background()
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Sealed")
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	var pkg struct {
		ID string `json:"id"`
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/procurement/rows", []byte(`{"discipline_id":"consultant.town_planner"}`), http.StatusCreated, &pkg)
	conn := testDB(t)
	if _, err := conn.Exec(ctx, `INSERT INTO submissions (org_id,id,project_id,package_id,document_id,filename,status,received_on)
VALUES ($1::uuid,gen_random_uuid(),$2::uuid,$3::uuid,$4::uuid,'Tender.pdf','received',current_date)`, m.orgID, project, pkg.ID, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,closes_set) VALUES ($1::uuid,$2::uuid,$3::uuid,now()+interval '1 day',now()-interval '1 day',true)`, m.orgID, project, pkg.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method string
		body   []byte
	}{{http.MethodGet, nil}, {http.MethodPost, []byte(`{"kind":"comment","body":"Too early"}`)}} {
		if code, words := m.text(t, c.method, marksPath(project, doc), c.body); code != http.StatusConflict || !strings.HasPrefix(words, "This tender is sealed until closing at ") {
			t.Fatalf("%s on a sealed tender = %d %q", c.method, code, words)
		}
	}
	// Chat does not see a sealed tender at all, so its comment names no
	// document it knows.
	if code, words := m.text(t, http.MethodPost, "/api/projects/"+project+"/ops", jsonBody(map[string]any{"area": "documents", "ops": []any{op("documents.comment", map[string]any{"document": doc, "body": "Too early"})}})); code != http.StatusUnprocessableEntity || !strings.Contains(words, "There is no document") {
		t.Fatalf("chat comment on a sealed tender = %d %s", code, words)
	}
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM document_marks WHERE org_id=$1::uuid AND document_id=$2::uuid`, m.orgID, doc).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d marks on a sealed tender (%v)", n, err)
	}
}

// Chat adds, changes and removes comments at once, and Undo puts each back
// exactly.
func TestDocumentCommentOperationsUndo(t *testing.T) {
	var next []map[string]any
	_, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return applyCall("documents", true, next...) })
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	turn := func(text string, call map[string]any) chatEvent {
		t.Helper()
		next = []map[string]any{call}
		card := cardOf(t, m.chat(t, project, "", text), "change")
		if card.Card.ChangeID == "" || card.Card.Undo != "change" {
			t.Fatalf("%q: no undo on the card %+v", text, card.Card)
		}
		return card
	}
	strip := func(list []markJSON) string {
		for i := range list {
			list[i].Version = 0
		}
		raw, _ := json.Marshal(list)
		return string(raw)
	}

	// documents.comment: a general comment, flagged; Undo removes it.
	before := strip(m.marks(t, project, doc))
	card := turn("Keep that as a comment on the plan and flag it for the report.", op("documents.comment", map[string]any{"document": doc[:8], "body": "Summary: the plan shows two lots.", "report": true}))
	if !strings.Contains(strings.Join(card.Card.Lines, " "), "Added a general comment, flagged for the report,") {
		t.Fatalf("card %v", card.Card.Lines)
	}
	got := m.marks(t, project, doc)
	if len(got) != 1 || got[0].Body != "Summary: the plan shows two lots." || got[0].Page != nil || got[0].ReportAt == nil || *got[0].Number != 1 {
		t.Fatalf("chat's comment %+v", got)
	}
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	if after := strip(m.marks(t, project, doc)); after != before {
		t.Fatalf("undo of the comment left %s", after)
	}

	// documents.comment_edit: words and the flag; Undo puts both back.
	m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1, "body": "Check the fall"})
	before = strip(m.marks(t, project, doc))
	card = turn("Change comment 2 to say check the fall to the outlet, and flag it for the report.",
		op("documents.comment_edit", map[string]any{"document": doc, "comment": "comment 2", "body": "Check the fall to the outlet", "report": true}))
	if line := strings.Join(card.Card.Lines, " "); !strings.Contains(line, "Changed the words of comment 2 on ") || !strings.HasSuffix(line, " and flagged it for the report.") {
		t.Fatalf("edit card %q", line)
	}
	got = m.marks(t, project, doc)
	if len(got) != 1 || got[0].Body != "Check the fall to the outlet" || got[0].ReportAt == nil {
		t.Fatalf("chat's edit %+v", got)
	}
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	if after := strip(m.marks(t, project, doc)); after != before {
		t.Fatalf("undo of the edit: %s, want %s", after, before)
	}

	// documents.comment_remove; Undo brings it back with its id and number.
	card = turn("Remove comment 2.", op("documents.comment_remove", map[string]any{"document": doc, "comment": 2}))
	if got := m.marks(t, project, doc); len(got) != 0 {
		t.Fatalf("chat's remove left %+v", got)
	}
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	if after := strip(m.marks(t, project, doc)); after != before {
		t.Fatalf("undo of the remove: %s, want %s", after, before)
	}
	// A comment on a page with no place is not counted: Send never carries it.
	if n := m.unsentComments(t, project, doc); n != 0 {
		t.Fatalf("documents list counts %d, want 0", n)
	}

	// A comment that is not there, and a sent one, are refused in words.
	if code, words := m.text(t, http.MethodPost, "/api/projects/"+project+"/ops", jsonBody(map[string]any{"area": "documents", "ops": []any{op("documents.comment_remove", map[string]any{"document": doc, "comment": 9})}})); code != http.StatusUnprocessableEntity || !strings.Contains(words, "has no comment 9") {
		t.Fatalf("remove comment 9 = %d %s", code, words)
	}
	ctx := context.Background()
	conn := testDB(t)
	message := newUUID(t)
	if _, err := conn.Exec(ctx, `INSERT INTO mail_messages (org_id,id,project_id,message_id,webhook_token,sender,status,thread_id) VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$4,'pm@example.test','filed',$2::uuid)`,
		m.orgID, message, project, "<"+message+"@example.test>"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `UPDATE document_marks SET sent_message_id=$2::uuid, sent_at=now() WHERE org_id=$1::uuid AND document_id=$3::uuid`, m.orgID, message, doc); err != nil {
		t.Fatal(err)
	}
	if code, words := m.text(t, http.MethodPost, "/api/projects/"+project+"/ops", jsonBody(map[string]any{"area": "documents", "ops": []any{op("documents.comment_remove", map[string]any{"document": doc, "comment": 2})}})); code != http.StatusConflict || !strings.Contains(words, "This comment was sent") {
		t.Fatalf("remove a sent comment = %d %s", code, words)
	}
	// The flag still moves on a sent comment.
	out := m.ops(t, project, "documents", http.StatusOK, op("documents.comment_edit", map[string]any{"document": doc, "comment": 2, "report": true}))
	if got := m.marks(t, project, doc); got[0].ReportAt == nil || got[0].Body != "Check the fall" {
		t.Fatalf("flag on a sent comment %+v", got)
	}
	m.undo(t, project, out.ChangeID, http.StatusOK)
	if got := m.marks(t, project, doc); got[0].ReportAt != nil {
		t.Fatalf("undo of the flag on a sent comment %+v", got)
	}
}

// The next revision (plan section 11): a sent comment on the revision a
// document supersedes is closed and reopened through the PATCH route and
// chat's documents.comment_close, with Undo; an unsent one is refused; the
// read names the earlier revision's sent comments, open or closed.
func TestCloseCommentFromTheNextRevision(t *testing.T) {
	var next []map[string]any
	a, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return applyCall("documents", true, next...) })
	revA := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	revB := m.upload(t, project, "docx-table.docx", http.StatusCreated).ID
	ctx := context.Background()
	conn := testDB(t)
	if _, err := conn.Exec(ctx, `INSERT INTO supersessions (org_id, document_id, prior_document_id) VALUES ($1::uuid,$2::uuid,$3::uuid)`, m.orgID, revB, revA); err != nil {
		t.Fatal(err)
	}
	sent := m.addMark(t, project, revA, map[string]any{"kind": "comment", "page": 1, "body": "Show the fall to the outlet"})
	// Placed, so it is a comment Send would carry and the count includes it.
	unsent := m.addMark(t, project, revA, csPlaced("Not gone yet"))
	message := newUUID(t)
	if _, err := conn.Exec(ctx, `INSERT INTO mail_messages (org_id,id,project_id,message_id,webhook_token,sender,status,thread_id) VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$4,'pm@example.test','filed',$2::uuid)`,
		m.orgID, message, project, "<"+message+"@example.test>"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `UPDATE document_marks SET sent_message_id=$2::uuid, sent_at=now() WHERE org_id=$1::uuid AND id=$3::uuid`, m.orgID, message, sent.ID); err != nil {
		t.Fatal(err)
	}
	sent = m.marks(t, project, revA)[0]

	// The route: an unsent comment, and a close with other changes, are refused in words.
	for _, c := range []struct {
		mark string
		body map[string]any
		want string
	}{
		{unsent.ID, map[string]any{"version": unsent.Version, "closed": true}, "Only a sent comment is closed. This one has not gone out."},
		{sent.ID, map[string]any{"version": sent.Version, "closed": true, "report": true}, "Close or reopen a comment on its own."},
	} {
		if code, words := m.text(t, http.MethodPatch, marksPath(project, revA)+"/"+c.mark, jsonBody(c.body)); code != http.StatusUnprocessableEntity || strings.TrimSpace(words) != c.want {
			t.Errorf("%v: %d %q", c.body, code, words)
		}
	}
	// Another org, and the mark through the next revision's path, are 404.
	stranger := a.member(t, newUUID(t))
	if code := stranger.status(t, http.MethodPatch, marksPath(project, revA)+"/"+sent.ID, jsonBody(map[string]any{"version": sent.Version, "closed": true})); code != http.StatusNotFound {
		t.Fatalf("another org's close = %d", code)
	}
	if code := m.status(t, http.MethodPatch, marksPath(project, revB)+"/"+sent.ID, jsonBody(map[string]any{"version": sent.Version, "closed": true})); code != http.StatusNotFound {
		t.Fatalf("a close through another document = %d", code)
	}

	// The read on the next revision lists the earlier one's sent comment, open.
	readB := func() string {
		_, words := m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=comments&part="+revB, nil)
		return words
	}
	if got := readB(); !strings.Contains(got, "the revision this one supersedes: 1 comment sent, 1 still open.") || !strings.Contains(got, "Show the fall to the outlet (sent ") || !strings.Contains(got, "; open)") || strings.Contains(got, "Not gone yet") {
		t.Fatalf("the next revision's read:\n%s", got)
	}
	if got := m.plainRead(t, project, "comments"); !strings.Contains(got, "Sent comments still open, by document: ") {
		t.Fatalf("the project read does not count the open sent comment:\n%s", got)
	}

	// Chat closes it at once, with Undo.
	strip := func(list []markJSON) string {
		for i := range list {
			list[i].Version = 0
		}
		raw, _ := json.Marshal(list)
		return string(raw)
	}
	before := strip(m.marks(t, project, revA))
	next = []map[string]any{op("documents.comment_close", map[string]any{"document": revA, "comment": 1})}
	card := cardOf(t, m.chat(t, project, "", "Close comment 1 on Rev A, the new revision answers it."), "change")
	if card.Card.ChangeID == "" || !strings.Contains(strings.Join(card.Card.Lines, " "), "Closed comment 1 on ") {
		t.Fatalf("close card %+v", card.Card)
	}
	got := m.marks(t, project, revA)
	if got[0].ClosedAt == nil || got[0].Body != "Show the fall to the outlet" || got[1].ClosedAt != nil {
		t.Fatalf("after the close %+v", got)
	}
	if read := readB(); !strings.Contains(read, "1 comment sent, 0 still open.") || !strings.Contains(read, "; closed ") {
		t.Fatalf("the read after the close:\n%s", read)
	}
	if n := m.unsentComments(t, project, revB); n != 0 {
		t.Fatalf("the next revision counts %d comments of its own", n)
	}
	if n := m.unsentComments(t, project, revA); n != 1 {
		t.Fatalf("the earlier revision counts %d unsent comments, want 1", n)
	}
	// Closing it again, and closing an unsent one, are refused in words.
	for call, want := range map[string]string{
		"1": "is already closed",
		"2": "has not been sent",
	} {
		if code, words := m.text(t, http.MethodPost, "/api/projects/"+project+"/ops", jsonBody(map[string]any{"area": "documents", "ops": []any{op("documents.comment_close", map[string]any{"document": revA, "comment": call})}})); code != http.StatusUnprocessableEntity || !strings.Contains(words, want) {
			t.Errorf("close comment %s = %d %s", call, code, words)
		}
	}
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	if after := strip(m.marks(t, project, revA)); after != before {
		t.Fatalf("undo of the close: %s, want %s", after, before)
	}

	// Reopen by chat: closed false; Undo closes it again.
	m.ops(t, project, "documents", http.StatusOK, op("documents.comment_close", map[string]any{"document": revA, "comment": 1}))
	out := m.ops(t, project, "documents", http.StatusOK, op("documents.comment_close", map[string]any{"document": revA, "comment": 1, "closed": false}))
	if got := m.marks(t, project, revA); got[0].ClosedAt != nil {
		t.Fatalf("reopened %+v", got)
	}
	m.undo(t, project, out.ChangeID, http.StatusOK)
	if got := m.marks(t, project, revA); got[0].ClosedAt == nil {
		t.Fatalf("undo of the reopen %+v", got)
	}
}

// The comments read lists one document's comments, or the project's
// unsent and flagged ones, and never another project's.
func TestCommentsReadArea(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Read")
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	other := m.createProject(t, "Other")
	otherDoc := m.upload(t, other, "identity-page.pdf", http.StatusCreated).ID
	m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 2, "body": "Show the crossover", "report": true})
	m.addMark(t, project, doc, map[string]any{"kind": "comment", "body": "General note here"})
	m.addMark(t, project, doc, map[string]any{"kind": "box", "page": 1, "shape": map[string]any{"rect": []float64{1, 1, 5, 5}, "width": 1, "page_w": 595, "page_h": 842}})
	m.addMark(t, other, otherDoc, map[string]any{"kind": "comment", "body": "Other project's words"})

	all := m.plainRead(t, project, "comments")
	// Neither has a place on a page, so neither is sent: chat writes their
	// words into the cover note instead.
	for _, want := range []string{"1. p. 2: Show the crossover (not drawn, so not sent; flagged for the report)", "2. general: General note here (not drawn, so not sent)"} {
		if !strings.Contains(all, want) {
			t.Errorf("project read lacks %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "Other project's words") {
		t.Fatalf("the project read shows another project's comment:\n%s", all)
	}
	_, one := m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=comments&part="+doc, nil)
	if !strings.Contains(one, "2 comments, and 1 drawn mark with no words") || !strings.Contains(one, "Show the crossover") {
		t.Fatalf("one document's read:\n%s", one)
	}
	if code, _ := m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=comments&part="+otherDoc, nil); code != http.StatusBadRequest {
		t.Fatalf("another project's document through this project's read = %d", code)
	}
}

// TestDocumentMarksBudget measures one document's marks read (with 200
// marks), mark create, edit and delete, and the documents list with the
// count, against bench/budgets.json.
func TestDocumentMarksBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("budget fixture")
	}
	a := newApp(t)
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Marks budget")
	stream := m.events(t, 0)
	var docs []string
	for _, name := range []string{"identity-page.pdf", "docx-table.docx", "merged-cells.xlsx"} {
		d := m.upload(t, project, name, http.StatusCreated)
		stream.next(t, "filing", d.ID)
		docs = append(docs, d.ID)
	}
	stream.close()
	doc := docs[0]
	// The lines are the words, as the screen saves them.
	shape := func(words string) map[string]any {
		return map[string]any{"tip": []float64{100, 200}, "at": []float64{300, 250}, "lines": []string{words}, "size": 14, "page_w": 2384, "page_h": 1684}
	}
	budgets, err := latency.LoadBudgets(filepath.Join("..", "..", "bench", "budgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	samples := map[string][]int64{}
	took := func(path string, began time.Time) {
		samples[path] = append(samples[path], time.Since(began).Microseconds())
	}
	var made []markJSON
	for i := 0; i < 200; i++ {
		began := time.Now()
		mk := m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1 + i%20, "body": "Comment " + strconv.Itoa(i), "shape": shape("Comment " + strconv.Itoa(i))})
		if i < budgets.MinSamples {
			took("document_marks_write", began)
		}
		made = append(made, mk)
	}
	for _, d := range docs[1:] {
		m.addMark(t, project, d, map[string]any{"kind": "comment", "body": "A general comment"})
	}
	for i := 0; i < budgets.MinSamples; i++ {
		began := time.Now()
		if got := m.marks(t, project, doc); len(got) != 200-i {
			t.Fatalf("%d marks read, want %d", len(got), 200-i)
		}
		took("document_marks_read", began)
		began = time.Now()
		m.call(t, http.MethodPatch, marksPath(project, doc)+"/"+made[i].ID, jsonBody(map[string]any{"version": made[i].Version, "body": "Edited " + strconv.Itoa(i)}), http.StatusOK, nil)
		took("document_marks_write", began)
		began = time.Now()
		m.call(t, http.MethodDelete, marksPath(project, doc)+"/"+made[100+i].ID, nil, http.StatusNoContent, nil)
		took("document_marks_write", began)
		began = time.Now()
		m.list(t, project)
		took("project_document_list", began)
	}
	// A pen stroke is a write too, and it counts the document's unsent pen
	// points first (store.MarkPenPointsMax): 500 points a stroke.
	stroke := make([][]float64, 500)
	for j := range stroke {
		stroke[j] = []float64{float64(100 + j), float64(100 + j%40)}
	}
	for i := 0; i < budgets.MinSamples; i++ {
		began := time.Now()
		m.addMark(t, project, doc, map[string]any{"kind": "pen", "page": 1 + i%20, "shape": map[string]any{"points": stroke, "width": 1.5, "page_w": 2384, "page_h": 1684}})
		took("document_marks_write", began)
	}
	if n := m.unsentComments(t, project, doc); n != 200-budgets.MinSamples {
		t.Fatalf("count %d", n)
	}
	var scoped latency.Budgets
	scoped.MinSamples = budgets.MinSamples
	for _, p := range budgets.Paths {
		if _, ok := samples[p.Name]; ok {
			scoped.Paths = append(scoped.Paths, p)
		}
	}
	if len(scoped.Paths) != 3 {
		t.Fatalf("budgets.json has %d of the three rows", len(scoped.Paths))
	}
	for _, p := range scoped.Paths {
		p50, _ := latency.Percentile(samples[p.Name], 0.5)
		p90, _ := latency.Percentile(samples[p.Name], 0.9)
		t.Logf("%s: %d samples, p50 %d us, p90 %d us (budget %d / %d)", p.Name, len(samples[p.Name]), p50, p90, p.P50US, p.P90US)
	}
	code, report := latency.Gate(scoped, samples, true)
	if code != 0 {
		t.Fatal(report)
	}
}
