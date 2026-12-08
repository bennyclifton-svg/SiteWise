package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"sitewise/internal/knowledge"
	"sitewise/internal/procurement"
	"sitewise/internal/reports"
	"sitewise/internal/reports/render"
	"sitewise/internal/rfp"
)

var ErrInvalidReport = errors.New("invalid or unavailable report")
var ErrReportPackageRetired = errors.New("report package is retired")

// ErrReportPackageGrouped refuses issuing a member's own RFP: while it is in
// a combined engagement it is issued as part of the group's RFP.
var ErrReportPackageGrouped = errors.New("this consultant is in a combined engagement; its RFP is issued with the group")

type Report struct {
	ID                    string `json:"id"`
	ProjectID             string `json:"project_id"`
	Kind                  string `json:"kind"`
	PackageID             string `json:"package_id"`
	Title                 string `json:"title"`
	CurrentDraftVersionID string `json:"current_draft_version_id"`
	Version               int64  `json:"version"`
}

type ReportDraft struct {
	ID                  string              `json:"id"`
	ReportID            string              `json:"report_id"`
	ProjectID           string              `json:"project_id"`
	Number              int                 `json:"number"`
	Status              string              `json:"status"`
	ReportingDate       string              `json:"reporting_date"`
	SourceRevisions     reports.SourceState `json:"source_revisions"`
	TemplateID          string              `json:"template_id"`
	TemplateVersion     int                 `json:"template_version"`
	Sections            []reports.Section   `json:"sections"`
	References          []reports.Reference `json:"references"`
	MaterialAssumptions []reports.Reference `json:"material_assumptions"`
	Version             int64               `json:"version"`
	// The period a project report's draft reports on.
	PeriodFrom  *string `json:"period_from,omitempty"`
	PeriodTo    *string `json:"period_to,omitempty"`
	PeriodLabel *string `json:"period_label,omitempty"`
}

type ReportView struct {
	// RFP holds the consultant RFP editor controls; RFPSuggestion proposes a
	// discipline for a services package that has none confirmed.
	RFP           *rfp.Controls  `json:"rfp,omitempty"`
	RFPSuggestion *RFPSuggestion `json:"rfp_suggestion,omitempty"`
	// RFPGroup is a combined engagement's members, each with its own
	// controls; RFP then holds the engagement's shared controls.
	RFPGroup *RFPGroupView `json:"rfp_group,omitempty"`
	// RFPTailor is whether the model tailored the RFP and how many of its
	// changes are still orange (docs/plans/2026-12-08-work-runs.md 7).
	RFPTailor *RFPTailor           `json:"rfp_tailor,omitempty"`
	Issues    []ReportIssueSummary `json:"issues"`
	Changes   []reports.Change     `json:"changes_since_issue"`
	Report    Report               `json:"report"`
	Draft     *ReportDraft         `json:"draft"`
	Edits     []reports.Edit       `json:"edits"`
	Stale     []string             `json:"stale"`
	PageFit   *render.PageFit      `json:"page_fit,omitempty"`
}

func readReport(ctx context.Context, tx pgx.Tx, org, id string) (Report, error) {
	var r Report
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT to_jsonb(r) FROM reports r WHERE org_id=$1::uuid AND id=$2::uuid`, org, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(raw, &r)
	return r, err
}

func readReportDraft(ctx context.Context, tx pgx.Tx, org, id string) (ReportDraft, error) {
	var d ReportDraft
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT to_jsonb(v) - 'generated' FROM report_versions v WHERE org_id=$1::uuid AND id=$2::uuid`, org, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	err = json.Unmarshal(raw, &d)
	if err == nil {
		d.References, err = readReportReferences(ctx, tx, org, id)
		d.MaterialAssumptions = reports.MaterialAssumptions(d.References)
	}
	return d, err
}

func readReportEdits(ctx context.Context, tx pgx.Tx, org, id string) ([]reports.Edit, error) {
	rows, err := tx.Query(ctx, `SELECT target_id,text,base_content_sha256,user_id::text,version,updated_at FROM report_edits WHERE org_id=$1::uuid AND report_version_id=$2::uuid ORDER BY target_id`, org, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []reports.Edit{}
	for rows.Next() {
		var e reports.Edit
		if err := rows.Scan(&e.TargetID, &e.Text, &e.BaseContentSHA256, &e.UserID, &e.Version, &e.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) reportTemplate(kind string) (knowledge.ReportTemplate, error) {
	if s.workCatalog() == nil {
		return knowledge.ReportTemplate{}, ErrInvalidReport
	}
	id := map[string]string{"rfp": "tpl.rfp-capex", "rft": "tpl.rft", "pmp": "tpl.pmp", reports.KindMonthly: reports.MonthlyTemplateID}[kind]
	t, ok := s.workCatalog().CurrentReportTemplate(id)
	if !ok {
		return t, ErrInvalidReport
	}
	return t, nil
}

// projectLevel is a report about the whole project, not one package: the
// PMP and the project report. It has no package to read or retire.
func projectLevel(kind string) bool { return kind == "pmp" || kind == reports.KindMonthly }

func (s *Store) CreateReport(ctx context.Context, org, project, actor, kind, pkg string) (Report, error) {
	var r Report
	var uuid pgtype.UUID
	if _, err := s.reportTemplate(kind); err != nil {
		return r, err
	}
	if projectLevel(kind) && pkg != "" || !projectLevel(kind) && uuid.Scan(pkg) != nil {
		return r, ErrInvalidReport
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return r, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return r, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return r, err
	}
	var name string
	if kind == reports.KindMonthly {
		// One project report per project: a second create (a double click,
		// chat and the screen together) returns the one there is.
		if r, err = readMonthlyReport(ctx, tx, org, project); err == nil || !errors.Is(err, ErrNotFound) {
			return r, err
		}
	}
	if projectLevel(kind) {
		err = tx.QueryRow(ctx, `SELECT name FROM projects WHERE org_id=$1::uuid AND id=$2::uuid`, org, project).Scan(&name)
	} else {
		p, e := readPackage(ctx, tx, org, project, pkg)
		err = e
		name = p.Title
		if e == nil && (kind == "rfp" && p.Kind != "services" || kind == "rft" && p.Kind != "works") {
			return r, ErrInvalidReport
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if r, err = insertReport(ctx, tx, org, project, kind, pkg, name); err != nil {
		return r, err
	}
	if kind == "rfp" {
		// A combined engagement's members each keep their own RFP report.
		if err := ensureMemberReports(ctx, tx, org, project, pkg); err != nil {
			return r, err
		}
	}
	return r, s.finishReportWrite(ctx, tx, org, r, "", "drafting")
}

func insertReport(ctx context.Context, tx pgx.Tx, org, project, kind, pkg, name string) (Report, error) {
	var r Report
	var raw []byte
	title := strings.ToUpper(kind) + " — " + name
	if kind == reports.KindMonthly {
		title = reports.MonthlyTitle
	}
	err := tx.QueryRow(ctx, `INSERT INTO reports(org_id,id,project_id,kind,package_id,title) VALUES($1::uuid,$2::uuid,$3::uuid,$4,NULLIF($5,'')::uuid,left($6,200)) RETURNING to_jsonb(reports)`, org, newID(), project, kind, pkg, title).Scan(&raw)
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(raw, &r)
	return r, err
}

// ProcurementCreate makes the RFP or RFT for one Procurement row. A
// suggested row passes its proposal key, and the proposal is accepted in the
// same transaction, so Create is one round trip. A package that already has
// a report returns that report (created=false): a double-click never makes
// two.
func (s *Store) ProcurementCreate(ctx context.Context, org, project, actor, packageID, proposalKey, disciplineID string) (procurement.Package, Report, bool, error) {
	var p procurement.Package
	var r Report
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return p, r, false, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return p, r, false, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return p, r, false, err
	}
	accepted := proposalKey != ""
	if accepted {
		p, err = s.acceptProposalTx(ctx, tx, org, project, actor, proposalKey, disciplineID)
	} else {
		// Org- and project-scoped; a retired or missing package is ErrNotFound.
		p, err = readPackage(ctx, tx, org, project, packageID)
	}
	if err != nil {
		return p, r, false, err
	}
	if p.RetiredAt != nil {
		return p, r, false, ErrNotFound
	}
	kind := map[string]string{"services": "rfp", "works": "rft"}[p.Kind]
	if kind == "" {
		return p, r, false, ErrInvalidReport
	}
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT to_jsonb(r) FROM reports r WHERE org_id=$1::uuid AND project_id=$2::uuid AND package_id=$3::uuid AND kind IN ('rfp','rft') ORDER BY created_at,id LIMIT 1`, org, project, p.ID).Scan(&raw)
	if err == nil {
		if err := json.Unmarshal(raw, &r); err != nil {
			return p, r, false, err
		}
		if !accepted {
			return p, r, false, nil
		}
		// Accepting the head contract again can add missing lines to a
		// package that already has its RFT: keep them.
		return p, r, false, s.finishPackagesWrite(ctx, tx, org, project)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return p, r, false, err
	}
	if r, err = insertReport(ctx, tx, org, project, kind, p.ID, p.Title); err != nil {
		return p, r, false, err
	}
	// A combined engagement's members each keep their own RFP report, made
	// here if missing; the group's first build assembles their drafts.
	if p.IsGroup() {
		if err := ensureMemberReports(ctx, tx, org, project, p.ID); err != nil {
			return p, r, false, err
		}
	}
	if accepted {
		if err := s.packagesChanged(ctx, tx, org, project); err != nil {
			return p, r, false, err
		}
	}
	return p, r, true, s.finishReportWrite(ctx, tx, org, r, "", "drafting")
}

func (s *Store) RefreshReport(ctx context.Context, org, id, actor, appBuild string, useLastCompleted bool) (ReportDraft, error) {
	return s.refreshReport(ctx, org, id, actor, appBuild, useLastCompleted, false)
}

// EnsureReportDraft assembles saved information only when no draft exists.
// Retries and concurrent Create requests must never replace an edited draft.
func (s *Store) EnsureReportDraft(ctx context.Context, org, id, actor, appBuild string) (ReportDraft, error) {
	return s.refreshReport(ctx, org, id, actor, appBuild, true, true)
}

func (s *Store) refreshReport(ctx context.Context, org, id, actor, appBuild string, useLastCompleted, onlyMissing bool) (ReportDraft, error) {
	for attempt := 0; attempt < 3; attempt++ {
		d, err := s.refreshReportOnce(ctx, org, id, actor, appBuild, useLastCompleted, onlyMissing)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "40001" {
			return d, err
		}
	}
	return ReportDraft{}, ErrVersionConflict
}

func (s *Store) refreshReportOnce(ctx context.Context, org, id, actor, appBuild string, useLastCompleted, onlyMissing bool) (ReportDraft, error) {
	var d ReportDraft
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return d, err
	}
	defer tx.Rollback(ctx)
	r, err := readReport(ctx, tx, org, id)
	if err != nil {
		return d, err
	}
	if err := lockProject(ctx, tx, org, r.ProjectID); err != nil {
		return d, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return d, err
	}
	// The project lock serialises writers but does not advance this repeatable-
	// read snapshot. Lock the report too: a concurrent assembly then causes a
	// serialization retry instead of inserting a second draft number.
	if _, err := tx.Exec(ctx, `SELECT id FROM reports WHERE org_id=$1::uuid AND id=$2::uuid FOR UPDATE`, org, id); err != nil {
		return d, err
	}
	if onlyMissing && r.CurrentDraftVersionID != "" {
		return readReportDraft(ctx, tx, org, r.CurrentDraftVersionID)
	}
	d, err = s.assembleDraftTx(ctx, tx, org, r, appBuild, useLastCompleted)
	if err != nil {
		return d, err
	}
	return d, s.finishReportWrite(ctx, tx, org, r, d.ID, "ready")
}

// assembleDraftTx assembles or refreshes a report's draft inside the
// caller's transaction, which holds the project and report locks. A combined
// engagement's RFP assembles its members' drafts in the same transaction.
func (s *Store) assembleDraftTx(ctx context.Context, tx pgx.Tx, org string, r Report, appBuild string, useLastCompleted bool) (ReportDraft, error) {
	var d ReportDraft
	var err error
	var pkg procurement.Package
	if !projectLevel(r.Kind) {
		pkg, err = readPackageRecord(ctx, tx, org, r.ProjectID, r.PackageID, true)
		if err != nil {
			return d, err
		}
		if pkg.RetiredAt != nil {
			return d, ErrReportPackageRetired
		}
	}
	template, err := s.reportTemplateFor(r.Kind, pkg)
	if err != nil {
		return d, err
	}
	previous := ""
	history, prior, err := reportHistory(ctx, tx, org, r.ID)
	if err != nil {
		return d, err
	}
	if len(history) > 0 {
		previous = history[0].ID
	}
	edits := []reports.Edit{}
	if r.CurrentDraftVersionID == "" && previous != "" {
		edits, err = readReportEdits(ctx, tx, org, previous)
		if err != nil {
			return d, err
		}
	}

	if r.CurrentDraftVersionID != "" {
		d, err = readReportDraft(ctx, tx, org, r.CurrentDraftVersionID)
		if err != nil {
			return d, err
		}
		if d.Status != "draft" {
			return d, ErrInvalidReport
		}
		edits, err = readReportEdits(ctx, tx, org, d.ID)
		if err != nil {
			return d, err
		}
	}
	// Settings come from the current draft, or from the last issue when
	// this refresh starts the next draft.
	source := d.ID
	if source == "" {
		source = previous
	}
	var sections []reports.Section
	var state reports.SourceState
	if r.Kind == reports.KindMonthly {
		number := d.Number
		if number == 0 {
			number = len(history) + 1
		}
		sections, state, err = s.monthlySectionsTx(ctx, tx, org, r, history, prior, number, edits, appBuild, template)
	} else if pkg.IsGroup() {
		sections, state, err = s.groupSectionsTx(ctx, tx, org, r, pkg, source, edits, appBuild, useLastCompleted, template)
	} else {
		sections, state, err = s.reportSectionsTx(ctx, tx, org, r, source, edits, appBuild, useLastCompleted, template)
	}
	if err != nil {
		return d, err
	}
	sections, refs, err := reports.Cite(sections)
	if err != nil {
		return d, err
	}
	stateRaw, _ := json.Marshal(state)
	sectionsRaw, _ := json.Marshal(sections)
	var raw []byte
	creatingDraft := d.ID == ""
	if creatingDraft {
		d.ID = newID()
		err = tx.QueryRow(ctx, `INSERT INTO report_versions(org_id,id,report_id,project_id,number,status,reporting_date,source_revisions,template_id,template_version,sections,previous_issue_id) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,(SELECT COALESCE(max(number),0)+1 FROM report_versions WHERE org_id=$1::uuid AND report_id=$3::uuid),'draft',CURRENT_DATE,$5::jsonb,$6,$7,$8::jsonb,NULLIF($9,'')::uuid) RETURNING to_jsonb(report_versions)`, org, d.ID, r.ID, r.ProjectID, stateRaw, template.ID, template.Version, sectionsRaw, previous).Scan(&raw)
	} else {
		err = tx.QueryRow(ctx, `UPDATE report_versions SET source_revisions=$3::jsonb,template_id=$4,template_version=$5,sections=$6::jsonb,updated_at=now(),version=version+1 WHERE org_id=$1::uuid AND id=$2::uuid AND status='draft' RETURNING to_jsonb(report_versions)`, org, d.ID, stateRaw, template.ID, template.Version, sectionsRaw).Scan(&raw)
	}
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, err
	}
	d.Sections = sections
	if r.Kind == reports.KindMonthly && goldenSections(sections) {
		period := s.draftPeriod(ctx, tx, org, r, d.ID)
		if _, err := tx.Exec(ctx, `UPDATE report_versions SET generated=sections, period_from=COALESCE(period_from, NULLIF($3,'')::date), period_to=COALESCE(period_to, $4::date), period_label=COALESCE(period_label, $5) WHERE org_id=$1::uuid AND id=$2::uuid`,
			org, d.ID, period.From, period.To, period.Label); err != nil {
			return d, err
		}
	}
	// A new RFP draft records the stage plan it is built from; a refresh
	// leaves its rows to Update or Keep. A group's draft records the group's
	// own stage lines.
	if creatingDraft {
		if err := recordRFPStages(ctx, tx, org, r, d.ID); err != nil {
			return d, err
		}
	}
	if previous != "" && creatingDraft {
		_, err = tx.Exec(ctx, `INSERT INTO report_edits(org_id,report_version_id,target_id,text,base_content_sha256,user_id,version,created_at,updated_at) SELECT org_id,$3::uuid,target_id,text,base_content_sha256,user_id,version,created_at,updated_at FROM report_edits WHERE org_id=$1::uuid AND report_version_id=$2::uuid ON CONFLICT DO NOTHING`, org, previous, d.ID)
		if err != nil {
			return d, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO report_settings(org_id,report_version_id,key,value,basis,user_id,version,created_at,updated_at) SELECT org_id,$3::uuid,key,value,basis,user_id,version,created_at,updated_at FROM report_settings WHERE org_id=$1::uuid AND report_version_id=$2::uuid ON CONFLICT DO NOTHING`, org, previous, d.ID)
		if err != nil {
			return d, err
		}
	}
	if err := saveReportReferences(ctx, tx, org, d.ID, refs); err != nil {
		return d, err
	}
	d.References = refs
	d.MaterialAssumptions = reports.MaterialAssumptions(refs)
	if _, err := tx.Exec(ctx, `UPDATE reports SET current_draft_version_id=$3::uuid,version=version+1,updated_at=now() WHERE org_id=$1::uuid AND id=$2::uuid`, org, r.ID, d.ID); err != nil {
		return d, err
	}
	if r.Kind == reports.KindMonthly && goldenSections(d.Sections) {
		refs := d.References
		if d, err = s.layDraftRows(ctx, tx, org, r, d); err != nil {
			return d, err
		}
		d.References, d.MaterialAssumptions = refs, reports.MaterialAssumptions(refs)
	}
	return d, nil
}

// goldenSections says a draft is the project report in the owner's format.
func goldenSections(sections []reports.Section) bool {
	for _, s := range sections {
		if s.ID == "cover" {
			return true
		}
	}
	return false
}

// draftPeriod is the draft's period: as saved, or proposed from the day
// after the prior period ends to today in Sydney. A first report runs "to date".
func (s *Store) draftPeriod(ctx context.Context, tx pgx.Tx, org string, r Report, draft string) reports.Period {
	var p reports.Period
	var from, to, label *string
	if draft != "" {
		_ = tx.QueryRow(ctx, `SELECT period_from::text, period_to::text, period_label FROM report_versions WHERE org_id=$1::uuid AND id=$2::uuid`, org, draft).Scan(&from, &to, &label)
	}
	if to != nil {
		p.To = *to
		if from != nil {
			p.From = *from
		}
		if label != nil {
			p.Label = *label
		}
		return p
	}
	p.To = time.Now().In(sydneyZone()).Format("2006-01-02")
	var end *string
	_ = tx.QueryRow(ctx, `SELECT COALESCE(period_to, reporting_date)::text FROM report_versions WHERE org_id=$1::uuid AND report_id=$2::uuid AND status='issued' ORDER BY number DESC LIMIT 1`, org, r.ID).Scan(&end)
	if end != nil {
		if t, err := time.Parse("2006-01-02", *end); err == nil {
			p.From = t.AddDate(0, 0, 1).Format("2006-01-02")
			// A report issued for a period ending today: the next one starts
			// tomorrow, and never ends before it starts.
			if p.From > p.To {
				p.To = p.From
			}
		}
	}
	p.Label = reports.PeriodLabel(p.From, p.To)
	return p
}

// reportSectionsTx assembles one package's or the project's report from a
// fresh snapshot.
func (s *Store) reportSectionsTx(ctx context.Context, tx pgx.Tx, org string, r Report, source string, edits []reports.Edit, appBuild string, useLastCompleted bool, template knowledge.ReportTemplate) ([]reports.Section, reports.SourceState, error) {
	snap, state, err := s.reportSnapshot(ctx, tx, org, r.ProjectID, r.PackageID, appBuild, template)
	if err != nil {
		return nil, state, err
	}
	if !isRFPTemplate(template.ID) {
		sections, err := reports.Assemble(snap, template, s.workCatalog(), edits, useLastCompleted)
		return sections, state, err
	}
	settings, err := readReportSettings(ctx, tx, org, source)
	if err != nil {
		return nil, state, err
	}
	if source == "" {
		// A new RFP prints its tender's list from the start.
		if err := withTenderTransmittal(ctx, tx, org, r.ID, settings); err != nil {
			return nil, state, err
		}
	}
	sections, err := s.assembleRFP(snap, template, settings, edits, useLastCompleted, &state)
	return sections, state, err
}

func (s *Store) finishReportWrite(ctx context.Context, tx pgx.Tx, org string, r Report, versionID, state string) error {
	if err := BumpRevision(ctx, tx, org, r.ProjectID, "reports"); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"project_id": r.ProjectID, "report_id": r.ID, "version_id": versionID, "state": state})
	if _, err := appendEvent(ctx, s.q.WithTx(tx), org, "report", "", string(payload)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
