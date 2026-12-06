package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"

	"sitewise/internal/store"
)

// What an independent review of comments on documents changed (6 December
// 2026): a cap on one document's unsent pen points, a placed comment's
// lines following its words when they change alone, the words and the
// lines held together at the boundary, and Send carrying only what is drawn
// on a page.

func TestPenPointsPerDocument(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	conn := markConn(t)
	// Unsent strokes already hold all but two of the document's points: 99
	// of 2,000 points and one of 1,998.
	stroke := func(points int) string {
		return `jsonb_build_object('points', (SELECT jsonb_agg(jsonb_build_array(1, 1)) FROM generate_series(1, ` + fmt.Sprint(points) + `)), 'width', 1, 'page_w', 595, 'page_h', 842)`
	}
	if _, err := conn.Exec(ctx, `INSERT INTO document_marks (org_id,id,project_id,document_id,page,kind,shape,body,created_by)
SELECT $1::uuid, gen_random_uuid(), $2::uuid, $3::uuid, 1, 'pen', `+stroke(store.MarkPointsMax)+`, '', $4::uuid FROM generate_series(1, 99)`, orgA, projectA, docA, userA); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO document_marks (org_id,id,project_id,document_id,page,kind,shape,body,created_by)
VALUES ($1::uuid, gen_random_uuid(), $2::uuid, $3::uuid, 1, 'pen', `+stroke(store.MarkPenPointsMax-99*store.MarkPointsMax-2)+`, '', $4::uuid)`, orgA, projectA, docA, userA); err != nil {
		t.Fatal(err)
	}
	pen := func(points ...[]float64) store.MarkInput {
		shape, _ := json.Marshal(map[string]any{"points": points, "width": 1, "page_w": 595, "page_h": 842})
		return store.MarkInput{Kind: "pen", Page: intp(1), Shape: shape}
	}
	last, err := s.CreateMark(ctx, orgA, projectA, userA, docA, pen([]float64{10, 10}, []float64{20, 20}))
	if err != nil {
		t.Fatalf("the stroke that reaches 200,000 points: %v", err)
	}
	const want = "This document has too much pen drawing to add more. Remove some pen marks first."
	if _, err := s.CreateMark(ctx, orgA, projectA, userA, docA, pen([]float64{30, 30}, []float64{40, 40})); !errors.Is(err, store.ErrInvalidMark) || store.MarkRefusal(err) != want {
		t.Fatalf("one stroke past the cap: %v", err)
	}
	// An edit counts the stroke once: the same number of points moves, one
	// more is refused, and a colour alone is not counted at all.
	moved, _ := json.Marshal(map[string]any{"points": [][]float64{{50, 50}, {60, 60}}, "width": 1, "page_w": 595, "page_h": 842})
	got, err := s.EditMark(ctx, orgA, projectA, docA, last.ID, store.MarkEdit{Version: last.Version, Shape: moved})
	if err != nil {
		t.Fatalf("moving the stroke: %v", err)
	}
	longer, _ := json.Marshal(map[string]any{"points": [][]float64{{50, 50}, {60, 60}, {70, 50}}, "width": 1, "page_w": 595, "page_h": 842})
	if _, err := s.EditMark(ctx, orgA, projectA, docA, last.ID, store.MarkEdit{Version: got.Version, Shape: longer}); !errors.Is(err, store.ErrInvalidMark) || store.MarkRefusal(err) != want {
		t.Fatalf("a longer stroke past the cap: %v", err)
	}
	blue := "blue"
	if got, err = s.EditMark(ctx, orgA, projectA, docA, last.ID, store.MarkEdit{Version: got.Version, Colour: &blue}); err != nil {
		t.Fatalf("a colour at the cap: %v", err)
	}
	// Only pen points count: a line still goes on.
	line := pen([]float64{1, 1}, []float64{2, 2})
	line.Kind = "line"
	if _, err := s.CreateMark(ctx, orgA, projectA, userA, docA, line); err != nil {
		t.Fatalf("a line at the pen cap: %v", err)
	}
	// Sent strokes are not drawn again, so they do not count.
	message := newID(t)
	if _, err := conn.Exec(ctx, `INSERT INTO mail_messages (org_id,id,project_id,message_id,webhook_token,sender,status,thread_id) VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$4,'pm@example.test','filed',$2::uuid)`,
		orgA, message, projectA, "<"+message+"@example.test>"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `UPDATE document_marks SET sent_message_id=$2::uuid, sent_at=now() WHERE org_id=$1::uuid AND document_id=$3::uuid AND kind='pen' AND id<>$4::uuid`, orgA, message, docA, last.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMark(ctx, orgA, projectA, userA, docA, pen([]float64{30, 30}, []float64{40, 40})); err != nil {
		t.Fatalf("a stroke once the big one went out: %v", err)
	}
}

// A placed comment whose words change with no shape (chat's
// documents.comment_edit, or a PATCH of body alone) is broken into lines
// again and kept on its page, so the page, the copy and the column agree.
func TestCommentWordsAloneBreakTheLinesAgain(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	shape := `{"tip":[2000,100],"at":[2250,250],"lines":["Check the fall"],"size":14,"page_w":2384,"page_h":1684}`
	m, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(1), Shape: json.RawMessage(shape), Body: "Check the fall"})
	if err != nil {
		t.Fatal(err)
	}
	words := "Check the fall to the outlet\nand the downpipe at gridline 4: supercalifragilisticexpialidocious"
	edited, err := s.EditMark(ctx, orgA, projectA, docA, m.ID, store.MarkEdit{Version: m.Version, Body: &words})
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Tip   []float64 `json:"tip"`
		At    []float64 `json:"at"`
		Lines []string  `json:"lines"`
		Size  float64   `json:"size"`
	}
	if err := json.Unmarshal(edited.Shape, &c); err != nil {
		t.Fatal(err)
	}
	// As wide as the widest line was (14 characters), at least 16; the PM's
	// own break kept; the long word broken at the edge.
	wantLines := []string{"Check the fall", "to the outlet", "and the downpipe", "at gridline 4:", "supercalifragili", "sticexpialidocio", "us"}
	if !reflect.DeepEqual(c.Lines, wantLines) {
		t.Fatalf("lines %q, want %q", c.Lines, wantLines)
	}
	// The block (0.35 size padding, a 1.3 size square, 0.6 size a
	// character) moved left only as far as it must to stay on the page; it
	// did not move down, and the tip stayed on its spot.
	w := 0.35*14 + 1.3*14 + 0.35*14 + 0.6*14*16 + 0.35*14
	if math.Abs(c.At[0]-(2384-w)) > 0.01 || c.At[1] != 250 || c.At[0]+w > 2384 {
		t.Fatalf("the block sits at %v (width %.2f) on a page 2384 wide", c.At, w)
	}
	if !reflect.DeepEqual(c.Tip, []float64{2000, 100}) || c.Size != 14 || *edited.Number != *m.Number {
		t.Fatalf("edit moved more than the words: %+v %s", edited, edited.Shape)
	}
	// Words that fit leave the block where it is.
	short := "Fall"
	again, err := s.EditMark(ctx, orgA, projectA, docA, m.ID, store.MarkEdit{Version: edited.Version, Body: &short})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(again.Shape, &c); err != nil || !reflect.DeepEqual(c.Lines, []string{"Fall"}) || math.Abs(c.At[0]-(2384-w)) > 0.01 {
		t.Fatalf("short words: %s %v", again.Shape, err)
	}
	// A comment with no place keeps its empty shape.
	general, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(2), Body: "No place"})
	if err != nil {
		t.Fatal(err)
	}
	other := "Still no place"
	if got, err := s.EditMark(ctx, orgA, projectA, docA, general.ID, store.MarkEdit{Version: general.Version, Body: &other}); err != nil || string(got.Shape) != "{}" {
		t.Fatalf("a placeless comment's edit: %s %v", got.Shape, err)
	}
}

// A placed comment's lines must hold its words, spaces and breaks aside:
// a request that pairs other lines with the words is refused, while every
// way the screen breaks words (repeated spaces, tabs, blank lines, a long
// word broken by UTF-16 unit) is accepted.
func TestCommentLinesHoldItsWords(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	place := func(lines ...string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"tip": nil, "at": []float64{100, 100}, "lines": lines, "size": 12, "page_w": 595, "page_h": 842})
		return raw
	}
	const want = "The words drawn on the page are not the comment's words. Type them again."
	if _, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(1), Shape: place("Old words"), Body: "New words"}); !errors.Is(err, store.ErrInvalidMark) || store.MarkRefusal(err) != want {
		t.Fatalf("lines that are not the words: %v", err)
	}
	for name, c := range map[string]struct {
		lines []string
		body  string
	}{
		"repeated spaces": {[]string{"Check the", "fall"}, "Check  the   fall"},
		"a tab":           {[]string{"Grid\tC"}, "Grid\tC"},
		"blank lines":     {[]string{"First", "", "Second"}, "First\n\nSecond"},
		"a broken word":   {[]string{"supercalifragili", "sticexpialidocious"}, "supercalifragilisticexpialidocious"},
		// JSON.stringify sends each half of a split surrogate pair as \udXXX,
		// which Go reads as U+FFFD.
		"a split emoji": {[]string{"abc�", "�def"}, "abc😀def"},
	} {
		m, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(1), Shape: place(c.lines...), Body: c.body})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		// An edit that sends a shape is held to the same rule.
		other := "Something else"
		if _, err := s.EditMark(ctx, orgA, projectA, docA, m.ID, store.MarkEdit{Version: m.Version, Body: &other, Shape: place(c.lines...)}); !errors.Is(err, store.ErrInvalidMark) || store.MarkRefusal(err) != want {
			t.Errorf("%s: an edit with the old lines: %v", name, err)
		}
	}
}

// Send carries only what is drawn on a page: a shape, or a comment with a
// place. A general comment and a page comment with no place are the PM's
// own notes, never sealed and not counted as comments to send.
func TestMarksToSendAreTheDrawnOnes(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	mustMark := func(in store.MarkInput) store.DocumentMark {
		t.Helper()
		m, err := s.CreateMark(ctx, orgA, projectA, userA, docA, in)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	general := mustMark(store.MarkInput{Kind: "comment", Body: "Revise to suit the survey."})
	noPlace := mustMark(store.MarkInput{Kind: "comment", Page: intp(1), Body: "About page 1"})
	placedComment := mustMark(store.MarkInput{Kind: "comment", Page: intp(2), Shape: json.RawMessage(placed), Body: "Check the fall to the outlet"})
	box := mustMark(store.MarkInput{Kind: "box", Page: intp(1), Shape: json.RawMessage(`{"rect":[10,10,20,20],"width":1,"page_w":595,"page_h":842}`)})
	for _, c := range []struct {
		m    store.DocumentMark
		want bool
	}{{general, false}, {noPlace, false}, {placedComment, true}, {box, true}} {
		if c.m.Drawn() != c.want {
			t.Errorf("%s %q drawn %v", c.m.Kind, c.m.Body, c.m.Drawn())
		}
	}
	marks, err := s.MarksToSend(ctx, orgA, projectA, []string{docA})
	if err != nil {
		t.Fatal(err)
	}
	if got := marks[docA]; len(got) != 2 || got[0].ID != placedComment.ID || got[1].ID != box.ID {
		t.Fatalf("marks to send %+v", got)
	}
	if v, err := s.DocumentView(ctx, orgA, docA); err != nil || v.UnsentComments != 1 {
		t.Fatalf("unsent comments %d %v, want 1: the placed comment", v.UnsentComments, err)
	}
}

// A comment's width (wrap, in text sizes) and text scale, the screen's
// Narrow/Normal/Wide and Small/Normal/Large (6 December 2026): optional,
// stored as sent, kept when chat changes the words alone, refused out of
// bounds. A polygon is a line whose last point is its first: stored as sent.
func TestCommentWrapScaleAndPolygon(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	shape := `{"tip":null,"at":[100,100],"lines":["Check the fall to","the outlet"],"size":7,"width":1.5,"wrap":12,"scale":0.7,"page_w":2384,"page_h":1684}`
	m, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(1), Shape: json.RawMessage(shape), Body: "Check the fall to the outlet"})
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Lines []string `json:"lines"`
		Size  float64  `json:"size"`
		Wrap  float64  `json:"wrap"`
		Scale float64  `json:"scale"`
	}
	if err := json.Unmarshal(m.Shape, &c); err != nil || c.Wrap != 12 || c.Scale != 0.7 || c.Size != 7 {
		t.Fatalf("stored %s %v", m.Shape, err)
	}
	words := "Check the fall to the outlet and the downpipe"
	edited, err := s.EditMark(ctx, orgA, projectA, docA, m.ID, store.MarkEdit{Version: m.Version, Body: &words})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(edited.Shape, &c); err != nil || c.Wrap != 12 || c.Scale != 0.7 || c.Size != 7 || len(c.Lines) < 2 {
		t.Fatalf("words alone lost the width or scale: %s %v", edited.Shape, err)
	}
	for _, bad := range []string{
		`{"tip":null,"at":[100,100],"lines":["x"],"size":7,"wrap":2,"page_w":2384,"page_h":1684}`,
		`{"tip":null,"at":[100,100],"lines":["x"],"size":7,"wrap":-12,"page_w":2384,"page_h":1684}`,
		`{"tip":null,"at":[100,100],"lines":["x"],"size":7,"scale":0.1,"page_w":2384,"page_h":1684}`,
		`{"tip":null,"at":[100,100],"lines":["x"],"size":7,"scale":5,"page_w":2384,"page_h":1684}`,
	} {
		_, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "comment", Page: intp(1), Shape: json.RawMessage(bad), Body: "x"})
		if !errors.Is(err, store.ErrInvalidMark) || store.MarkRefusal(err) != "The shape is not in the form a comment takes." {
			t.Errorf("%s: %v", bad, err)
		}
	}
	polygon := `{"points":[[10,10],[100,10],[100,60],[10,10]],"width":1.5,"page_w":2384,"page_h":1684}`
	p, err := s.CreateMark(ctx, orgA, projectA, userA, docA, store.MarkInput{Kind: "line", Page: intp(1), Shape: json.RawMessage(polygon)})
	if err != nil {
		t.Fatal(err)
	}
	var path struct {
		Points [][]float64 `json:"points"`
	}
	if err := json.Unmarshal(p.Shape, &path); err != nil || len(path.Points) != 4 || !reflect.DeepEqual(path.Points[0], path.Points[3]) {
		t.Fatalf("polygon stored as %s %v", p.Shape, err)
	}
}
