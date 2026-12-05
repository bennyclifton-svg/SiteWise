package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"sitewise/internal/db"
)

// Sending comments (docs/plans/2026-12-05-document-comments.md, section 8,
// "The send"). The send reads each listed document's unsent marks drawn on
// a page, draws them on a copy, and queues the message; in the same
// transaction the marks it drew take the message and are frozen from then
// (migration 104's trigger). A comment with no place is never sent. Nothing
// here calls Jev or the model.

// ErrMarksMoved: a mark drawn on a copy was edited or removed, or sent by
// another send, between the drawing and the queueing. Nothing was queued.
var ErrMarksMoved = errors.New("the comments changed while the copies were made")

// MarkSeal is one mark as it was drawn on a copy: frozen only if it is
// still that version and still unsent when the message is queued.
type MarkSeal struct {
	ID      string
	Version int64
}

// MarksToSend are the listed documents' marks a send carries: drawn on a
// page (DocumentMark.Drawn) and not yet gone out on a message, by document,
// each document's in the order made. A comment with no place is never
// among them: it is the PM's own note and is never sealed. A document of
// another project or org has none; the send checks the documents
// themselves (SendableDocuments).
func (s *Store) MarksToSend(ctx context.Context, org, project string, documents []string) (map[string][]DocumentMark, error) {
	out := map[string][]DocumentMark{}
	if !validUUID(org) || !validUUID(project) || len(documents) == 0 {
		return out, nil
	}
	for _, id := range documents {
		if !validUUID(id) {
			return nil, ErrNotFound
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT `+markColumns+` FROM document_marks m
WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid AND m.document_id=ANY($3::uuid[]) AND m.sent_message_id IS NULL
ORDER BY m.created_at, m.id`, org, project, lower(documents))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanMark(rows)
		if err != nil {
			return nil, err
		}
		if !m.Drawn() {
			continue
		}
		out[m.DocumentID] = append(out[m.DocumentID], m)
	}
	return out, rows.Err()
}

// SendableDocuments are the listed documents as Send reads them (filed,
// this project's, each once, not a sealed tender), with their bytes' hash:
// what a send with comments draws on. The queue checks them again.
func (s *Store) SendableDocuments(ctx context.Context, org, project string, ids []string) ([]SentDocument, error) {
	if !validUUID(org) || !validUUID(project) {
		return nil, ErrNotFound
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	docs, err := sentDocuments(ctx, tx, org, project, ids, false)
	if err != nil {
		return nil, err
	}
	if err := refuseSealed(ctx, tx, org, project, ids, time.Now()); err != nil {
		return nil, err
	}
	return docs, nil
}

// MailOrigin is where a document came from, for Send's To: the sender of
// the message it arrived on, else the firm of the submission it was lodged
// as. Both empty when it came another way.
type MailOrigin struct {
	Sender               string
	FirmName, FirmEmail string
}

// DocumentOrigins reads each listed document's origin in one query.
func (s *Store) DocumentOrigins(ctx context.Context, org, project string, documents []string) (map[string]MailOrigin, error) {
	out := map[string]MailOrigin{}
	if !validUUID(org) || !validUUID(project) || len(documents) == 0 {
		return out, nil
	}
	for _, id := range documents {
		if !validUUID(id) {
			return nil, ErrNotFound
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT d.id::text,
 COALESCE((SELECT m.sender FROM mail_parts p JOIN mail_messages m ON m.org_id=p.org_id AND m.id=p.message_id
   WHERE p.org_id=d.org_id AND p.document_id=d.id AND m.project_id=d.project_id AND m.direction='in' AND m.status='filed'
   ORDER BY m.received_at LIMIT 1),''),
 COALESCE(f.name,''), COALESCE(f.email,'')
FROM documents d
LEFT JOIN LATERAL (SELECT f.name, f.email FROM submissions s JOIN firms f ON f.org_id=s.org_id AND f.id=s.firm_id
   WHERE s.org_id=d.org_id AND s.project_id=d.project_id AND s.document_id=d.id AND f.email<>''
   ORDER BY s.created_at LIMIT 1) f ON true
WHERE d.org_id=$1::uuid AND d.project_id=$2::uuid AND d.id=ANY($3::uuid[])`, org, project, lower(documents))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var o MailOrigin
		if err := rows.Scan(&id, &o.Sender, &o.FirmName, &o.FirmEmail); err != nil {
			return nil, err
		}
		if o.Sender != "" || o.FirmEmail != "" {
			out[id] = o
		}
	}
	return out, rows.Err()
}

// freezeMarksTx gives every sealed mark the message it went on, in the
// transaction that queues the message: a mark that moved since it was drawn
// refuses the whole send, so nothing is frozen that the copy does not show.
// Only a mark on a document the message lists is frozen. Each document
// whose marks froze tells its screens.
func freezeMarksTx(ctx context.Context, tx pgx.Tx, org, project, message string, documents []string, seals []MarkSeal, now time.Time) error {
	if len(seals) == 0 {
		return nil
	}
	ids := make([]string, len(seals))
	versions := make([]int64, len(seals))
	for i, m := range seals {
		if !validUUID(m.ID) {
			return ErrNotFound
		}
		ids[i], versions[i] = m.ID, m.Version
	}
	rows, err := tx.Query(ctx, `UPDATE document_marks m SET sent_message_id=$3::uuid, sent_at=$4, updated_at=$4, version=m.version+1
FROM unnest($5::uuid[], $6::bigint[]) AS w(id, version)
WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid AND m.id=w.id AND m.version=w.version AND m.sent_message_id IS NULL
 AND m.document_id=ANY($7::uuid[])
RETURNING m.document_id::text`, org, project, message, now, ids, versions, lower(documents))
	if err != nil {
		return err
	}
	frozen := 0
	docs := map[string]bool{}
	var order []string
	for rows.Next() {
		var doc string
		if err := rows.Scan(&doc); err != nil {
			rows.Close()
			return err
		}
		frozen++
		if !docs[doc] {
			docs[doc] = true
			order = append(order, doc)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if frozen != len(seals) {
		return ErrMarksMoved
	}
	q := db.New(tx)
	for _, doc := range order {
		payload, _ := json.Marshal(map[string]string{"project_id": project, "document_id": doc})
		if _, err := appendEvent(ctx, q, org, "marks", "", string(payload)); err != nil {
			return fmt.Errorf("marks event: %w", err)
		}
	}
	return nil
}
