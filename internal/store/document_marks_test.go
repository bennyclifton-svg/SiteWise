package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/store"
)

// Comments on documents, the record (plan 2026-12-05, section 6).

// markDoc files one more document in a project of org A: its own file, so
// a second project or a second document never shares a row.
func markDoc(t *testing.T, s *store.Store, project string, n byte) string {
	t.Helper()
	ctx := context.Background()
	file, doc := newID(t), newID(t)
	if err := s.CreateFile(ctx, orgA, store.File{ID: file, ProjectID: project, SHA256: bytes32(0x60 + n), ByteSize: 8, MediaType: "application/pdf"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateDocument(ctx, orgA, store.Document{ID: doc, ProjectID: project, FileID: file, Filename: fmt.Sprintf("sheet-%d.pdf", n), Status: "filed"}); err != nil {
		t.Fatal(err)
	}
	return doc
}

func markConn(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), os.Getenv("SITEWISE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

func intp(n int) *int { return &n }

// A comment placed by the screen on page 2 of an A1 sheet.
const placed = `{"tip":[100,200],"at":[300,250],"lines":["Check the fall","to the outlet"],"size":14,"page_w":2384,"page_h":1684}`

func TestDocumentMarksRoundTripAndNumbers(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	general, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Body: "  Revise to suit the survey.  "})
	if err != nil {
		t.Fatal(err)
	}
	if general.Number == nil || *general.Number != 1 || general.Page != nil || general.Colour != "red" || general.Body != "Revise to suit the survey." || string(general.Shape) != "{}" {
		t.Fatalf("general comment %+v %s", general, general.Shape)
	}
	onPage, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(2), Shape: json.RawMessage(placed), Body: "Check the fall to the outlet", Colour: "blue", Report: true})
	if err != nil {
		t.Fatal(err)
	}
	if *onPage.Number != 2 || *onPage.Page != 2 || onPage.ReportAt == nil || onPage.Colour != "blue" {
		t.Fatalf("placed comment %+v", onPage)
	}
	box, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "cloud", Page: intp(1), Shape: json.RawMessage(`{"rect":[10,10,200,100],"width":2,"page_w":2384,"page_h":1684}`)})
	if err != nil {
		t.Fatal(err)
	}
	if box.Number != nil {
		t.Fatalf("a bare shape took number %d", *box.Number)
	}
	marks, err := s.DocumentMarks(ctx, orgA, projectA, docA)
	if err != nil || len(marks) != 3 || marks[0].ID != general.ID || marks[2].ID != box.ID {
		t.Fatalf("list %+v %v", marks, err)
	}
	// Edit under the version; a stale version is refused.
	words := "Revise to suit the survey of 3 December."
	edited, err := s.EditMark(ctx, orgA, projectA, docA, general.ID, store.MarkEdit{Version: general.Version, Body: &words})
	if err != nil || edited.Body != words || edited.Version != general.Version+1 || *edited.Number != 1 {
		t.Fatalf("edit %+v %v", edited, err)
	}
	if _, err := s.EditMark(ctx, orgA, projectA, docA, general.ID, store.MarkEdit{Version: general.Version, Body: &words}); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	// Numbers are never reused: comment 2 deleted, the next is 3.
	if err := s.DeleteMark(ctx, orgA, projectA, docA, onPage.ID, onPage.Version+5); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("stale delete: %v", err)
	}
	if err := s.DeleteMark(ctx, orgA, projectA, docA, onPage.ID, onPage.Version); err != nil {
		t.Fatal(err)
	}
	third, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(4), Body: "Door swing?"})
	if err != nil || *third.Number != 3 {
		t.Fatalf("after a delete: %+v %v", third, err)
	}
	// Words on a bare shape give it the next number.
	cloudWords := "Clashes with the duct"
	worded, err := s.EditMark(ctx, orgA, projectA, docA, box.ID, store.MarkEdit{Version: box.Version, Body: &cloudWords})
	if err != nil || worded.Number == nil || *worded.Number != 4 {
		t.Fatalf("worded shape %+v %v", worded, err)
	}
	// The documents list counts unsent marks with words and a place on a
	// page, what Send carries: the worded cloud. The general comment and the
	// comment on page 4 with no place are never sent, so they are not
	// counted (independent review, 6 December 2026).
	views, err := s.ProjectDocumentViews(ctx, orgA, projectA)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.ID == docA && v.UnsentComments != 1 {
			t.Fatalf("unsent comments %d, want 1", v.UnsentComments)
		}
	}
	one, err := s.DocumentView(ctx, orgA, docA)
	if err != nil || one.UnsentComments != 1 {
		t.Fatalf("one view %d %v", one.UnsentComments, err)
	}
	// Flag on and off; a bare shape cannot be flagged.
	off := false
	unflagged, err := s.EditMark(ctx, orgA, projectA, docA, third.ID, store.MarkEdit{Version: third.Version, Report: &off})
	if err != nil || unflagged.ReportAt != nil {
		t.Fatalf("flag off %+v %v", unflagged, err)
	}
	on := true
	flagged, err := s.EditMark(ctx, orgA, projectA, docA, third.ID, store.MarkEdit{Version: unflagged.Version, Report: &on})
	if err != nil || flagged.ReportAt == nil {
		t.Fatalf("flag on %+v %v", flagged, err)
	}
	pen, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "pen", Page: intp(1), Shape: json.RawMessage(`{"points":[[1,1],[5,5],[9,2]],"width":1.5,"page_w":595,"page_h":842}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.EditMark(ctx, orgA, projectA, docA, pen.ID, store.MarkEdit{Version: pen.Version, Report: &on}); !errors.Is(err, store.ErrInvalidMark) {
		t.Fatalf("a bare shape flagged: %v", err)
	}
}

func TestDocumentMarksStayInTheirProject(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	other := newID(t)
	if err := s.CreateProject(ctx, orgA, other, "Other"); err != nil {
		t.Fatal(err)
	}
	otherDoc := markDoc(t, s, other, 1)
	in := store.MarkInput{Kind: "comment", Body: "Words"}
	for name, try := range map[string]func() error{
		"another org's document":     func() error { _, err := s.DocumentMarks(ctx, orgA, projectA, docB); return err },
		"another project's document": func() error { _, err := s.DocumentMarks(ctx, orgA, projectA, otherDoc); return err },
		"create on another org's":    func() error { _, err := s.CreateMark(ctx, orgA, projectA, userA, docB, in); return err },
		"create on another project's": func() error {
			_, err := s.CreateMark(ctx, orgA, projectA, userA, otherDoc, in)
			return err
		},
		"a malformed id": func() error { _, err := s.DocumentMarks(ctx, orgA, projectA, "not-a-uuid"); return err },
	} {
		if err := try(); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A mark is found only under its own document.
	m, err := s.CreateMark(ctx, orgA, other, userA, otherDoc, in)
	if err != nil {
		t.Fatal(err)
	}
	words := "Moved"
	if _, err := s.EditMark(ctx, orgA, projectA, docA, m.ID, store.MarkEdit{Version: m.Version, Body: &words}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("edit through another document: %v", err)
	}
	if err := s.DeleteMark(ctx, orgA, projectA, docA, m.ID, 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete through another document: %v", err)
	}
	if err := s.DeleteMark(ctx, orgB, other, otherDoc, m.ID, 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete from another org: %v", err)
	}
	comments, err := s.ProjectComments(ctx, orgA, projectA)
	if err != nil || len(comments) != 0 {
		t.Fatalf("project A reads another project's comments: %+v %v", comments, err)
	}
}

func TestDocumentMarkLimits(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	long := strings.Repeat("é", store.MarkBodyMax+1)
	points := make([][]float64, store.MarkPointsMax+1)
	for i := range points {
		points[i] = []float64{float64(i % 500), 10}
	}
	tooMany, _ := json.Marshal(map[string]any{"points": points, "width": 1, "page_w": 595, "page_h": 842})
	huge := `{"tip":null,"at":[1,1],"lines":["` + strings.Repeat("x", store.MarkShapeMax) + `"],"size":10,"page_w":595,"page_h":842}`
	for _, c := range []struct {
		name string
		in   store.MarkInput
		want string
	}{
		{"words too long", store.MarkInput{Kind: "comment", Body: long}, "The words are longer than 4,000 characters."},
		{"a comment with no words", store.MarkInput{Kind: "comment", Body: "   "}, "A comment needs words."},
		{"an unknown kind", store.MarkInput{Kind: "stamp", Page: intp(1), Body: "x"}, "kind is comment, box, cloud, line or pen."},
		{"an unknown colour", store.MarkInput{Kind: "comment", Body: "x", Colour: "green"}, "colour is red or blue."},
		{"page 0", store.MarkInput{Kind: "comment", Page: intp(0), Body: "x"}, "page is 1 to 5000."},
		{"page 5001", store.MarkInput{Kind: "comment", Page: intp(5001), Body: "x"}, "page is 1 to 5000."},
		{"a shape over 64 KB", store.MarkInput{Kind: "comment", Page: intp(1), Body: "x", Shape: json.RawMessage(huge)}, "The shape is larger than 64 KB."},
		{"2,001 points", store.MarkInput{Kind: "pen", Page: intp(1), Shape: tooMany}, "A line or a pen stroke has 2 to 2,000 points."},
		{"one point", store.MarkInput{Kind: "line", Page: intp(1), Shape: json.RawMessage(`{"points":[[1,1]],"width":1,"page_w":595,"page_h":842}`)}, "A line or a pen stroke has 2 to 2,000 points."},
		{"off the page", store.MarkInput{Kind: "box", Page: intp(1), Shape: json.RawMessage(`{"rect":[500,10,200,100],"width":1,"page_w":595,"page_h":842}`)}, "The shape lies outside the page."},
		{"above the page", store.MarkInput{Kind: "comment", Page: intp(1), Body: "x", Shape: json.RawMessage(`{"tip":[10,-200],"at":[10,10],"lines":["x"],"size":10,"page_w":595,"page_h":842}`)}, "The shape lies outside the page."},
		{"no page size", store.MarkInput{Kind: "line", Page: intp(1), Shape: json.RawMessage(`{"points":[[1,1],[2,2]],"width":1,"page_w":0,"page_h":842}`)}, "The page size in the shape is not a page."},
		{"an unknown key", store.MarkInput{Kind: "box", Page: intp(1), Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1,"page_w":595,"page_h":842,"script":"x"}`)}, "The shape is not in the form a box takes."},
		{"a rect of three", store.MarkInput{Kind: "cloud", Page: intp(1), Shape: json.RawMessage(`{"rect":[1,1,2],"width":1,"page_w":595,"page_h":842}`)}, "The shape is not in the form a cloud takes."},
		{"a drawn mark with no page", store.MarkInput{Kind: "box", Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1,"page_w":595,"page_h":842}`)}, "A drawn mark needs a page."},
		{"a general comment with a place", store.MarkInput{Kind: "comment", Body: "x", Shape: json.RawMessage(placed)}, "A general comment has no place on a page; give a page for one that has."},
		{"a shape with no shape", store.MarkInput{Kind: "line", Page: intp(1)}, "A line needs its shape."},
		{"a flagged bare shape", store.MarkInput{Kind: "box", Page: intp(1), Report: true, Shape: json.RawMessage(`{"rect":[1,1,2,2],"width":1,"page_w":595,"page_h":842}`)}, "Only a comment with words goes in the report."},
	} {
		_, err := s.CreateMark(ctx, orgA, projectA, userA, docA, c.in)
		if !errors.Is(err, store.ErrInvalidMark) || store.MarkRefusal(err) != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if marks, _ := s.DocumentMarks(ctx, orgA, projectA, docA); len(marks) != 0 {
		t.Fatalf("a refused mark was written: %d", len(marks))
	}
	// 2,000 marks a document: the last one fits, the next is refused.
	conn := markConn(t)
	if _, err := conn.Exec(ctx, `INSERT INTO document_marks (org_id,id,project_id,document_id,page,kind,shape,body,created_by)
SELECT $1::uuid, gen_random_uuid(), $2::uuid, $3::uuid, 1, 'box', '{}', '', $4::uuid FROM generate_series(1, $5::int)`, orgA, projectA, docA, userA, store.MarksPerDocument-1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Body: "The two-thousandth"}); err != nil {
		t.Fatalf("mark 2,000: %v", err)
	}
	_, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Body: "One too many"})
	if !errors.Is(err, store.ErrInvalidMark) || store.MarkRefusal(err) != "This document has 2,000 marks, the most it takes." {
		t.Fatalf("mark 2,001: %v", err)
	}
}

// Closing (plan section 11): only a sent comment closes and reopens, under
// its version, by its own project and org; the close moves nothing else,
// and the trigger still refuses every other change to the sent row.
func TestCloseSentComment(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	conn := markConn(t)
	unsent, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(1), Body: "Not sent yet"})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(1), Shape: json.RawMessage(placed), Body: "Check the fall to the outlet"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseMark(ctx, orgA, projectA, userA, docA, unsent.ID, unsent.Version, true); !errors.Is(err, store.ErrMarkNotSent) || store.MarkRefusal(err) != "Only a sent comment is closed. This one has not gone out." {
		t.Fatalf("closing an unsent comment: %v", err)
	}
	message := newID(t)
	if _, err := conn.Exec(ctx, `INSERT INTO mail_messages (org_id,id,project_id,message_id,webhook_token,sender,status,thread_id) VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$4,'pm@example.test','filed',$2::uuid)`,
		orgA, message, projectA, "<"+message+"@example.test>"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `UPDATE document_marks SET sent_message_id=$2::uuid, sent_at=now() WHERE org_id=$1::uuid AND id=$3::uuid`, orgA, message, m.ID); err != nil {
		t.Fatal(err)
	}
	marks, err := s.DocumentMarks(ctx, orgA, projectA, docA)
	if err != nil {
		t.Fatal(err)
	}
	sent := marks[1]
	// Another org, another project's document, a stale version: refused.
	other := newID(t)
	if err := s.CreateProject(ctx, orgA, other, "Other"); err != nil {
		t.Fatal(err)
	}
	otherDoc := markDoc(t, s, other, 3)
	for name, try := range map[string]func() error{
		"another org":                 func() error { _, err := s.CloseMark(ctx, orgB, projectA, userA, docA, sent.ID, sent.Version, true); return err },
		"through another project":     func() error { _, err := s.CloseMark(ctx, orgA, other, userA, docA, sent.ID, sent.Version, true); return err },
		"through another document":    func() error { _, err := s.CloseMark(ctx, orgA, other, userA, otherDoc, sent.ID, sent.Version, true); return err },
		"a malformed actor":           func() error { _, err := s.CloseMark(ctx, orgA, projectA, "nobody", docA, sent.ID, sent.Version, true); return err },
	} {
		if err := try(); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.CloseMark(ctx, orgA, projectA, userA, docA, sent.ID, sent.Version+3, true); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("a stale close: %v", err)
	}
	closed, err := s.CloseMark(ctx, orgA, projectA, userA, docA, sent.ID, sent.Version, true)
	if err != nil || closed.ClosedAt == nil || closed.Version != sent.Version+1 || closed.Body != sent.Body || closed.SentMessageID != message || string(closed.Shape) != string(sent.Shape) {
		t.Fatalf("closed %+v %v", closed, err)
	}
	var by string
	if err := conn.QueryRow(ctx, `SELECT closed_by::text FROM document_marks WHERE org_id=$1::uuid AND id=$2::uuid`, orgA, sent.ID).Scan(&by); err != nil || by != userA {
		t.Fatalf("closed by %q %v", by, err)
	}
	// The flag still moves on a closed comment; words and delete still do not.
	on := true
	flagged, err := s.EditMark(ctx, orgA, projectA, docA, sent.ID, store.MarkEdit{Version: closed.Version, Report: &on})
	if err != nil || flagged.ClosedAt == nil || flagged.ReportAt == nil {
		t.Fatalf("flag a closed comment: %+v %v", flagged, err)
	}
	words := "Changed"
	if _, err := s.EditMark(ctx, orgA, projectA, docA, sent.ID, store.MarkEdit{Version: flagged.Version, Body: &words}); !errors.Is(err, store.ErrMarkSent) {
		t.Fatalf("words on a closed comment: %v", err)
	}
	if _, err := s.EditMark(ctx, orgA, projectA, docA, sent.ID, store.MarkEdit{Version: flagged.Version, Body: &words, Closed: &on}); !errors.Is(err, store.ErrInvalidMark) {
		t.Fatalf("a close with other changes: %v", err)
	}
	if _, err := conn.Exec(ctx, `UPDATE document_marks SET body='Changed', closed_at=NULL WHERE org_id=$1::uuid AND id=$2::uuid`, orgA, sent.ID); err == nil || !strings.Contains(err.Error(), "a sent comment is never") {
		t.Fatalf("the trigger let words change with the close: %v", err)
	}
	// Reopen: both close columns clear; reopening an open one changes nothing.
	open, err := s.CloseMark(ctx, orgA, projectA, userA, docA, sent.ID, flagged.Version, false)
	if err != nil || open.ClosedAt != nil || open.ReportAt == nil {
		t.Fatalf("reopened %+v %v", open, err)
	}
	if err := conn.QueryRow(ctx, `SELECT COALESCE(closed_by::text,'') FROM document_marks WHERE org_id=$1::uuid AND id=$2::uuid`, orgA, sent.ID).Scan(&by); err != nil || by != "" {
		t.Fatalf("reopened, closed_by %q %v", by, err)
	}
	again, err := s.CloseMark(ctx, orgA, projectA, userA, docA, sent.ID, open.Version, false)
	if err != nil || again.Version != open.Version {
		t.Fatalf("reopening an open comment moved it: %+v %v", again, err)
	}
	// What chat's read counts as still open.
	counts, err := s.OpenSentComments(ctx, orgA, projectA)
	if err != nil || counts[docA] != 1 || len(counts) != 1 {
		t.Fatalf("open sent comments %v %v", counts, err)
	}
	if _, err := s.CloseMark(ctx, orgA, projectA, userA, docA, sent.ID, open.Version, true); err != nil {
		t.Fatal(err)
	}
	if counts, err := s.OpenSentComments(ctx, orgA, projectA); err != nil || counts[docA] != 0 {
		t.Fatalf("after the close %v %v", counts, err)
	}
}

// A mark that went out on a message is frozen at the database: words,
// shape and delete are refused; the report flag and the close move. It
// goes with its document or its project.
func TestSentMarkIsFrozen(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	conn := markConn(t)
	m, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(1), Body: "Sent words"})
	if err != nil {
		t.Fatal(err)
	}
	message := newID(t)
	if _, err := conn.Exec(ctx, `INSERT INTO mail_messages (org_id,id,project_id,message_id,webhook_token,sender,status,thread_id) VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$4,'pm@example.test','filed',$2::uuid)`,
		orgA, message, projectA, "<"+message+"@example.test>"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `UPDATE document_marks SET sent_message_id=$2::uuid, sent_at=now() WHERE org_id=$1::uuid AND id=$3::uuid`, orgA, message, m.ID); err != nil {
		t.Fatalf("sending an unsent mark: %v", err)
	}
	for name, sql := range map[string]string{
		"words":    `UPDATE document_marks SET body='Changed' WHERE org_id=$1::uuid AND id=$2::uuid`,
		"shape":    `UPDATE document_marks SET colour='blue' WHERE org_id=$1::uuid AND id=$2::uuid`,
		"unsend":   `UPDATE document_marks SET sent_message_id=NULL, sent_at=NULL WHERE org_id=$1::uuid AND id=$2::uuid`,
		"delete":   `DELETE FROM document_marks WHERE org_id=$1::uuid AND id=$2::uuid`,
		"renumber": `UPDATE document_marks SET number=99 WHERE org_id=$1::uuid AND id=$2::uuid`,
	} {
		if _, err := conn.Exec(ctx, sql, orgA, m.ID); err == nil || !strings.Contains(err.Error(), "a sent comment is never") {
			t.Errorf("%s of a sent mark: %v", name, err)
		}
	}
	for name, sql := range map[string]string{
		"flag":  `UPDATE document_marks SET report_at=now(), version=version+1, updated_at=now() WHERE org_id=$1::uuid AND id=$2::uuid`,
		"close": `UPDATE document_marks SET closed_at=now(), closed_by=created_by WHERE org_id=$1::uuid AND id=$2::uuid`,
	} {
		if _, err := conn.Exec(ctx, sql, orgA, m.ID); err != nil {
			t.Errorf("%s of a sent mark: %v", name, err)
		}
	}
	// The store says so in plain words, and takes the flag.
	marks, err := s.DocumentMarks(ctx, orgA, projectA, docA)
	if err != nil || len(marks) != 1 || !marks[0].Sent() || marks[0].ReportAt == nil || marks[0].ClosedAt == nil {
		t.Fatalf("sent mark %+v %v", marks, err)
	}
	sent := marks[0]
	words := "Changed"
	if _, err := s.EditMark(ctx, orgA, projectA, docA, sent.ID, store.MarkEdit{Version: sent.Version, Body: &words}); !errors.Is(err, store.ErrMarkSent) {
		t.Fatalf("edit of a sent mark: %v", err)
	}
	if err := s.DeleteMark(ctx, orgA, projectA, docA, sent.ID, 0); !errors.Is(err, store.ErrMarkSent) {
		t.Fatalf("delete of a sent mark: %v", err)
	}
	off := false
	if got, err := s.EditMark(ctx, orgA, projectA, docA, sent.ID, store.MarkEdit{Version: sent.Version, Report: &off}); err != nil || got.ReportAt != nil {
		t.Fatalf("unflag a sent mark: %+v %v", got, err)
	}
	// A sent mark is not counted as unsent.
	if v, err := s.DocumentView(ctx, orgA, docA); err != nil || v.UnsentComments != 0 {
		t.Fatalf("unsent comments %d %v", v.UnsentComments, err)
	}
	// Deleting the document takes its marks, sent or not.
	if _, err := s.DeleteDocuments(ctx, orgA, projectA, []string{docA}, userA); err != nil {
		t.Fatalf("delete the document: %v", err)
	}
	var left int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM document_marks WHERE org_id=$1::uuid AND document_id=$2::uuid`, orgA, docA).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d marks outlived their document (%v)", left, err)
	}
	// Deleting the project takes a sent mark too.
	other := newID(t)
	if err := s.CreateProject(ctx, orgA, other, "Other"); err != nil {
		t.Fatal(err)
	}
	otherDoc := markDoc(t, s, other, 2)
	om, err := s.CreateMark(ctx, orgA, other, userA, otherDoc, store.MarkInput{Kind: "comment", Body: "Goes with the project"})
	if err != nil {
		t.Fatal(err)
	}
	otherMessage := newID(t)
	if _, err := conn.Exec(ctx, `INSERT INTO mail_messages (org_id,id,project_id,message_id,webhook_token,sender,status,thread_id) VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$4,'pm@example.test','filed',$2::uuid)`,
		orgA, otherMessage, other, "<"+otherMessage+"@example.test>"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `UPDATE document_marks SET sent_message_id=$2::uuid, sent_at=now() WHERE org_id=$1::uuid AND id=$3::uuid`, orgA, otherMessage, om.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteProject(ctx, orgA, other); err != nil {
		t.Fatalf("delete the project: %v", err)
	}
}
