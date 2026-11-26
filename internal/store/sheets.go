package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/db"
)

type DrawingExpansion struct {
	SourceID  string `json:"source_id"`
	PageCount int    `json:"page_count"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	// Manual is set when the user asked for the split.
	Manual bool `json:"manual,omitempty"`
	// CanSplit offers the user a split of a set the automatic split stopped on
	// because one page was not confirmed as a drawing.
	CanSplit bool `json:"can_split,omitempty"`
}

// unconfirmedSuffix ends the reason the automatic split records when a page
// is not confirmed as a drawing. It is what makes a set splittable by hand.
const unconfirmedSuffix = "was not confirmed as a drawing or schedule within this drawing set. The original is retained as one document."

// UnconfirmedPageReason is the stop reason for page, which the user can
// override with a manual split.
func UnconfirmedPageReason(page int) string {
	return fmt.Sprintf("Page %d %s", page, unconfirmedSuffix)
}

// ErrNotSplittable means the document is not a drawing set stopped on an
// unconfirmed page.
var ErrNotSplittable = errors.New("document cannot be split")

type SheetWrite struct {
	SHA256    []byte
	ByteSize  int64
	Decisions []DecisionWrite
	PriorID   string
}

// DrawingSetPageKind admits schedules as sheets of an already confirmed drawing
// set. It does not make standalone schedules or reports eligible for splitting.
func DrawingSetPageKind(kind, band string) bool {
	return (kind == "drawing" || kind == "schedule") && (band == "amber" || band == "green")
}

func (s *Store) RetryDrawingExpansion(ctx context.Context, orgID, sourceID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE drawing_expansions e SET status='pending',reason='' WHERE org_id=$1::uuid AND source_id=$2::uuid AND (status='review' OR (status='complete' AND page_count>(SELECT count(*) FROM drawing_sheets sh WHERE sh.org_id=e.org_id AND sh.source_id=e.source_id)))`, orgID, sourceID)
	return err
}

// SplitDrawingSet queues a manual split of a set the automatic split stopped
// on. The existing background worker does the reading.
func (s *Store) SplitDrawingSet(ctx context.Context, orgID, sourceID string) error {
	// A tender sealed until closing is not split: each sheet would be a
	// new document to open.
	if t, err := sealedDocument(ctx, s.pool, orgID, sourceID, time.Now()); err != nil {
		return err
	} else if t != nil {
		return FiguresHeldError{ClosesAt: t.ClosesAt, Document: true}
	}
	tag, err := s.pool.Exec(ctx, `UPDATE drawing_expansions SET status='pending',reason='',manual=true
	WHERE org_id=$1::uuid AND source_id=$2::uuid AND status='review' AND NOT manual AND right(reason,$3)=$4`,
		orgID, sourceID, len(unconfirmedSuffix), unconfirmedSuffix)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotSplittable
	}
	return nil
}

func (s *Store) DrawingExpansion(ctx context.Context, orgID, sourceID string) (DrawingExpansion, error) {
	var out DrawingExpansion
	var present int
	err := s.pool.QueryRow(ctx, `SELECT source_id::text,page_count,status,reason,manual,(SELECT count(*) FROM drawing_sheets sh WHERE sh.org_id=e.org_id AND sh.source_id=e.source_id) FROM drawing_expansions e WHERE org_id=$1::uuid AND source_id=$2::uuid`, orgID, sourceID).Scan(&out.SourceID, &out.PageCount, &out.Status, &out.Reason, &out.Manual, &present)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	if err == nil {
		out.checkPresent(present)
	}
	return out, err
}

func (e *DrawingExpansion) checkPresent(present int) {
	if e.Status == "complete" && present < e.PageCount {
		e.Status = "review"
		e.Reason = fmt.Sprintf("%d of %d sheets remain listed. Retry sheet processing to restore missing pages from the original.", present, e.PageCount)
	}
	e.CanSplit = e.Status == "review" && !e.Manual && strings.HasSuffix(e.Reason, unconfirmedSuffix)
}

// ExistingDrawingPages lets recovery skip surviving sheets and their edits.
func (s *Store) ExistingDrawingPages(ctx context.Context, orgID, sourceID string) (map[int]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT page_number FROM drawing_sheets WHERE org_id=$1::uuid AND source_id=$2::uuid`, orgID, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var page int
		if err := rows.Scan(&page); err != nil {
			return nil, err
		}
		out[page] = true
	}
	return out, rows.Err()
}

func (s *Store) PendingDrawingExpansions(ctx context.Context) ([]PendingIntake, error) {
	rows, err := s.pool.Query(ctx, `SELECT org_id::text,source_id::text FROM drawing_expansions WHERE status='pending' ORDER BY org_id,source_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingIntake
	for rows.Next() {
		var p PendingIntake
		if err := rows.Scan(&p.OrgID, &p.DocumentID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ReviewDrawingExpansion(ctx context.Context, orgID, sourceID, reason string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `UPDATE drawing_expansions SET status='review',reason=$3 WHERE org_id=$1::uuid AND source_id=$2::uuid AND status='pending'`, orgID, sourceID, reason)
	if err != nil {
		return err
	}
	if _, err = appendEvent(ctx, db.New(tx), orgID, "sheets", sourceID, `{}`); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) sheetViews(ctx context.Context, orgID, projectID string, views []DocumentView) error {
	byID := make(map[string]*DocumentView, len(views))
	for i := range views {
		byID[views[i].ID] = &views[i]
	}
	rows, err := s.pool.Query(ctx, `SELECT e.source_id::text,e.page_count,e.status,e.reason,e.manual,d.filename,
	COALESCE(sh.document_id::text,''),COALESCE(sh.page_number,0),count(sh.document_id) OVER (PARTITION BY e.source_id)
	FROM drawing_expansions e JOIN documents d ON d.org_id=e.org_id AND d.id=e.source_id
	LEFT JOIN drawing_sheets sh ON sh.org_id=e.org_id AND sh.source_id=e.source_id
	WHERE e.org_id=$1::uuid AND d.project_id=$2::uuid`, orgID, projectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e DrawingExpansion
		var filename, child string
		var page, present int
		if err := rows.Scan(&e.SourceID, &e.PageCount, &e.Status, &e.Reason, &e.Manual, &filename, &child, &page, &present); err != nil {
			return err
		}
		if v := byID[e.SourceID]; v != nil {
			e.checkPresent(present)
			v.Expansion = &e
		}
		if v := byID[child]; v != nil {
			v.SourceID = e.SourceID
			v.SourceFilename = filename
			v.SheetPage = page
			v.SheetTotal = e.PageCount
		}
	}
	return rows.Err()
}

// PublishDrawingSheets commits all pages together. The source lock serialises
// duplicate workers. A failure leaves the source intact and no partial schedule.
func (s *Store) PublishDrawingSheets(ctx context.Context, orgID, sourceID string, sheets []SheetWrite) error {
	if len(sheets) < 2 || len(sheets) > 200 {
		return errors.New("invalid sheet count")
	}
	var manual bool
	validateSheet := func(sheet SheetWrite) error {
		if len(sheet.SHA256) != 32 || sheet.ByteSize <= 0 {
			return ErrMetadata
		}
		if manual {
			// The user confirmed the set; each page keeps Jev's own reading.
			return nil
		}
		drawing := false
		for _, d := range sheet.Decisions {
			if d.Field == "kind" && DrawingSetPageKind(d.Value, d.Band) {
				drawing = true
			}
		}
		if !drawing {
			return errors.New("sheet kind is not admitted within a drawing set")
		}
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := lockDocumentProject(ctx, tx, orgID, sourceID); err != nil {
		return err
	}
	q := db.New(tx)
	doc, err := q.LockFilingDocument(ctx, db.LockFilingDocumentParams{OrgID: orgID, ID: sourceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var count int
	var status string
	err = tx.QueryRow(ctx, `SELECT page_count,status,manual FROM drawing_expansions WHERE org_id=$1::uuid AND source_id=$2::uuid FOR UPDATE`, orgID, sourceID).Scan(&count, &status, &manual)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status == "complete" {
		return nil
	}
	if status != "pending" || count != len(sheets) {
		return errors.New("expansion state changed")
	}
	var admitted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM decisions WHERE org_id=$1::uuid AND document_id=$2::uuid AND field='kind' AND value='drawing' AND band IN ('green','amber'))`, orgID, sourceID).Scan(&admitted); err != nil {
		return err
	}
	if !admitted {
		return errors.New("source kind changed during expansion")
	}
	// A container is not a sheet identity. Release its first-page identity in
	// the same transaction that publishes the independently classified children.
	if _, err = tx.Exec(ctx, `UPDATE documents SET status='split',document_number=NULL,revision=NULL WHERE org_id=$1::uuid AND id=$2::uuid`, orgID, sourceID); err != nil {
		return err
	}
	for page, sheet := range sheets {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM drawing_sheets WHERE org_id=$1::uuid AND source_id=$2::uuid AND page_number=$3)`, orgID, sourceID, page+1).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := validateSheet(sheet); err != nil {
			return err
		}
		fileID := newID()
		err = tx.QueryRow(ctx, `INSERT INTO files(org_id,id,project_id,sha256,byte_size,media_type)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,'application/pdf')
		ON CONFLICT(org_id,project_id,sha256) DO UPDATE SET sha256=EXCLUDED.sha256 RETURNING id::text`, orgID, fileID, doc.ProjectID, sheet.SHA256, sheet.ByteSize).Scan(&fileID)
		if err != nil {
			return err
		}
		child, err := insertFiling(ctx, q, orgID, fileID, CommitIntake{ProjectID: doc.ProjectID, Filename: fmt.Sprintf("Sheet %d.pdf", page+1), SHA256: sheet.SHA256, ByteSize: sheet.ByteSize, MediaType: "application/pdf"})
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE documents SET identity_page=$3 WHERE org_id=$1::uuid AND id=$2::uuid`, orgID, child.DocumentID, page+1); err != nil {
			return err
		}
		if _, err = commitFilingTx(ctx, tx, orgID, child.DocumentID, CommitFiling{Decisions: sheet.Decisions, PriorID: sheet.PriorID}); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO drawing_sheets(org_id,source_id,page_number,document_id) VALUES($1::uuid,$2::uuid,$3,$4::uuid)`, orgID, sourceID, page+1, child.DocumentID); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE drawing_expansions SET status='complete',reason='' WHERE org_id=$1::uuid AND source_id=$2::uuid`, orgID, sourceID); err != nil {
		return err
	}
	if _, err = appendEvent(ctx, q, orgID, "sheets", sourceID, `{}`); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
