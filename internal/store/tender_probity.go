package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Probity of what firms are sent (tender plan rule 6 and the first live
// simulation run, testing/synthetic/FINDINGS.md F56 and F58). A firm's
// tender path (Release's transmittal, its link page, Download all and the
// addenda) never carries another firm's prices, and a tender lodged on a
// released package is never deleted. Nothing here calls Jev or the model.

// commercialDocSQL is the condition on the document alias x that it is
// commercial: filed as kind "commercial" (a fee proposal, a quote, a tender,
// an invoice), the document of a submission (a proposal or tender dropped
// on a row or lodged through a link, or a sheet of one) that is not marked
// "not a proposal", or the file of an invoice or payment claim.
func commercialDocSQL(x string) string {
	return `(EXISTS(SELECT 1 FROM decisions ck WHERE ck.org_id=` + x + `.org_id AND ck.document_id=` + x + `.id AND ck.field='kind' AND ck.value='commercial')
 OR EXISTS(SELECT 1 FROM submissions cs WHERE cs.org_id=` + x + `.org_id AND cs.status<>'not_proposal'
   AND (cs.document_id=` + x + `.id OR cs.document_id IN (SELECT sh.source_id FROM drawing_sheets sh WHERE sh.org_id=` + x + `.org_id AND sh.document_id=` + x + `.id)))
 OR EXISTS(SELECT 1 FROM invoices ci WHERE ci.org_id=` + x + `.org_id AND ci.file_id=` + x + `.file_id))`
}

// CommercialDocumentError refuses a firm-facing send that lists a
// commercial document. It is a conflict (409) and names the document.
type CommercialDocumentError struct {
	Filename string
}

func (e CommercialDocumentError) Error() string {
	return e.Filename + " is a fee proposal, quote, tender, invoice or claim. It is never sent to tenderers: take it off the transmittal or the addendum."
}

func (e CommercialDocumentError) Is(target error) bool { return target == ErrConflict }

// commercialDocuments are the commercial documents among ids, by id (lower
// case), with each one's filename.
func commercialDocuments(ctx context.Context, q querier, org, project string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT d.id::text, d.filename FROM documents d
WHERE d.org_id=$1::uuid AND d.project_id=$2::uuid AND d.id::text=ANY($3::text[]) AND `+commercialDocSQL("d"), org, project, lowerAll(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// refuseCommercial is CommercialDocumentError for the first commercial
// document in ids, in their order.
func refuseCommercial(ctx context.Context, q querier, org, project string, ids []string) error {
	found, err := commercialDocuments(ctx, q, org, project, ids)
	if err != nil || len(found) == 0 {
		return err
	}
	for _, id := range ids {
		if name, ok := found[strings.ToLower(id)]; ok {
			return CommercialDocumentError{Filename: name}
		}
	}
	return nil
}

// withoutCommercial is ids less the commercial documents: the guest page's
// backstop, for an issue frozen before Release refused them.
func withoutCommercial(ctx context.Context, q querier, org, project string, ids []string) ([]string, error) {
	found, err := commercialDocuments(ctx, q, org, project, ids)
	if err != nil || len(found) == 0 {
		return ids, err
	}
	kept := []string{}
	for _, id := range ids {
		if _, ok := found[strings.ToLower(id)]; !ok {
			kept = append(kept, id)
		}
	}
	return kept, nil
}

func lowerAll(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strings.ToLower(id)
	}
	return out
}

// LodgedTenderError refuses deleting a tender lodged on a released
// package: the record of what was received is kept at any time, after
// closing and after award too (plan rule 6). Withdraw is the way out.
type LodgedTenderError struct {
	Filename string
}

func (e LodgedTenderError) Error() string {
	return e.Filename + " is a tender lodged on a released package. A lodged tender is kept with the tender record and never deleted; withdraw it instead."
}

func (e LodgedTenderError) Is(target error) bool { return target == ErrConflict }

// refuseLodged is LodgedTenderError when any of ids (or a drawing set they
// would take with them) is the document of a submission, in any status but
// "not a proposal", on a package whose tender was released.
func refuseLodged(ctx context.Context, q querier, org, project string, ids []string) error {
	var name string
	err := q.QueryRow(ctx, `SELECT d.filename FROM documents d
JOIN submissions s ON s.org_id=d.org_id AND s.project_id=d.project_id AND s.status<>'not_proposal'
JOIN package_tenders t ON t.org_id=s.org_id AND t.package_id=s.package_id AND t.released_at IS NOT NULL
WHERE d.org_id=$1::uuid AND d.project_id=$2::uuid
  AND (s.document_id=d.id OR s.document_id IN (SELECT sh.source_id FROM drawing_sheets sh WHERE sh.org_id=d.org_id AND sh.document_id=d.id))
  AND (d.id::text=ANY($3::text[]) OR d.id IN (SELECT ds.document_id FROM drawing_sheets ds WHERE ds.org_id=d.org_id AND ds.source_id::text=ANY($3::text[])))
ORDER BY d.filename LIMIT 1`, org, project, lowerAll(ids)).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return LodgedTenderError{Filename: name}
}
