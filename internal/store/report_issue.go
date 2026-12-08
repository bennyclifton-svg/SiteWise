package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/export"
	"sitewise/internal/files"
	"sitewise/internal/procurement"
	"sitewise/internal/reports"
	"sitewise/internal/reports/render"
)

var ErrReportStale = errors.New("report is stale; refresh or record a reason to issue the saved state")
var ErrReportUnreviewed = errors.New("report contains unreviewed standard clauses")

type IssueOptions struct {
	Version         int64  `json:"version"`
	ReportingDate   string `json:"reporting_date"`
	BudgetDisclosed bool   `json:"budget_disclosed"`
	AcceptStale     bool   `json:"accept_stale"`
	StaleReason     string `json:"stale_reason"`
}
type IssuedReport struct {
	ID             string                `json:"id"`
	Number         int                   `json:"number"`
	ReportingDate  string                `json:"reporting_date"`
	SnapshotSHA256 string                `json:"snapshot_sha256"`
	ExportSHA256   []byte                `json:"-"`
	Snapshot       reports.IssueSnapshot `json:"snapshot"`
}

func (s *Store) IssueReport(ctx context.Context, org, id, actor, appBuild string, options IssueOptions, blobs *files.Store) (IssuedReport, error) {
	var out IssuedReport
	if options.Version < 1 || blobs == nil || len(options.StaleReason) > 1000 {
		return out, ErrInvalidReport
	}
	if _, err := time.Parse("2006-01-02", options.ReportingDate); err != nil {
		return out, ErrInvalidReport
	}
	if options.AcceptStale && strings.TrimSpace(options.StaleReason) == "" {
		return out, ErrInvalidReport
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	r, err := readReport(ctx, tx, org, id)
	if err != nil {
		return out, err
	}
	if err = lockProject(ctx, tx, org, r.ProjectID); err != nil {
		return out, err
	}
	if err = packageActor(ctx, tx, org, actor); err != nil {
		return out, err
	}
	r, err = readReport(ctx, tx, org, id)
	if err != nil {
		return out, err
	}
	if !projectLevel(r.Kind) {
		var grouped bool
		if err = tx.QueryRow(ctx, `SELECT group_id IS NOT NULL FROM packages WHERE org_id=$1::uuid AND project_id=$2::uuid AND id::text=$3`, org, r.ProjectID, r.PackageID).Scan(&grouped); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return out, err
		}
		if grouped {
			return out, ErrReportPackageGrouped
		}
	}
	if r.CurrentDraftVersionID == "" {
		return out, ErrVersionConflict
	}
	d, err := readReportDraft(ctx, tx, org, r.CurrentDraftVersionID)
	if err != nil {
		return out, err
	}
	if d.Status != "draft" || d.Version != options.Version {
		return out, ErrVersionConflict
	}
	var pkg procurement.Package
	if !projectLevel(r.Kind) {
		if pkg, err = readPackageRecord(ctx, tx, org, r.ProjectID, r.PackageID, true); err != nil {
			return out, err
		}
		if pkg.RetiredAt != nil {
			return out, ErrReportPackageRetired
		}
	}
	template, err := s.reportTemplateFor(r.Kind, pkg)
	if err != nil {
		return out, err
	}
	v, err := readProfileTx(ctx, tx, org, r.ProjectID, s.profileBuild.ReadKinds)
	if err != nil {
		return out, err
	}
	current, err := s.currentSourceState(ctx, tx, org, r, v, template, appBuild)
	if err != nil {
		return out, err
	}
	stale := reports.StaleReasons(r.Kind, d.SourceRevisions, current)
	if v.PendingDocuments > 0 || v.FailedDocuments > 0 || len(v.StaleFor(*s.profileBuild)) > 0 {
		stale = append(stale, "reading")
	}
	if len(stale) > 0 && !options.AcceptStale {
		return out, ErrReportStale
	}
	// A change the model made is checked by the PM before it goes: nothing
	// orange is issued (work runs plan 7). It is said first, because the
	// orange is what the PM sees on the page.
	tailored, drafted, err := s.rfpTailoring(ctx, tx, org, r, d)
	if err != nil {
		return out, err
	}
	if drafted > 0 {
		return out, RFPDraftedError{Count: drafted}
	}
	// A consultant RFP is not issued while a decision, client quantity or
	// required detail is open; the Before-issue list names each one.
	if open, err := s.rfpIssueChecks(ctx, tx, org, r, d); err != nil {
		return out, err
	} else if len(open) > 0 {
		return out, ErrRFPOpenChecks
	}
	for _, section := range d.Sections {
		for _, b := range section.Blocks {
			if b.Conflict || b.SourceMissing {
				return out, ErrVersionConflict
			}
			// Draft standard wording can be reviewed in-app, but cannot become an
			// issued standard obligation merely because its text was edited.
			// A draft discipline file is the exception once the RFP was
			// tailored to the project and the PM checked every change (owner
			// decision 3, 8 December 2026).
			if unreviewedClause(b, tailored) {
				return out, ErrReportUnreviewed
			}
		}
	}
	sections, refs, err := reports.IssueContent(d.Sections, r.Kind, options.BudgetDisclosed)
	if err != nil {
		return out, err
	}
	golden := goldenSections(sections)
	renderer := render.Version
	if golden {
		renderer = export.Version
	}
	snap := reports.IssueSnapshot{SchemaVersion: 1, ReportID: r.ID, VersionID: d.ID, Kind: r.Kind, Title: reports.IssueTitle(r.Kind, r.Title, d.Number), ReportingDate: options.ReportingDate, SourceRevisions: d.SourceRevisions, Sections: sections, References: refs, BudgetDisclosed: options.BudgetDisclosed, RendererVersion: renderer}
	if len(stale) > 0 {
		snap.StaleReason = options.StaleReason
	}
	raw, hash, err := reports.CanonicalSnapshot(snap)
	if err != nil {
		return out, ErrInvalidReport
	}
	// The project report in the owner's format prints through the writer
	// that makes its draft PDF and Word file, with no page limit (question
	// 6); every other report keeps the frozen renderer and its gate.
	var pdfBytes []byte
	if golden {
		// Every image a cell names is drawn from its stored bytes; one that
		// is gone refuses issue, naming its cell.
		images, missing, ierr := reportImageBytes(ctx, tx, org, r.ID, sections, blobs)
		if ierr != nil {
			return out, ierr
		}
		if missing != "" {
			return out, ImageMissing{Cell: missing}
		}
		pdfBytes, err = export.PDF(export.FromSectionsWithImages(snap.Title, "", options.ReportingDate, sections, images))
	} else {
		var pdf render.Result
		pdf, err = render.PDF(snap)
		pdfBytes = pdf.PDF
	}
	if err != nil {
		return out, err
	}
	blob, err := blobs.Put(ctx, bytes.NewReader(pdfBytes))
	if err != nil {
		return out, err
	}
	// Register the exported blob with existing backup/restore accounting. An
	// uncommitted blob after a crash is harmless and never an issued document.
	_, err = tx.Exec(ctx, `INSERT INTO files(org_id,id,project_id,sha256,byte_size,media_type) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,'application/pdf') ON CONFLICT(org_id,project_id,sha256) DO NOTHING`, org, newID(), r.ProjectID, blob.SHA256, blob.Size)
	if err != nil {
		return out, err
	}
	if err = saveReportReferences(ctx, tx, org, d.ID, refs); err != nil {
		return out, err
	}
	sectionRaw, _ := json.Marshal(sections)
	_, err = tx.Exec(ctx, `UPDATE report_versions SET status='issued',reporting_date=$3::date,budget_disclosed=$4,snapshot=$5::jsonb,snapshot_sha256=$6,export_file_sha256=$7,issued_at=now(),issued_by=$8::uuid,sections=$9::jsonb,version=version+1 WHERE org_id=$1::uuid AND id=$2::uuid AND status='draft'`, org, d.ID, options.ReportingDate, options.BudgetDisclosed, raw, hash, blob.SHA256, actor, sectionRaw)
	if err != nil {
		return out, err
	}
	_, err = tx.Exec(ctx, `UPDATE reports SET current_draft_version_id=NULL,version=version+1,updated_at=now() WHERE org_id=$1::uuid AND id=$2::uuid`, org, r.ID)
	if err != nil {
		return out, err
	}
	out = IssuedReport{ID: d.ID, Number: d.Number, ReportingDate: options.ReportingDate, SnapshotSHA256: hash, ExportSHA256: blob.SHA256, Snapshot: snap}
	return out, s.finishReportWrite(ctx, tx, org, r, d.ID, "issued")
}

func (s *Store) ReadIssuedReport(ctx context.Context, org, reportID, versionID string) (IssuedReport, error) {
	var out IssuedReport
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT id::text,number,reporting_date::text,snapshot_sha256,export_file_sha256,snapshot FROM report_versions WHERE org_id=$1::uuid AND report_id=$2::uuid AND id=$3::uuid AND status='issued'`, org, reportID, versionID).Scan(&out.ID, &out.Number, &out.ReportingDate, &out.SnapshotSHA256, &out.ExportSHA256, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out.Snapshot)
	return out, err
}

// Scope clauses use scope:<id> anchors, so an anchor prefix alone cannot prove
// that every catalogue obligation was reviewed before issue.
func unreviewedReportClause(b reports.Block) bool { return unreviewedClause(b, false) }

// unreviewedClause is unreviewedReportClause for an RFP the model tailored
// and the PM checked: its draft discipline rules no longer hold issue.
func unreviewedClause(b reports.Block, tailored bool) bool {
	var target struct {
		Reviewed *bool  `json:"target_clauses_reviewed"`
		Method   string `json:"method"`
		Status   string `json:"status"`
	}
	if json.Unmarshal(b.Basis, &target) == nil && target.Reviewed != nil && !*target.Reviewed {
		return true
	}
	// Consultant RFP rules are knowledge data: until the owner marks the
	// discipline reviewed, its wording cannot be issued as a requirement.
	if target.Method == "rfp_discipline" && target.Status != "reviewed" && !tailored {
		return true
	}
	if !b.Provisional {
		return false
	}
	if strings.HasPrefix(b.ID, "clause:") {
		return true
	}
	var source struct {
		ClauseID string `json:"clause_id"`
	}
	if json.Unmarshal(b.Basis, &source) != nil {
		return true
	}
	return source.ClauseID != ""
}
