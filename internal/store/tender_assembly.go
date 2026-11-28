package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/procurement"
	"sitewise/internal/proposals"
)

// Tender assembly (docs/plans/2026-11-29-tender-assembly.md, slice 1): the
// tender row holds what the firms download (the transmittal), the tender
// document when it is the PM's own file, and the questions close; the RFP
// or RFT is only the document's words and prints the tender's list. Release
// freezes the list. Nothing here calls Jev or the model.

// TenderBlockedError refuses a Release the release check stops, in the
// check's own words.
type TenderBlockedError struct{ Words string }

func (e TenderBlockedError) Error() string { return e.Words }

func (e TenderBlockedError) Is(target error) bool { return target == ErrConflict }

// requestForKind is the request a package's own tender document answers:
// a consultant's request for proposal, else a request for tender.
func requestForKind(kind string) string {
	if kind == "services" {
		return "rfp"
	}
	return "rft"
}

// assemble settles the tender document and what a firm's link lists, from
// the tender row and the RFP or RFT read.
func (st *tenderState) assemble() {
	st.docs = idList(unique(lowerAll(st.docs)))
	st.requestDoc = strings.ToLower(st.requestDoc)
	switch {
	case st.requestDoc != "":
		// The PM's own tender document: the RFP's issue, fields and dates
		// are not this tender's. Its contact is the releasing user's and
		// its validity unknown (plan 4.1).
		st.issued = true
		st.fields, st.fieldSource = map[string]string{}, map[string]string{}
		st.report.IssueID, st.report.IssueNumber, st.report.IssuedAt = "", 0, nil
		st.report.Request = requestForKind(st.kind)
		st.report.RequestKind = RequestOwnDocument
		st.tender.RequestKind, st.tender.RequestID = RequestOwnDocument, st.requestDoc
	case st.report.ReportID != "":
		st.report.RequestKind = RequestReport
		st.tender.RequestKind, st.tender.RequestID, st.tender.RequestTitle = RequestReport, st.report.ReportID, st.report.ReportTitle
	default:
		st.report.Request = requestForKind(st.kind)
	}
	st.report.DocumentIDs = st.sendList()
}

// sendList is what a firm's link lists: before Release the own tender
// document first, then the tender's list; after it what Release froze.
func (st *tenderState) sendList() []string {
	if st.tender.ReleasedAt != nil {
		if st.releasedDocs != nil {
			return idList(unique(lowerAll(st.releasedDocs)))
		}
		// Released before 095 with nothing frozen: the issue's transmittal,
		// as the link listed then.
		return idList(append([]string{}, st.issuedDocs...))
	}
	list := []string{}
	if st.requestDoc != "" {
		list = append(list, st.requestDoc)
	}
	return idList(unique(append(list, st.docs...)))
}

func idList(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}

// readListedDocuments fills each state's docInfo: every listed document
// still in Documents, with its filename and filing status.
func readListedDocuments(ctx context.Context, tx pgx.Tx, org, project string, ids []string, states map[string]*tenderState) error {
	ids = unique(lowerAll(ids))
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT id::text, filename, status, reason FROM documents WHERE org_id=$1::uuid AND project_id=$2::uuid AND id::text=ANY($3::text[])`, org, project, ids)
	if err != nil {
		return err
	}
	found := map[string]listedDocument{}
	for rows.Next() {
		var id string
		var d listedDocument
		if err := rows.Scan(&id, &d.filename, &d.status, &d.reason); err != nil {
			rows.Close()
			return err
		}
		found[id] = d
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, st := range states {
		for _, id := range append(append([]string{}, st.docs...), st.report.DocumentIDs...) {
			if d, ok := found[id]; ok {
				st.docInfo[id] = d
			}
		}
	}
	return nil
}

// countTenderQueries counts each package's tender queries on the register
// in the caller's snapshot: every one not withdrawn, and those still open.
func countTenderQueries(ctx context.Context, tx pgx.Tx, org, project, pkg string, states map[string]*tenderState) error {
	rows, err := tx.Query(ctx, `SELECT i.package_id::text, count(*) FILTER (WHERE i.status<>'withdrawn'), count(*) FILTER (WHERE i.status='open')
FROM project_delivery_items i
WHERE i.org_id=$1::uuid AND i.project_id=$2::uuid AND i.kind='tender_query' AND i.retired_at IS NULL AND i.package_id IS NOT NULL AND ($3='' OR i.package_id::text=$3)
GROUP BY 1`, org, project, pkg)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var all, open int
		if err := rows.Scan(&p, &all, &open); err != nil {
			return err
		}
		if st := states[p]; st != nil {
			st.tender.Queries, st.tender.QueriesOpen = all, open
		}
	}
	return rows.Err()
}

// documentBlockers is what stops Release in the tender document and the
// list (plan 4.1), before the firms' own blockers.
func (st *tenderState) documentBlockers() []string {
	out := []string{}
	title := st.report.ReportTitle
	switch {
	case st.requestDoc != "":
		if _, ok := st.docInfo[st.requestDoc]; !ok {
			out = append(out, "The tender document was removed from Documents. Choose another.")
		}
	case st.report.ReportID == "":
		out = append(out, "Choose the tender document.")
	case st.report.IssueID == "":
		out = append(out, "Finalise "+title+" first.")
	case !sameSet(st.issuedDocs, st.docs):
		out = append(out, fmt.Sprintf("%s issue %d lists other documents. Finalise a new revision, or put the list back.", title, st.report.IssueNumber))
	}
	// A document stored but not filed (a format SiteWise cannot read, or no
	// text) is still a file the firm can download: it goes as it is.
	removed := 0
	for _, id := range st.report.DocumentIDs {
		d, ok := st.docInfo[id]
		switch {
		case !ok:
			if id != st.requestDoc {
				removed++
			}
		case d.status == StatusPending:
			out = append(out, "Wait for "+d.filename+" to finish filing.")
		case d.status == StatusSplit:
			// A drawing set split into sheets is a container; its sheets
			// are the documents a firm downloads.
			out = append(out, d.filename+" was split into sheets; list its sheets instead.")
		case d.status == StatusNotFiled && d.reason == GuestHoldReason:
			out = append(out, d.filename+" is a firm's upload held for checking. Take it off the list.")
		}
	}
	switch {
	case removed == 1:
		out = append(out, "A listed document was removed from Documents. Take it off the list.")
	case removed > 1:
		out = append(out, fmt.Sprintf("%d listed documents were removed from Documents. Take them off the list.", removed))
	}
	for _, name := range st.commercial {
		out = append(out, CommercialDocumentError{Filename: name}.Error())
	}
	return out
}

// sameSet says whether two id lists hold the same ids, in any order.
func sameSet(a, b []string) bool {
	a, b = unique(lowerAll(a)), unique(lowerAll(b))
	if len(a) != len(b) {
		return false
	}
	in := map[string]bool{}
	for _, id := range a {
		in[id] = true
	}
	for _, id := range b {
		if !in[id] {
			return false
		}
	}
	return true
}

// notProposals marks not_proposal each submission the proposal reader
// opened on one of these documents that nobody placed: no firm or package
// the PM (or a firm's own link) named. The PM listing a document on a
// tender, or naming it the tender document, says it is not a firm's price
// (tender assembly review I2). A placed proposal stays one and is refused.
// Inside a marked change the move is captured (096), so Undo puts it back.
func notProposals(ctx context.Context, tx pgx.Tx, org, project string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE submissions s SET status='not_proposal', updated_at=now(), version=version+1
WHERE s.org_id=$1::uuid AND s.project_id=$2::uuid AND s.document_id::text=ANY($3::text[])
  AND s.status IN ('reading','received','needs_review')
  AND NOT EXISTS(SELECT 1 FROM submission_decisions d WHERE d.org_id=s.org_id AND d.submission_id=s.id AND d.decided_by='user' AND d.field IN ($4,$5))`,
		org, project, lowerAll(ids), proposals.FieldPackage, proposals.FieldFirmName)
	return err
}

// DocumentOnTender reports whether a document is on a tender's list, or is
// a tender's own document: the proposal reader does not read it as a
// proposal (review I2). The tender page lists a file it uploads before its
// filing ends.
func (s *Store) DocumentOnTender(ctx context.Context, org, doc string) (bool, error) {
	if !validUUID(org) || !validUUID(doc) {
		return false, nil
	}
	var on bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM package_tenders WHERE org_id=$1::uuid AND ($2::uuid=ANY(document_ids) OR request_document_id=$2::uuid))`, org, strings.ToLower(doc)).Scan(&on)
	return on, err
}

// checkTenderDocuments checks ids the PM lists on a tender (or names as
// its tender document): each a document of this project in this org,
// never a commercial document and never a sealed tender. ErrNotFound says
// nothing about which id or why.
func checkTenderDocuments(ctx context.Context, tx pgx.Tx, org, project string, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		if !validUUID(id) {
			return ErrNotFound
		}
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM documents WHERE org_id=$1::uuid AND project_id=$2::uuid AND id::text=ANY($3::text[])`, org, project, ids).Scan(&n); err != nil {
		return err
	}
	if n != len(ids) {
		return ErrNotFound
	}
	if err := refuseCommercial(ctx, tx, org, project, ids); err != nil {
		return err
	}
	return refuseSealed(ctx, tx, org, project, ids, now)
}

// NewTender is what POST /tenders names: one of an existing live package,
// a catalogue discipline (its row is made as procurement/rows makes it),
// or a title of the PM's own with its kind ("works" or "services").
type NewTender struct {
	PackageID string
	// Discipline is the discipline's package, from procurement.DisciplinePackage.
	Discipline *procurement.Package
	Title      string
	Kind       string
}

// CreateTender makes a package's tender row, and the package first when
// it is a discipline or a title, in one transaction under the project
// lock. A package that already has a tender row keeps it (created false);
// a combined member's tender is its group's. Nothing is sent.
func (s *Store) CreateTender(ctx context.Context, org, project, actor string, in NewTender, now time.Time) (pkg procurement.Package, t PackageTender, created bool, err error) {
	if !validUUID(org) || !validUUID(project) || in.PackageID != "" && !validUUID(in.PackageID) {
		return pkg, t, false, ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pkg, t, false, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return pkg, t, false, err
	}
	var archived bool
	err = tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM projects WHERE org_id=$1::uuid AND id=$2::uuid`, org, project).Scan(&archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return pkg, t, false, ErrNotFound
	}
	if err != nil {
		return pkg, t, false, err
	}
	if archived {
		return pkg, t, false, ErrProjectArchived
	}
	id := in.PackageID
	madePackage := false
	switch {
	case id != "":
		var live bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM packages WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND retired_at IS NULL)`, org, project, id).Scan(&live); err != nil {
			return pkg, t, false, err
		}
		if !live {
			return pkg, t, false, ErrNotFound
		}
	case in.Discipline != nil:
		// The discipline's live package, if there is one: one row per
		// discipline, as the table keeps it.
		err := tx.QueryRow(ctx, `SELECT id::text FROM packages WHERE org_id=$1::uuid AND project_id=$2::uuid AND discipline_id=$3 AND retired_at IS NULL ORDER BY id LIMIT 1`, org, project, in.Discipline.DisciplineID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			p, err := s.createDisciplinePackageTx(ctx, tx, org, project, actor, *in.Discipline)
			if err != nil {
				return pkg, t, false, err
			}
			id, madePackage = p.ID, true
		} else if err != nil {
			return pkg, t, false, err
		}
	default:
		p := procurement.Package{Kind: in.Kind, Title: strings.TrimSpace(in.Title), LifecycleStatus: "planned"}
		switch p.Kind {
		case "", "works":
			p.Kind, p.WorksScope = "works", "trade"
		case "services":
		default:
			return pkg, t, false, fmt.Errorf("%w: a tender's kind is works or services", ErrInvalidInput)
		}
		if p.Title == "" || len([]rune(p.Title)) > 200 {
			return pkg, t, false, fmt.Errorf("%w: give the package a title of 1 to 200 characters", ErrInvalidInput)
		}
		if p, err = s.createPackageTx(ctx, tx, org, project, actor, p); err != nil {
			return pkg, t, false, err
		}
		id, madePackage = p.ID, true
	}
	if id, err = routeToGroup(ctx, tx, org, project, id); err != nil {
		return pkg, t, false, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,updated_at) VALUES ($1::uuid,$2::uuid,$3::uuid,$4) ON CONFLICT (org_id,package_id) DO NOTHING`, org, project, id, now)
	if err != nil {
		return pkg, t, false, err
	}
	created = tag.RowsAffected() == 1
	if madePackage {
		if err := s.packagesChanged(ctx, tx, org, project); err != nil {
			return pkg, t, false, err
		}
	}
	if created {
		if err := invitationEvent(ctx, tx, s, org, project, id, "tender"); err != nil {
			return pkg, t, false, err
		}
	}
	states, _, err := tenderStates(ctx, tx, org, project, id, now)
	if err != nil {
		return pkg, t, false, err
	}
	st := states[id]
	if st == nil {
		return pkg, t, false, ErrNotFound
	}
	if pkg, err = readPackage(ctx, tx, org, project, id); err != nil {
		return pkg, t, false, err
	}
	return pkg, st.tender, created, tx.Commit(ctx)
}

// tenderTransmittal is the tender's list a report prints as its
// transmittal (plan 4.3): the RFP or RFT on a package prints its tender's
// document ids (what Release froze, once released, less the own tender
// document), never a setting of its own. ok is false for any other report.
// A member of a combined engagement prints its group's tender.
func tenderTransmittal(ctx context.Context, tx pgx.Tx, org, report string) (project string, ids []string, ok bool, err error) {
	err = tx.QueryRow(ctx, `SELECT r.project_id::text,
 COALESCE(array_remove(t.released_document_ids, t.request_document_id), t.document_ids, '{}')::text[]
FROM reports r JOIN packages k ON k.org_id=r.org_id AND k.project_id=r.project_id AND k.id=r.package_id
LEFT JOIN package_tenders t ON t.org_id=k.org_id AND t.package_id=COALESCE(k.group_id, k.id)
WHERE r.org_id=$1::uuid AND r.id::text=$2 AND r.kind IN ('rfp','rft')`, org, report).Scan(&project, &ids)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, err
	}
	return project, ids, true, nil
}
