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

// The parts of the one commercial rule, on the document alias x.
func commercialParts(x string) (kindByPM, kindAny, onTender, submission, placed, invoice string) {
	kind := `EXISTS(SELECT 1 FROM decisions ck WHERE ck.org_id=` + x + `.org_id AND ck.document_id=` + x + `.id AND ck.field='kind' AND ck.value='commercial'`
	kindByPM = kind + ` AND ck.decided_by='user')`
	kindAny = kind + `)`
	onTender = `EXISTS(SELECT 1 FROM package_tenders rt WHERE rt.org_id=` + x + `.org_id AND rt.request_document_id=` + x + `.id)`
	sub := `EXISTS(SELECT 1 FROM submissions cs WHERE cs.org_id=` + x + `.org_id AND cs.status<>'not_proposal'
   AND (cs.document_id=` + x + `.id OR cs.document_id IN (SELECT sh.source_id FROM drawing_sheets sh WHERE sh.org_id=` + x + `.org_id AND sh.document_id=` + x + `.id))`
	submission = sub + `)`
	placed = sub + `
   AND EXISTS(SELECT 1 FROM submission_decisions sd WHERE sd.org_id=cs.org_id AND sd.submission_id=cs.id AND sd.decided_by='user' AND sd.field IN ('package','firm_name')))`
	invoice = `EXISTS(SELECT 1 FROM invoices ci WHERE ci.org_id=` + x + `.org_id AND ci.file_id=` + x + `.file_id)`
	return
}

// commercialDocSQL is the condition on the document alias x that it is
// commercial: filed as kind "commercial" (a fee proposal, a quote, a tender,
// an invoice), the document of a submission (a proposal or tender dropped
// on a row or lodged through a link, or a sheet of one) that is not marked
// "not a proposal", or the file of an invoice or payment claim.
//
// A tender's own tender document (package_tenders.request_document_id) is
// the PM's request, which reads like a tender: on it only a kind the PM set
// and a submission the PM or a firm's link placed count; a kind Jev or a
// rule decided does not (F62). Release, the PATCH check, the link page and
// the download all read this one rule.
func commercialDocSQL(x string) string {
	kindByPM, kindAny, onTender, submission, placed, invoice := commercialParts(x)
	return `(` + kindByPM + `
 OR (NOT ` + onTender + ` AND (` + kindAny + ` OR ` + submission + `))
 OR ` + placed + `
 OR ` + invoice + `)`
}

// commercialByReadingSQL: x is commercial only because SiteWise read its
// kind as commercial (Jev or a rule), so the PM can correct the kind.
func commercialByReadingSQL(x string) string {
	kindByPM, kindAny, _, submission, _, invoice := commercialParts(x)
	return `(` + kindAny + ` AND NOT ` + kindByPM + ` AND NOT ` + submission + ` AND NOT ` + invoice + `)`
}

// CommercialDocumentError refuses a firm-facing send that lists a
// commercial document. It is a conflict (409) and names the document.
// ByReading: only SiteWise's reading of its kind made it commercial.
type CommercialDocumentError struct {
	Filename  string
	ByReading bool
}

func (e CommercialDocumentError) Error() string {
	if e.ByReading {
		return "SiteWise read " + e.Filename + " as a quote or tender; if it isn't, correct its kind in Documents, or take it off the list."
	}
	return e.Filename + " is a fee proposal, quote, tender, invoice or claim. It is never sent to tenderers: take it off the transmittal or the addendum."
}

func (e CommercialDocumentError) Is(target error) bool { return target == ErrConflict }

// commercialDocuments are the commercial documents among ids, by id (lower
// case), each as the error that names it.
func commercialDocuments(ctx context.Context, q querier, org, project string, ids []string) (map[string]CommercialDocumentError, error) {
	out := map[string]CommercialDocumentError{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT d.id::text, d.filename, `+commercialByReadingSQL("d")+` FROM documents d
WHERE d.org_id=$1::uuid AND d.project_id=$2::uuid AND d.id::text=ANY($3::text[]) AND `+commercialDocSQL("d"), org, project, lowerAll(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var e CommercialDocumentError
		if err := rows.Scan(&id, &e.Filename, &e.ByReading); err != nil {
			return nil, err
		}
		out[id] = e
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
		if e, ok := found[strings.ToLower(id)]; ok {
			return e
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
