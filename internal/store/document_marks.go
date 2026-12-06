package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Comments on documents, the record
// (docs/plans/2026-12-05-document-comments.md, section 6). A comment, a
// drawn shape and a kept summary are rows of document_marks; the original
// file is never changed. A sent mark is frozen by trigger (migration 104).
// Nothing here calls Jev or the model.

// The limits, checked here before anything is written.
const (
	MarkBodyMax      = 4000
	MarkShapeMax     = 64 << 10
	MarksPerDocument = 2000
	MarkPointsMax    = 2000
	// MarkPenPointsMax bounds the pen points one document's unsent marks
	// hold together, so one send's copy has a bounded drawing (independent
	// review, 6 December 2026).
	MarkPenPointsMax = 200000
	markPageMax      = 5000
	// The largest page PDF allows at the default user unit, in points.
	markPageSideMax = 14400
)

var (
	// ErrInvalidMark is a mark refused at the boundary; the words after
	// the colon are for the person.
	ErrInvalidMark = errors.New("invalid comment")
	// ErrMarkSent refuses a change to a mark that went out on a message.
	ErrMarkSent = errors.New("This comment was sent, so it is part of the record: it can't be changed or removed. Only its report flag can.")
)

func markInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidMark, fmt.Sprintf(format, args...))
}

// MarkRefusal is the plain words of a refused mark, without the prefix.
func MarkRefusal(err error) string {
	return strings.TrimPrefix(err.Error(), ErrInvalidMark.Error()+": ")
}

// DocumentMark is one mark on a document. Page is nil for a general
// comment; Number is nil for a mark that has never had words.
type DocumentMark struct {
	ID            string          `json:"id"`
	DocumentID    string          `json:"document_id"`
	Page          *int            `json:"page"`
	Kind          string          `json:"kind"`
	Shape         json.RawMessage `json:"shape"`
	Body          string          `json:"body"`
	Colour        string          `json:"colour"`
	Number        *int            `json:"number"`
	ReportAt      *time.Time      `json:"report_at,omitempty"`
	SentMessageID string          `json:"sent_message_id,omitempty"`
	SentAt        *time.Time      `json:"sent_at,omitempty"`
	// SentNumber is the transmittal number of the message it went on, for
	// the comments column's "Sent 5 Dec 2026 · TR-014" (DocumentMarks only).
	SentNumber *int       `json:"sent_number,omitempty"`
	ClosedAt   *time.Time `json:"closed_at,omitempty"`
	CreatedBy     string          `json:"created_by"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	Version       int64           `json:"version"`
}

// Sent reports whether the mark went out on a message.
func (m DocumentMark) Sent() bool { return m.SentMessageID != "" }

// Drawn says whether the mark is drawn on a page, and so whether Send
// carries it and freezes it: a shape, or a comment with a place. A comment
// with no place (a general comment, or one on a page with shape {}) is the
// PM's own note on the document: it is never sent. markDrawnSQL is the same
// rule in a query.
func (m DocumentMark) Drawn() bool { return m.Page != nil && hasPlace(m.Shape) }

// markDrawnSQL is Drawn on the alias m. checkMark stores a comment with no
// place as {} exactly, so the two agree.
const markDrawnSQL = `m.page IS NOT NULL AND m.shape <> '{}'::jsonb`

func hasPlace(shape json.RawMessage) bool {
	raw := bytes.TrimSpace(shape)
	return len(raw) > 0 && !bytes.Equal(raw, []byte("null")) && !bytes.Equal(raw, []byte("{}"))
}

// MarkInput is a new mark as the screen sends it. Report flags it for the
// project report.
type MarkInput struct {
	Kind   string          `json:"kind"`
	Page   *int            `json:"page"`
	Shape  json.RawMessage `json:"shape"`
	Body   string          `json:"body"`
	Colour string          `json:"colour"`
	Report bool            `json:"report"`
}

// MarkEdit changes a mark under its version. A field left out keeps its
// value.
type MarkEdit struct {
	Version int64           `json:"version"`
	Body    *string         `json:"body"`
	Shape   json.RawMessage `json:"shape"`
	Colour  *string         `json:"colour"`
	Report  *bool           `json:"report"`
	// Closed closes a sent comment (true) or reopens it (false): the next
	// revision's column ticks it (CloseMark). It goes on its own.
	Closed *bool `json:"closed"`
}

// The shapes, in page points as displayed (after the page's rotation),
// origin top left, y down: PDF.js's viewport at scale 1. Each carries the
// page's size so the server can check it and the copy can scale it.
type commentShape struct {
	Tip   []float64 `json:"tip"` // null: words alone, no arrow
	At    []float64 `json:"at"`
	Lines []string  `json:"lines"`
	Size  float64   `json:"size"`
	// Width is the arrow's line and twice the block's border, set from the
	// zoom it was made at like a box's (plan section 7). Absent on a comment
	// placed without one; the copy then takes it from the size.
	Width float64 `json:"width,omitempty"`
	// Wrap is the width the screen broke the words at, in text sizes
	// (Narrow, Normal or Wide), and Scale the text size against the zoom's
	// own (Small, Normal or Large). Both are optional and only let the
	// screen show and keep the PM's pick when the words are typed again:
	// the page and the copy draw the saved lines at the saved size.
	Wrap  float64 `json:"wrap,omitempty"`
	Scale float64 `json:"scale,omitempty"`
	PageW float64 `json:"page_w"`
	PageH float64 `json:"page_h"`
}

// The bounds a comment's optional wrap and scale are held within: wider
// than the screen's three steps, so a later step needs no server change.
const (
	markWrapMin, markWrapMax   = 4.0, 80.0
	markScaleMin, markScaleMax = 0.25, 4.0
)

// optionalIn says whether an optional number is absent (0) or within [lo, hi].
func optionalIn(v, lo, hi float64) bool { return v == 0 || (v >= lo && v <= hi) }

type rectShape struct {
	Rect  []float64 `json:"rect"`
	Width float64   `json:"width"`
	PageW float64   `json:"page_w"`
	PageH float64   `json:"page_h"`
}

type pathShape struct {
	Points [][]float64 `json:"points"`
	Width  float64     `json:"width"`
	PageW  float64     `json:"page_w"`
	PageH  float64     `json:"page_h"`
}

// checkMark validates a mark at the boundary and returns its shape as it
// is stored: re-written from the kind's own fields, so nothing else rides
// in it.
func checkMark(kind string, page *int, shape json.RawMessage, body, colour string) (json.RawMessage, error) {
	switch kind {
	case "comment", "box", "cloud", "line", "pen":
	default:
		return nil, markInvalid("kind is comment, box, cloud, line or pen.")
	}
	if colour != "red" && colour != "blue" {
		return nil, markInvalid("colour is red or blue.")
	}
	if !utf8.ValidString(body) || utf8.RuneCountInString(body) > MarkBodyMax {
		return nil, markInvalid("The words are longer than 4,000 characters.")
	}
	if kind == "comment" && strings.TrimSpace(body) == "" {
		return nil, markInvalid("A comment needs words.")
	}
	if page != nil && (*page < 1 || *page > markPageMax) {
		return nil, markInvalid("page is 1 to 5000.")
	}
	if len(shape) > MarkShapeMax {
		return nil, markInvalid("The shape is larger than 64 KB.")
	}
	raw := bytes.TrimSpace(shape)
	empty := len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte("{}"))
	if kind == "comment" && empty {
		// A general comment, or one on a page with no place.
		return json.RawMessage(`{}`), nil
	}
	if page == nil {
		if kind == "comment" {
			return nil, markInvalid("A general comment has no place on a page; give a page for one that has.")
		}
		return nil, markInvalid("A drawn mark needs a page.")
	}
	if empty {
		return nil, markInvalid("A %s needs its shape.", kind)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	bad := func() error { return markInvalid("The shape is not in the form a %s takes.", kind) }
	var out any
	var w, h float64
	var points [][]float64
	switch kind {
	case "comment":
		var c commentShape
		if dec.Decode(&c) != nil || len(c.At) != 2 || (c.Tip != nil && len(c.Tip) != 2) {
			return nil, bad()
		}
		if c.Size <= 0 || c.Size > 288 || c.Width < 0 || c.Width > 72 || len(c.Lines) > 200 {
			return nil, bad()
		}
		if !optionalIn(c.Wrap, markWrapMin, markWrapMax) || !optionalIn(c.Scale, markScaleMin, markScaleMax) {
			return nil, bad()
		}
		n := 0
		for _, l := range c.Lines {
			n += utf8.RuneCountInString(l)
		}
		if n > MarkBodyMax {
			return nil, markInvalid("The words are longer than 4,000 characters.")
		}
		// The page and the copy print the lines, the column and the report
		// the words: they must be the same words.
		if !sameWords(c.Lines, body) {
			return nil, markInvalid("The words drawn on the page are not the comment's words. Type them again.")
		}
		if c.Lines == nil {
			c.Lines = []string{}
		}
		points = [][]float64{c.At}
		if c.Tip != nil {
			points = append(points, c.Tip)
		}
		w, h, out = c.PageW, c.PageH, c
	case "box", "cloud":
		var r rectShape
		if dec.Decode(&r) != nil || len(r.Rect) != 4 || r.Width <= 0 || r.Width > 72 {
			return nil, bad()
		}
		if r.Rect[2] < 0 || r.Rect[3] < 0 {
			return nil, bad()
		}
		points = [][]float64{{r.Rect[0], r.Rect[1]}, {r.Rect[0] + r.Rect[2], r.Rect[1] + r.Rect[3]}}
		w, h, out = r.PageW, r.PageH, r
	case "line", "pen":
		var p pathShape
		if dec.Decode(&p) != nil || p.Width <= 0 || p.Width > 72 {
			return nil, bad()
		}
		if len(p.Points) < 2 || len(p.Points) > MarkPointsMax {
			return nil, markInvalid("A line or a pen stroke has 2 to 2,000 points.")
		}
		for _, pt := range p.Points {
			if len(pt) != 2 {
				return nil, bad()
			}
		}
		points = p.Points
		w, h, out = p.PageW, p.PageH, p
	}
	if dec.More() {
		return nil, bad()
	}
	if !finite(w) || !finite(h) || w <= 0 || h <= 0 || w > markPageSideMax || h > markPageSideMax {
		return nil, markInvalid("The page size in the shape is not a page.")
	}
	for _, pt := range points {
		if !finite(pt[0]) || !finite(pt[1]) || pt[0] < -0.1*w || pt[0] > 1.1*w || pt[1] < -0.1*h || pt[1] > 1.1*h {
			return nil, markInvalid("The shape lies outside the page.")
		}
	}
	canonical, err := json.Marshal(out)
	if err != nil {
		return nil, bad()
	}
	return canonical, nil
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// sameWords says whether a placed comment's lines hold its words, the
// breaks aside: both with every space removed are the same. The screen
// (web/src/marks/geometry.ts wrapLines) only splits and joins at spaces and
// breaks a long word by UTF-16 unit, which can split a character outside
// the BMP into two halves that arrive as U+FFFD; so U+FFFD and characters
// outside the BMP are left out of the comparison too, and a real save is
// never refused for them.
func sameWords(lines []string, body string) bool {
	squeeze := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || r == utf8.RuneError || r > 0xFFFF {
				return -1
			}
			return r
		}, s)
	}
	return squeeze(strings.Join(lines, "")) == squeeze(body)
}

// rewrapComment breaks a placed comment's new words into lines as the
// screen would and keeps the block on its page, so the page, the copy and
// the column never disagree when the words change without a shape (chat's
// documents.comment_edit, or a PATCH of body alone). The lines are as wide,
// in characters, as the widest line was (at least 16); the PM's own breaks
// stay; a word longer than a line is broken. The block is sized from the
// drawing rule (line height 1.3 size, padding 0.35 size, the number's
// square) with 0.6 size a character, a safe width, and moved only as far as
// it must to stay on the page. A shape with no place comes back as it is.
func rewrapComment(shape json.RawMessage, body string) (json.RawMessage, error) {
	if !hasPlace(shape) {
		return shape, nil
	}
	var c commentShape
	if err := json.Unmarshal(shape, &c); err != nil || len(c.At) != 2 {
		return shape, nil // checkMark refuses it in its own words
	}
	width := 16
	for _, l := range c.Lines {
		width = max(width, utf8.RuneCountInString(l))
	}
	lines := wrapWords(body, width)
	for len(lines) > 200 && width < MarkBodyMax {
		width *= 2
		lines = wrapWords(body, width)
	}
	widest := 0
	for _, l := range lines {
		widest = max(widest, utf8.RuneCountInString(l))
	}
	lh, pad := 1.3*c.Size, 0.35*c.Size
	w := pad + lh + pad + 0.6*c.Size*float64(widest) + pad
	h := 2*pad + float64(max(1, len(lines)))*lh
	keep := func(v, size, page float64) float64 {
		return math.Round(math.Min(math.Max(v, 0), math.Max(0, page-size))*100) / 100
	}
	if c.At[0] < 0 || c.At[0]+w > c.PageW {
		c.At[0] = keep(c.At[0], w, c.PageW)
	}
	if c.At[1] < 0 || c.At[1]+h > c.PageH {
		c.At[1] = keep(c.At[1], h, c.PageH)
	}
	c.Lines = lines
	return json.Marshal(c)
}

// wrapWords breaks words into lines of at most width characters: the
// words' own line breaks first, then at spaces, a word longer than a line
// broken where it reaches the edge. Blank lines at either end are dropped,
// as the screen drops them.
func wrapWords(words string, width int) []string {
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(words, "\r\n", "\n"), "\r", "\n"), "\n") {
		current := []rune{}
		for _, word := range strings.Fields(para) {
			w := []rune(word)
			switch {
			case len(current) == 0:
				current = w
			case len(current)+1+len(w) <= width:
				current = append(append(current, ' '), w...)
			default:
				out = append(out, string(current))
				current = w
			}
			for len(current) > width {
				out = append(out, string(current[:width]))
				current = current[width:]
			}
		}
		out = append(out, string(current))
	}
	for len(out) > 1 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	for len(out) > 1 && out[0] == "" {
		out = out[1:]
	}
	return out
}

const markColumns = `m.id::text, m.document_id::text, m.page, m.kind, m.shape, m.body, m.colour, m.number, m.report_at,
 COALESCE(m.sent_message_id::text,''), m.sent_at, m.closed_at, m.created_by::text, m.created_at, m.updated_at, m.version`

func scanMark(row pgx.Row) (DocumentMark, error) {
	var m DocumentMark
	var shape []byte
	err := row.Scan(&m.ID, &m.DocumentID, &m.Page, &m.Kind, &shape, &m.Body, &m.Colour, &m.Number, &m.ReportAt,
		&m.SentMessageID, &m.SentAt, &m.ClosedAt, &m.CreatedBy, &m.CreatedAt, &m.UpdatedAt, &m.Version)
	m.Shape = json.RawMessage(shape)
	return m, err
}

// DocumentMarks lists one document's marks in the order made. A document
// of another project or org is ErrNotFound; a tender sealed until closing
// is FiguresHeldError.
func (s *Store) DocumentMarks(ctx context.Context, org, project, document string) ([]DocumentMark, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(document) {
		return nil, ErrNotFound
	}
	if err := refuseSealed(ctx, s.pool, org, project, []string{document}, time.Now()); err != nil {
		return nil, err
	}
	// One round trip: the document's row, and its marks beside it.
	rows, err := s.pool.Query(ctx, `SELECT m.id IS NOT NULL, `+markColumns+`, mm.number
FROM documents d LEFT JOIN document_marks m ON m.org_id=d.org_id AND m.project_id=d.project_id AND m.document_id=d.id
LEFT JOIN mail_messages mm ON mm.org_id=m.org_id AND mm.project_id=m.project_id AND mm.id=m.sent_message_id
WHERE d.org_id=$1::uuid AND d.project_id=$2::uuid AND d.id=$3::uuid
ORDER BY m.created_at, m.id`, org, project, document)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := false
	out := []DocumentMark{}
	for rows.Next() {
		found = true
		var has bool
		var m DocumentMark
		var shape []byte
		var id, doc, kind, body, colour, sent, by *string
		var created, updated *time.Time
		var version *int64
		if err := rows.Scan(&has, &id, &doc, &m.Page, &kind, &shape, &body, &colour, &m.Number, &m.ReportAt,
			&sent, &m.SentAt, &m.ClosedAt, &by, &created, &updated, &version, &m.SentNumber); err != nil {
			return nil, err
		}
		if !has {
			continue
		}
		m.ID, m.DocumentID, m.Kind, m.Body, m.Colour, m.SentMessageID, m.CreatedBy = *id, *doc, *kind, *body, *colour, *sent, *by
		m.CreatedAt, m.UpdatedAt, m.Version, m.Shape = *created, *updated, *version, json.RawMessage(shape)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return out, nil
}

// ProjectComments lists the project's comments that have words and are
// unsent or flagged for the report, by document and number: what chat
// reads when no document is named.
func (s *Store) ProjectComments(ctx context.Context, org, project string) ([]DocumentMark, error) {
	if !validUUID(org) || !validUUID(project) {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT `+markColumns+` FROM document_marks m
WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid AND m.body<>'' AND (m.sent_message_id IS NULL OR m.report_at IS NOT NULL)
ORDER BY m.document_id, m.number NULLS LAST, m.created_at`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DocumentMark{}
	for rows.Next() {
		m, err := scanMark(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// markTx opens a write on one document of the project: the project lock,
// the document checked to be the project's, and not a sealed tender.
func (s *Store) markTx(ctx context.Context, org, project, document string) (pgx.Tx, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(document) {
		return nil, ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (pgx.Tx, error) {
		tx.Rollback(ctx)
		return nil, err
	}
	if err := lockProject(ctx, tx, org, project); err != nil {
		return fail(err)
	}
	if err := projectDocument(ctx, tx, org, project, document); err != nil {
		return fail(err)
	}
	if err := refuseSealed(ctx, tx, org, project, []string{document}, time.Now()); err != nil {
		return fail(err)
	}
	return tx, nil
}

// nextMarkNumber is the document's next comment number, under the project
// lock. The counter is never put back by Undo, so a number is never reused;
// the marks' own highest is taken too, so a counter behind cannot repeat one.
func nextMarkNumber(ctx context.Context, tx pgx.Tx, org, project, document string) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `INSERT INTO document_mark_numbers AS c (org_id, project_id, document_id, last)
SELECT $1::uuid, $2::uuid, $3::uuid, COALESCE(max(number),0)+1 FROM document_marks WHERE org_id=$1::uuid AND document_id=$3::uuid
ON CONFLICT (org_id, document_id) DO UPDATE SET last = GREATEST(c.last, EXCLUDED.last - 1) + 1
RETURNING last`, org, project, document).Scan(&n)
	return n, err
}

// checkPenPoints refuses a pen mark that would take the document's unsent
// pen points past MarkPenPointsMax, under the project lock the write holds:
// one send draws them all on one copy. except is the mark being edited.
func checkPenPoints(ctx context.Context, tx pgx.Tx, org, project, document, except string, shape json.RawMessage) error {
	var p pathShape
	if err := json.Unmarshal(shape, &p); err != nil {
		return markInvalid("The shape is not in the form a pen takes.")
	}
	var held int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(jsonb_array_length(shape->'points')),0) FROM document_marks
WHERE org_id=$1::uuid AND project_id=$2::uuid AND document_id=$3::uuid AND kind='pen' AND sent_message_id IS NULL
 AND id::text<>$4`, org, project, document, strings.ToLower(except)).Scan(&held); err != nil {
		return err
	}
	if held+len(p.Points) > MarkPenPointsMax {
		return markInvalid("This document has too much pen drawing to add more. Remove some pen marks first.")
	}
	return nil
}

// marksChanged tells screens a document's marks moved.
func (s *Store) marksChanged(ctx context.Context, tx pgx.Tx, org, project, document string) error {
	payload, _ := json.Marshal(map[string]string{"project_id": project, "document_id": document})
	_, err := appendEvent(ctx, s.q.WithTx(tx), org, "marks", "", string(payload))
	return err
}

// CreateMark adds a mark to a document of the project.
func (s *Store) CreateMark(ctx context.Context, org, project, actor, document string, in MarkInput) (DocumentMark, error) {
	if in.Colour == "" {
		in.Colour = "red"
	}
	in.Body = strings.TrimSpace(in.Body)
	shape, err := checkMark(in.Kind, in.Page, in.Shape, in.Body, in.Colour)
	if err != nil {
		return DocumentMark{}, err
	}
	if in.Report && in.Body == "" {
		return DocumentMark{}, markInvalid("Only a comment with words goes in the report.")
	}
	if !validUUID(actor) {
		return DocumentMark{}, ErrNotFound
	}
	tx, err := s.markTx(ctx, org, project, document)
	if err != nil {
		return DocumentMark{}, err
	}
	defer tx.Rollback(ctx)
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM document_marks WHERE org_id=$1::uuid AND project_id=$2::uuid AND document_id=$3::uuid`, org, project, document).Scan(&count); err != nil {
		return DocumentMark{}, err
	}
	if count >= MarksPerDocument {
		return DocumentMark{}, markInvalid("This document has 2,000 marks, the most it takes.")
	}
	if in.Kind == "pen" {
		if err := checkPenPoints(ctx, tx, org, project, document, "", shape); err != nil {
			return DocumentMark{}, err
		}
	}
	var number *int
	if in.Body != "" {
		n, err := nextMarkNumber(ctx, tx, org, project, document)
		if err != nil {
			return DocumentMark{}, err
		}
		number = &n
	}
	m, err := scanMark(tx.QueryRow(ctx, `INSERT INTO document_marks AS m (org_id, id, project_id, document_id, page, kind, shape, body, colour, number, report_at, created_by)
VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, $6, $7::jsonb, $8, $9, $10, CASE WHEN $11 THEN now() END, $12::uuid)
RETURNING `+markColumns, org, newID(), project, document, in.Page, in.Kind, string(shape), in.Body, in.Colour, number, in.Report, actor))
	if err != nil {
		return DocumentMark{}, err
	}
	if err := s.marksChanged(ctx, tx, org, project, document); err != nil {
		return DocumentMark{}, err
	}
	return m, tx.Commit(ctx)
}

// lockedMark reads one mark of the document for a write.
func lockedMark(ctx context.Context, tx pgx.Tx, org, project, document, id string) (DocumentMark, error) {
	if !validUUID(id) {
		return DocumentMark{}, ErrNotFound
	}
	m, err := scanMark(tx.QueryRow(ctx, `SELECT `+markColumns+` FROM document_marks m
WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid AND m.document_id=$3::uuid AND m.id=$4::uuid FOR UPDATE`, org, project, document, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// EditMark changes a mark's words, shape, colour or report flag under its
// version. A sent mark takes only the report flag.
func (s *Store) EditMark(ctx context.Context, org, project, document, id string, in MarkEdit) (DocumentMark, error) {
	if in.Closed != nil {
		return DocumentMark{}, markInvalid("Close or reopen a comment on its own.")
	}
	if in.Body == nil && len(in.Shape) == 0 && in.Colour == nil && in.Report == nil {
		return DocumentMark{}, markInvalid("Nothing to change.")
	}
	tx, err := s.markTx(ctx, org, project, document)
	if err != nil {
		return DocumentMark{}, err
	}
	defer tx.Rollback(ctx)
	m, err := lockedMark(ctx, tx, org, project, document, id)
	if err != nil {
		return m, err
	}
	if in.Version != m.Version {
		return m, ErrVersionConflict
	}
	body, colour, shape := m.Body, m.Colour, m.Shape
	if in.Body != nil {
		body = strings.TrimSpace(*in.Body)
	}
	if in.Colour != nil {
		colour = *in.Colour
	}
	if len(in.Shape) > 0 {
		shape = in.Shape
	}
	if m.Sent() && (body != m.Body || colour != m.Colour || (len(in.Shape) > 0 && !sameJSON(in.Shape, m.Shape))) {
		return m, ErrMarkSent
	}
	if !m.Sent() {
		// New words with no shape: the lines on the page follow them, so
		// the page, the copy and the column cannot disagree.
		if m.Kind == "comment" && len(in.Shape) == 0 && body != m.Body {
			if shape, err = rewrapComment(shape, body); err != nil {
				return m, err
			}
		}
		if shape, err = checkMark(m.Kind, m.Page, shape, body, colour); err != nil {
			return m, err
		}
		if m.Kind == "pen" && len(in.Shape) > 0 && !sameJSON(shape, m.Shape) {
			if err := checkPenPoints(ctx, tx, org, project, document, m.ID, shape); err != nil {
				return m, err
			}
		}
	}
	report := m.ReportAt != nil
	if in.Report != nil {
		report = *in.Report
	}
	if report && body == "" {
		return m, markInvalid("Only a comment with words goes in the report.")
	}
	number := m.Number
	if number == nil && body != "" {
		n, err := nextMarkNumber(ctx, tx, org, project, document)
		if err != nil {
			return m, err
		}
		number = &n
	}
	out, err := scanMark(tx.QueryRow(ctx, `UPDATE document_marks AS m SET body=$5, colour=$6, shape=$7::jsonb, number=$8,
 report_at = CASE WHEN NOT $9 THEN NULL ELSE COALESCE(m.report_at, now()) END,
 updated_at=now(), version=m.version+1
WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid AND m.document_id=$3::uuid AND m.id=$4::uuid
RETURNING `+markColumns, org, project, document, id, body, colour, string(shape), number, report))
	if err != nil {
		return m, frozenMark(err)
	}
	if err := s.marksChanged(ctx, tx, org, project, document); err != nil {
		return m, err
	}
	return out, tx.Commit(ctx)
}

// ErrMarkNotSent refuses closing a comment that has not gone out: only what
// was sent is answered by a later revision.
var ErrMarkNotSent = fmt.Errorf("%w: Only a sent comment is closed. This one has not gone out.", ErrInvalidMark)

// CloseMark closes a sent comment, or reopens it (closed false), under its
// version: the next revision's comments column ticks it (plan section 11).
// Only closed_at and closed_by move, which the trigger allows on a sent
// row; Undo puts them back. A mark of another document, project or org is
// ErrNotFound.
func (s *Store) CloseMark(ctx context.Context, org, project, actor, document, id string, version int64, closed bool) (DocumentMark, error) {
	if !validUUID(actor) {
		return DocumentMark{}, ErrNotFound
	}
	tx, err := s.markTx(ctx, org, project, document)
	if err != nil {
		return DocumentMark{}, err
	}
	defer tx.Rollback(ctx)
	m, err := lockedMark(ctx, tx, org, project, document, id)
	if err != nil {
		return m, err
	}
	if version != m.Version {
		return m, ErrVersionConflict
	}
	if !m.Sent() || m.Body == "" {
		return m, ErrMarkNotSent
	}
	if (m.ClosedAt != nil) == closed {
		return m, nil
	}
	out, err := scanMark(tx.QueryRow(ctx, `UPDATE document_marks AS m SET
 closed_at = CASE WHEN $5 THEN now() END, closed_by = CASE WHEN $5 THEN $6::uuid END,
 updated_at=now(), version=m.version+1
WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid AND m.document_id=$3::uuid AND m.id=$4::uuid
RETURNING `+markColumns, org, project, document, id, closed, actor))
	if err != nil {
		return m, frozenMark(err)
	}
	if err := s.marksChanged(ctx, tx, org, project, document); err != nil {
		return m, err
	}
	return out, tx.Commit(ctx)
}

// OpenSentComments counts, per document, the sent comments with words that
// are not closed: what chat's comments read says is still open.
func (s *Store) OpenSentComments(ctx context.Context, org, project string) (map[string]int, error) {
	out := map[string]int{}
	if !validUUID(org) || !validUUID(project) {
		return out, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT document_id::text, count(*) FROM document_marks
WHERE org_id=$1::uuid AND project_id=$2::uuid AND sent_message_id IS NOT NULL AND closed_at IS NULL AND body<>'' GROUP BY document_id`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// DeleteMark removes an unsent mark. Version 0 deletes whatever version is
// there; any other must match.
func (s *Store) DeleteMark(ctx context.Context, org, project, document, id string, version int64) error {
	tx, err := s.markTx(ctx, org, project, document)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	m, err := lockedMark(ctx, tx, org, project, document, id)
	if err != nil {
		return err
	}
	if m.Sent() {
		return ErrMarkSent
	}
	if version != 0 && version != m.Version {
		return ErrVersionConflict
	}
	if _, err := tx.Exec(ctx, `DELETE FROM document_marks WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid`, org, project, id); err != nil {
		return frozenMark(err)
	}
	if err := s.marksChanged(ctx, tx, org, project, document); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// frozenMark is the trigger's refusal of a sent mark, in plain words.
func frozenMark(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23514" && strings.Contains(pg.Message, "sent comment") {
		return ErrMarkSent
	}
	return err
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ra, _ := json.Marshal(x)
	rb, _ := json.Marshal(y)
	return bytes.Equal(ra, rb)
}

// markCounts sets each view's unsent comments: comments with words and a
// place on a page that have not gone out on a message, what Send would
// carry (Drawn). A general comment is not counted: it is never sent. One
// query for the whole list.
func (s *Store) markCounts(ctx context.Context, org, project string, views []DocumentView) error {
	if len(views) == 0 {
		return nil
	}
	ids := make([]string, len(views))
	for i, v := range views {
		ids[i] = v.ID
	}
	rows, err := s.pool.Query(ctx, `SELECT m.document_id::text, count(*) FROM document_marks m
WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid AND m.document_id=ANY($3::uuid[]) AND m.sent_message_id IS NULL AND m.body<>''
 AND `+markDrawnSQL+` GROUP BY m.document_id`, org, project, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		counts[id] = n
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range views {
		views[i].UnsentComments = counts[views[i].ID]
	}
	return nil
}

// touchMarksAfterUndo tells screens each document whose marks an undo put
// back.
func (s *Store) touchMarksAfterUndo(ctx context.Context, tx pgx.Tx, org, project string, log []changeRow) error {
	for _, doc := range rowField(log, map[string]string{"document_marks": "document_id"}) {
		if err := s.marksChanged(ctx, tx, org, project, doc); err != nil {
			return err
		}
	}
	return nil
}
