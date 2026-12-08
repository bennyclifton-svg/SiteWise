package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/knowledge"
	"sitewise/internal/procurement"
	"sitewise/internal/reports"
	"sitewise/internal/reports/render"
	"sitewise/internal/rfp"
)

// rfpTemplateID is the consultant RFP built from a discipline file
// (knowledge/rfp). Packages with no confirmed discipline keep tpl.rfp-capex.
const rfpTemplateID = "tpl.rfp-consultant"

// rftTemplateID is a trade RFT built from a works discipline file in the
// same format.
const rftTemplateID = "tpl.rft-trade"

// isRFPTemplate reports whether a draft is built by the RFP engine: a
// consultant RFP or a trade RFT.
func isRFPTemplate(id string) bool { return id == rfpTemplateID || id == rftTemplateID }

// rfpDisciplineID is the discipline a package's RFP or RFT is built from. A
// head contract saved before disciplines is Main Works; any other trade
// without one uses the general trade file.
func rfpDisciplineID(p procurement.Package) string {
	switch {
	case p.DisciplineID != "":
		return p.DisciplineID
	case p.Kind == "works" && p.WorksScope == "head_contract":
		return "trade.main_works"
	case p.Kind == "works":
		return "trade.general"
	}
	return ""
}

var ErrInvalidSetting = rfp.ErrInvalidSetting

// ErrRFPOpenChecks refuses issue while a decision, client quantity or
// required detail is still open (Before issue, blocking).
var ErrRFPOpenChecks = errors.New("consultant RFP has open decisions")

// rfpState is frozen in source_revisions at refresh: the discipline version
// and the drivers the selection is made from.
type rfpState struct {
	Discipline string        `json:"discipline"`
	Version    int           `json:"version"`
	Status     string        `json:"status"`
	Drivers    rfp.DriverSet `json:"drivers"`
	// Group is set on a combined engagement's RFP, which is composed from
	// its members' drafts instead (report_rfp_group.go).
	Group *groupState `json:"group,omitempty"`
}

// RFPSuggestion proposes a discipline for a services package whose title
// suggests one. It is confirmed by setting the package's discipline id.
type RFPSuggestion struct {
	Discipline   string `json:"discipline"`
	Title        string `json:"title"`
	DisciplineID string `json:"discipline_id"`
}

// reportTemplateFor chooses the consultant RFP for a services package with
// a confirmed discipline id. A title alone never switches the template.
func (s *Store) reportTemplateFor(kind string, pkg procurement.Package) (knowledge.ReportTemplate, error) {
	cat := s.workCatalog()
	if cat != nil && (kind == "rfp" || kind == "rft") {
		id := rfpTemplateID
		if kind == "rft" {
			id = rftTemplateID
		}
		d, ok := cat.RFPForDiscipline(rfpDisciplineID(pkg))
		// A combined engagement's RFP is its members' consultant RFPs.
		if ok && d.Works() == (kind == "rft") || kind == "rfp" && pkg.IsGroup() {
			if t, ok := cat.CurrentReportTemplate(id); ok {
				return t, nil
			}
		}
	}
	return s.reportTemplate(kind)
}

func (s *Store) rfpSuggestion(pkg procurement.Package) *RFPSuggestion {
	cat := s.workCatalog()
	if cat == nil || pkg.Kind != "services" || pkg.IsGroup() {
		return nil
	}
	if _, ok := cat.RFPForDiscipline(pkg.DisciplineID); ok {
		return nil
	}
	d, ok := cat.RFPSuggest(pkg.Title)
	if !ok {
		return nil
	}
	return &RFPSuggestion{Discipline: d.ID, Title: d.Title, DisciplineID: d.DisciplineIDs[0]}
}

func readReportSettings(ctx context.Context, tx pgx.Tx, org, version string) (rfp.Settings, error) {
	out := rfp.Settings{}
	if version == "" {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT key,value,basis FROM report_settings WHERE org_id=$1::uuid AND report_version_id=$2::uuid`, org, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var value, basis []byte
		if err := rows.Scan(&key, &value, &basis); err != nil {
			return nil, err
		}
		out[key] = rfp.Setting{Value: value, Basis: basis}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var report string
	if err := tx.QueryRow(ctx, `SELECT report_id::text FROM report_versions WHERE org_id=$1::uuid AND id::text=$2`, org, version).Scan(&report); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, nil
		}
		return nil, err
	}
	return out, withTenderTransmittal(ctx, tx, org, report, out)
}

// withTenderTransmittal puts the tender's list in place of the RFP's own
// transmittal setting (tender assembly 4.3): the transmittal lives on the
// tender, and the RFP or RFT on a package prints it, a deleted document
// left off. Other reports keep their settings as they are.
func withTenderTransmittal(ctx context.Context, tx pgx.Tx, org, report string, settings rfp.Settings) error {
	project, ids, ok, err := tenderTransmittal(ctx, tx, org, report)
	if err != nil || !ok {
		return err
	}
	rows := []reports.BriefValue{}
	if len(ids) > 0 {
		if rows, err = reportDocumentScheduleSelection(ctx, tx, org, project, ids); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	settings[rfp.TransmittalSetting] = rfp.Setting{Value: raw}
	return nil
}

// assembleRFP builds a consultant RFP draft from the snapshot. It freezes
// the drivers in the source state so later setting changes need no reload.
func (s *Store) assembleRFP(snap reports.Snapshot, template knowledge.ReportTemplate, settings rfp.Settings, edits []reports.Edit, useLastCompleted bool, state *reports.SourceState) ([]reports.Section, error) {
	if reports.ReadingIncomplete(snap) && !useLastCompleted {
		return nil, reports.ErrReadingIncomplete
	}
	cat := s.workCatalog()
	d, ok := cat.RFPForDiscipline(rfpDisciplineID(snap.Package))
	if !ok || !reports.ValidReportPackage(map[bool]string{false: "rfp", true: "rft"}[d.Works()], snap.Package) {
		return nil, ErrInvalidReport
	}
	sk, skOK := cat.RFPSkeletonFor(d)
	if !skOK {
		return nil, ErrInvalidReport
	}
	drivers := rfp.Drivers(snap, sk)
	raw, err := json.Marshal(rfpState{Discipline: d.ID, Version: d.Version, Status: d.Status, Drivers: drivers})
	if err != nil {
		return nil, err
	}
	state.RFP = raw
	sections, err := rfp.Sections(rfp.Resolve(d, sk, drivers, settings), template)
	if err != nil {
		return nil, err
	}
	return reports.ApplyEdits(sections, edits)
}

// storedRFP resolves a draft from its frozen drivers and its settings. It
// reads no project records.
func (s *Store) storedRFP(state reports.SourceState, settings rfp.Settings) (knowledge.RFPDiscipline, knowledge.RFPSkeleton, rfp.DriverSet, rfp.Resolved, error) {
	var st rfpState
	cat := s.workCatalog()
	if cat == nil || len(state.RFP) == 0 || json.Unmarshal(state.RFP, &st) != nil {
		return knowledge.RFPDiscipline{}, knowledge.RFPSkeleton{}, rfp.DriverSet{}, rfp.Resolved{}, ErrInvalidReport
	}
	d, ok := cat.RFP(st.Discipline)
	sk, skOK := cat.RFPSkeletonFor(d)
	if !ok || !skOK {
		return d, sk, st.Drivers, rfp.Resolved{}, ErrInvalidReport
	}
	return d, sk, st.Drivers, rfp.Resolve(d, sk, st.Drivers, settings), nil
}

// SetReportSetting stores one structured RFP choice and re-resolves the
// draft from its frozen drivers. A nil value deletes the setting, which
// restores the rule. Version is the draft version the user saw.
func (s *Store) SetReportSetting(ctx context.Context, org, id, actor, key string, value json.RawMessage, version int64) (ReportDraft, error) {
	d, _, err := s.SetReportSettingInGroup(ctx, org, id, actor, key, value, version)
	return d, err
}

// SetReportSettingInGroup is SetReportSetting that also names the combined
// engagement's report recomposed in the same transaction: the member's
// group's, or the group's own when the setting is a shared one. "" when the
// report is in no group.
func (s *Store) SetReportSettingInGroup(ctx context.Context, org, id, actor, key string, value json.RawMessage, version int64) (d ReportDraft, group string, err error) {
	return s.SetReportSettingsInGroup(ctx, org, id, actor, []SettingChange{{Key: key, Value: value}}, version)
}

// ErrMovedToTender refuses a package RFP's or RFT's setting that now lives
// on the tender: the transmittal, the closing and the questions close
// (tender assembly 4.3).
var ErrMovedToTender = errors.New("set this on the tender")

// SettingChange is one setting in a batch; a nil Value deletes it.
type SettingChange struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	// Source is set only by chat's RFP operation (DraftRFPSettings): the
	// change is the model's, recorded as drafted with where it came from. A
	// screen's JSON can never carry it.
	Source string `json:"-"`
	// Adds is set by a write that adds to a setting the PM did not open, as
	// "Add to RFP" on a consent condition appends one line to a stage's
	// list: it vouches for its own line, not for the rest, so a drafted
	// setting stays drafted (orange) with its source. A screen's edit of a
	// setting, which is the PM reading it, leaves this false.
	Adds bool `json:"-"`
}

// MaxSettingChanges bounds one batch: a stage table's worth of lines.
const MaxSettingChanges = 200

// SetReportSettingsInGroup applies several settings in one transaction and
// rebuilds the draft once, so deleting many scope lines is one round trip.
// Any refused change refuses the whole batch.
func (s *Store) SetReportSettingsInGroup(ctx context.Context, org, id, actor string, changes []SettingChange, version int64) (d ReportDraft, group string, err error) {
	if version < 1 {
		return d, "", ErrInvalidReport
	}
	for _, c := range changes {
		if c.Source != "" {
			// Only DraftRFPSettings records the model's changes.
			return d, "", ErrInvalidReport
		}
	}
	out, err := s.writeReportSettings(ctx, org, id, actor, version, settingWrite{changes: changes})
	return out.Draft, out.Group, err
}

// SettingError names the setting a refused batch stopped at, so chat can
// say which. It is still ErrInvalidSetting to errors.Is.
type SettingError struct {
	Key string
	Err error
}

func (e SettingError) Error() string { return e.Key + ": " + e.Err.Error() }
func (e SettingError) Unwrap() error { return e.Err }

func settingError(key string, err error) error {
	if errors.Is(err, ErrInvalidSetting) {
		return SettingError{Key: key, Err: err}
	}
	return err
}

// settingWrite is one batch of RFP setting writes. pick, when set, chooses
// the changes from the stored settings under the lock (clear and keep).
type settingWrite struct {
	changes []SettingChange
	pick    func(rfp.Settings) ([]SettingChange, error)
	// keep confirms the picked drafted settings in place: same value, the
	// PM as the one who vouches for it.
	keep bool
	// pageLimit refuses a batch that takes the RFP past its page limit and
	// returns the page count after it.
	pageLimit bool
}

// validChanges refuses an empty, oversized or repeated batch.
func validChanges(changes []SettingChange) error {
	if len(changes) == 0 || len(changes) > MaxSettingChanges {
		return ErrInvalidReport
	}
	seen := map[string]bool{}
	for _, c := range changes {
		if c.Key == "" || len(c.Key) > 120 || seen[c.Key] {
			return ErrInvalidReport
		}
		seen[c.Key] = true
	}
	return nil
}

// writeReportSettings is every RFP setting write: the screen's, chat's
// drafted one, and keeping or clearing drafted settings. A version below 1
// writes to the current draft, whatever its version: only chat's and the
// drafted-mark writes use it, and each is refused on a setting the PM set.
func (s *Store) writeReportSettings(ctx context.Context, org, id, actor string, version int64, w settingWrite) (out RFPWrite, err error) {
	if w.pick == nil {
		if err := validChanges(w.changes); err != nil {
			return out, err
		}
	}
	d, group, fit, err := s.writeReportSettingsTx(ctx, org, id, actor, version, &w)
	out = RFPWrite{Draft: d, Group: group, Fit: fit}
	for _, c := range w.changes {
		out.Keys = append(out.Keys, c.Key)
	}
	return out, err
}

func (s *Store) writeReportSettingsTx(ctx context.Context, org, id, actor string, version int64, w *settingWrite) (d ReportDraft, group string, fit *render.PageFit, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return d, "", nil, err
	}
	defer tx.Rollback(ctx)
	r, err := readReport(ctx, tx, org, id)
	if err != nil {
		return d, "", nil, err
	}
	if err := lockProject(ctx, tx, org, r.ProjectID); err != nil {
		return d, "", nil, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return d, "", nil, err
	}
	// Re-read under the lock: a refresh may have moved the current draft.
	r, err = readReport(ctx, tx, org, id)
	if err != nil {
		return d, "", nil, err
	}
	if r.CurrentDraftVersionID == "" {
		return d, "", nil, ErrInvalidReport
	}
	// The sections are rebuilt below; only the frozen state is read.
	d, err = readDraftState(ctx, tx, org, r.CurrentDraftVersionID)
	if err != nil {
		return d, "", nil, err
	}
	if d.Status != "draft" || !isRFPTemplate(d.TemplateID) {
		return d, "", nil, ErrInvalidReport
	}
	if version > 0 && d.Version != version {
		return d, "", nil, ErrVersionConflict
	}
	settings, err := readReportSettings(ctx, tx, org, d.ID)
	if err != nil {
		return d, "", nil, err
	}
	if w.pick != nil {
		if w.changes, err = w.pick(settings); err != nil {
			return d, "", nil, err
		}
		if err := validChanges(w.changes); err != nil {
			return d, "", nil, err
		}
	}
	changes := w.changes
	// Only a package's RFP or RFT has a tender to hold these; any other
	// report (an RFI's transmittal) keeps its own.
	onTender := r.PackageID != "" && (r.Kind == "rfp" || r.Kind == "rft")
	for _, c := range changes {
		if onTender && rfp.MovedToTender(c.Key) {
			return d, "", nil, ErrMovedToTender
		}
	}
	var before *render.PageFit
	if w.pageLimit {
		if before, err = s.draftFit(ctx, tx, org, r, d.ID); err != nil {
			return d, "", nil, err
		}
	}
	run := DraftRunOf(ctx)
	if _, ok := groupDraft(d.SourceRevisions); ok {
		for _, c := range changes {
			if w.keep {
				err = keepDraftedSetting(ctx, tx, org, d.ID, actor, c.Key, settings)
			} else {
				err = s.writeGroupSetting(ctx, tx, org, r, d, actor, c, run, settings)
			}
			if err != nil {
				return d, "", nil, settingError(c.Key, err)
			}
		}
		if d, err = s.recomposeGroupTx(ctx, tx, org, r); err != nil {
			return d, "", nil, err
		}
		group = r.ID
	} else {
		disc, sk, drivers, current, err := s.storedRFP(d.SourceRevisions, settings)
		if err != nil {
			return d, "", nil, err
		}
		for _, c := range changes {
			if w.keep {
				err = keepDraftedSetting(ctx, tx, org, d.ID, actor, c.Key, settings)
			} else {
				err = s.writeRFPSetting(ctx, tx, org, r.ProjectID, actor, d.ID, disc, sk, drivers, current, c, run, settings)
			}
			if err != nil {
				return d, "", nil, settingError(c.Key, err)
			}
		}
		if d, err = s.rebuildRFPDraftTx(ctx, tx, org, d, rfp.Resolve(disc, sk, drivers, settings)); err != nil {
			return d, "", nil, err
		}
		// A member's choice changes its combined engagement's document too, in
		// this transaction.
		if group, err = s.recomposeGroupOf(ctx, tx, org, r); err != nil {
			return d, "", nil, err
		}
	}
	if w.pageLimit {
		if fit, err = s.draftFit(ctx, tx, org, r, d.ID); err != nil {
			return d, "", nil, err
		}
		// Past the limit is refused, unless the draft was already past it
		// and this change makes it no longer. Text is never shrunk and scope
		// never dropped to fit (owner decision O1).
		if !fit.Fits && (before.Fits || fit.Pages > before.Pages) {
			return d, "", fit, RFPPageLimitError{Pages: fit.Pages, Limit: fit.Limit}
		}
	}
	return d, group, fit, s.finishReportWrite(ctx, tx, org, r, d.ID, "ready")
}

// rebuildRFPDraftTx writes a discipline draft's sections from its resolved
// RFP, with the user's edits and references, in the caller's transaction.
func (s *Store) rebuildRFPDraftTx(ctx context.Context, tx pgx.Tx, org string, d ReportDraft, resolved rfp.Resolved) (ReportDraft, error) {
	template, ok := s.workCatalog().CurrentReportTemplate(d.TemplateID)
	if !ok {
		return d, ErrInvalidReport
	}
	edits, err := readReportEdits(ctx, tx, org, d.ID)
	if err != nil {
		return d, err
	}
	sections, err := rfp.Sections(resolved, template)
	if err != nil {
		return d, err
	}
	if sections, err = reports.ApplyEdits(sections, edits); err != nil {
		return d, err
	}
	sections, refs, err := reports.Cite(sections)
	if err != nil {
		return d, err
	}
	sectionsRaw, _ := json.Marshal(sections)
	if err = tx.QueryRow(ctx, `UPDATE report_versions SET sections=$3::jsonb,version=version+1,updated_at=now() WHERE org_id=$1::uuid AND id=$2::uuid AND status='draft' RETURNING version`, org, d.ID, sectionsRaw).Scan(&d.Version); err != nil {
		return d, err
	}
	d.Sections = sections
	if err := saveReportReferences(ctx, tx, org, d.ID, refs); err != nil {
		return d, err
	}
	d.References = refs
	d.MaterialAssumptions = reports.MaterialAssumptions(refs)
	return d, nil
}

// rebuildTenderRFPs rebuilds the current draft of the package's RFP or RFT
// (a combined engagement's whole document) after its tender's list changed,
// so the draft prints the tender's documents. A report with no draft, or
// one never built from the rules, is left as it is.
func (s *Store) rebuildTenderRFPs(ctx context.Context, tx pgx.Tx, org, project, pkg string) error {
	rows, err := tx.Query(ctx, `SELECT id::text FROM reports WHERE org_id=$1::uuid AND project_id=$2::uuid AND package_id=$3::uuid AND kind IN ('rfp','rft') AND current_draft_version_id IS NOT NULL ORDER BY created_at, id`, org, project, pkg)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		r, err := readReport(ctx, tx, org, id)
		if err != nil {
			return err
		}
		d, err := readDraftState(ctx, tx, org, r.CurrentDraftVersionID)
		if err != nil {
			return err
		}
		if d.Status != "draft" || !isRFPTemplate(d.TemplateID) {
			continue
		}
		if _, ok := groupDraft(d.SourceRevisions); ok {
			if _, err := s.recomposeGroupTx(ctx, tx, org, r); err != nil {
				return err
			}
		} else {
			settings, err := readReportSettings(ctx, tx, org, d.ID)
			if err != nil {
				return err
			}
			_, _, _, resolved, err := s.storedRFP(d.SourceRevisions, settings)
			if errors.Is(err, ErrInvalidReport) {
				continue
			}
			if err != nil {
				return err
			}
			if _, err := s.rebuildRFPDraftTx(ctx, tx, org, d, resolved); err != nil {
				return err
			}
		}
		if err := BumpRevision(ctx, tx, org, project, "reports"); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]string{"project_id": project, "report_id": r.ID, "version_id": d.ID, "state": "ready"})
		if _, err := appendEvent(ctx, s.q.WithTx(tx), org, "report", "", string(payload)); err != nil {
			return err
		}
	}
	return nil
}

// transmittalSelection turns the document ids a user chose into the
// schedule rows the RFP prints. Missing, foreign and duplicate ids are
// refused without revealing whether they exist.
func transmittalSelection(ctx context.Context, tx pgx.Tx, org, project string, value json.RawMessage) (json.RawMessage, error) {
	var ids []string
	if len(value) > 200000 || json.Unmarshal(value, &ids) != nil || ids == nil || len(ids) > 5000 {
		return nil, ErrInvalidSetting
	}
	docs, err := reportDocumentScheduleSelection(ctx, tx, org, project, ids)
	if err != nil {
		return nil, err
	}
	if len(docs) != len(ids) {
		return nil, ErrInvalidSetting
	}
	return json.Marshal(docs)
}

// SetReportFact writes a project fact edited in an RFP to its one home in
// Profile, then refreshes the draft from the saved project, so derived facts
// follow and the draft stays current (owner decision). A nil value
// clears the user's word so the documents show again; "unknown" records
// that it is not known. Other drafts that read the old value go stale.
func (s *Store) SetReportFact(ctx context.Context, org, id, actor, appBuild, name string, value *string, version int64) (ReportDraft, error) {
	if s.profileBuild == nil {
		return ReportDraft{}, fmt.Errorf("profile build configuration unavailable")
	}
	project, home, err := s.reportFactHome(ctx, org, id, name, value, version)
	if err != nil {
		return ReportDraft{}, err
	}
	if home.Kind == rfp.HomeSite {
		err = s.writeSiteFact(ctx, org, project, home.Key, value)
	} else {
		err = s.writeProfileFact(ctx, org, project, actor, home, value)
	}
	if err != nil {
		return ReportDraft{}, err
	}
	return s.RefreshReport(ctx, org, id, actor, appBuild, true)
}

// reportFactHome checks the draft version and the value against the RFP's
// rules and returns the project and the fact's Profile home.
func (s *Store) reportFactHome(ctx context.Context, org, id, name string, value *string, version int64) (string, rfp.Home, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", rfp.Home{}, err
	}
	defer tx.Rollback(ctx)
	r, err := readReport(ctx, tx, org, id)
	if err != nil {
		return "", rfp.Home{}, err
	}
	if r.CurrentDraftVersionID == "" {
		return "", rfp.Home{}, ErrInvalidReport
	}
	d, err := readReportDraft(ctx, tx, org, r.CurrentDraftVersionID)
	if err != nil {
		return "", rfp.Home{}, err
	}
	if d.Status != "draft" || !isRFPTemplate(d.TemplateID) {
		return "", rfp.Home{}, ErrInvalidReport
	}
	if d.Version != version {
		return "", rfp.Home{}, ErrVersionConflict
	}
	var sk knowledge.RFPSkeleton
	var drivers rfp.DriverSet
	if _, ok := groupDraft(d.SourceRevisions); ok {
		sk, drivers, err = s.groupFactBasis(ctx, tx, org, r, d)
	} else {
		_, sk, drivers, _, err = s.storedRFP(d.SourceRevisions, rfp.Settings{})
	}
	if err != nil {
		return "", rfp.Home{}, err
	}
	home := rfp.FactHome(sk, drivers, name)
	v := ""
	if value != nil {
		v = *value
	}
	if !home.Writable() || rfp.ValidateFact(sk, name, v) != nil {
		return "", rfp.Home{}, rfp.ErrInvalidSetting
	}
	return r.ProjectID, home, nil
}

// writeProfileFact records the user's word on the whole project. A yes/no
// determinant stores stated_true or stated_false.
func (s *Store) writeProfileFact(ctx context.Context, org, project, actor string, home rfp.Home, value *string) error {
	part, err := s.EnsureWholePart(ctx, org, project)
	if err != nil {
		return err
	}
	scope := s.profileBuild.Catalog.KeyScope(home.Key)
	if scope == "" {
		scope = "project"
	}
	switch {
	case value == nil:
		_, err = s.DeleteUserValue(ctx, org, project, part.ID, home.Key, scope, nil)
	case *value == "unknown":
		_, err = s.SetUserValue(ctx, org, project, part.ID, actor, home.Key, UserWrite{State: "unknown", Origin: "user", Meaning: "stated", Scope: scope})
	default:
		v := *value
		if home.Kind == rfp.HomeDeterminant {
			v = map[string]string{"yes": "stated_true", "no": "stated_false"}[v]
		}
		_, err = s.SetUserValue(ctx, org, project, part.ID, actor, home.Key, UserWrite{Value: &v, State: "set", Origin: "user", Meaning: "stated", Scope: scope})
	}
	return err
}

// writeSiteFact sets the site's address or lot; clearing or "unknown"
// leaves it blank.
func (s *Store) writeSiteFact(ctx context.Context, org, project, key string, value *string) error {
	site, err := s.ProjectSite(ctx, org, project)
	if err != nil {
		return err
	}
	v := ""
	if value != nil && *value != "unknown" {
		v = *value
	}
	if key == "site.lot" {
		_, err = s.UpdateSite(ctx, org, site.ID, site.Version, nil, nil, &v)
	} else {
		_, err = s.UpdateSite(ctx, org, site.ID, site.Version, nil, &v, nil)
	}
	return err
}

// rfpControls is the editor payload for a consultant RFP draft.
func (s *Store) rfpControls(ctx context.Context, tx pgx.Tx, org string, d ReportDraft) (*rfp.Controls, error) {
	settings, err := readReportSettings(ctx, tx, org, d.ID)
	if err != nil {
		return nil, err
	}
	disc, sk, _, resolved, err := s.storedRFP(d.SourceRevisions, settings)
	if err != nil {
		return nil, err
	}
	c := rfp.BuildControls(resolved, disc, sk, settings)
	c.Drafted = settings.DraftMarks()
	return &c, nil
}

// rfpIssueChecks refuses issue of a consultant RFP while blocking checks
// remain. Other report kinds have none.
func (s *Store) rfpIssueChecks(ctx context.Context, tx pgx.Tx, org string, r Report, d ReportDraft) ([]rfp.Check, error) {
	if !isRFPTemplate(d.TemplateID) {
		return nil, nil
	}
	if _, ok := groupDraft(d.SourceRevisions); ok {
		return s.groupBlocking(ctx, tx, org, r, d)
	}
	settings, err := readReportSettings(ctx, tx, org, d.ID)
	if err != nil {
		return nil, err
	}
	_, _, _, resolved, err := s.storedRFP(d.SourceRevisions, settings)
	if err != nil {
		return nil, err
	}
	return resolved.Blocking(), nil
}

// writeRFPSetting validates and stores one setting of a discipline's draft,
// updating settings to match. The caller rebuilds the draft.
func (s *Store) writeRFPSetting(ctx context.Context, tx pgx.Tx, org, project, actor, draftID string, disc knowledge.RFPDiscipline, sk knowledge.RFPSkeleton, drivers rfp.DriverSet, current rfp.Resolved, c SettingChange, run string, settings rfp.Settings) (err error) {
	key, value := c.Key, c.Value
	basis, err := settingBasisFor(c, run, actor, settings)
	if err != nil {
		return err
	}
	// Older Hydraulic drafts had one water/sanitary choice. Once either
	// service is edited, keep the other at the position the user saw.
	if disc.ID == "hydraulic-services" && key == "position:domestic" {
		if _, set := settings["position:sanitary"]; !set {
			if p := current.Position("sanitary"); p.Value != "" {
				raw, _ := json.Marshal(p.Value)
				// It keeps the position the PM saw, so it is the PM's even when
				// the model's change to domestic made it.
				_, err = tx.Exec(ctx, `INSERT INTO report_settings(org_id,report_version_id,key,value,basis,user_id) VALUES($1::uuid,$2::uuid,'position:sanitary',$3::jsonb,'{}'::jsonb,$4::uuid)`, org, draftID, raw, actor)
				if err != nil {
					return err
				}
				settings["position:sanitary"] = rfp.Setting{Value: raw}
			}
		}
	}
	if value == nil {
		if _, ok := settings[key]; !ok {
			return ErrNotFound
		}
		if _, err = tx.Exec(ctx, `DELETE FROM report_settings WHERE org_id=$1::uuid AND report_version_id=$2::uuid AND key=$3`, org, draftID, key); err != nil {
			return err
		}
		delete(settings, key)
	} else {
		if rfp.DocumentListSetting(key) {
			if value, err = transmittalSelection(ctx, tx, org, project, value); err != nil {
				return err
			}
		}
		if err := rfp.ValidateSetting(disc, sk, drivers, key, value); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO report_settings(org_id,report_version_id,key,value,basis,user_id) VALUES($1::uuid,$2::uuid,$3,$4::jsonb,$5::jsonb,$6::uuid) ON CONFLICT(org_id,report_version_id,key) DO UPDATE SET value=EXCLUDED.value,basis=EXCLUDED.basis,user_id=EXCLUDED.user_id,version=report_settings.version+1,updated_at=now()`, org, draftID, key, []byte(value), []byte(basis), actor)
		if err != nil {
			return err
		}
		settings[key] = rfp.Setting{Value: value, Basis: basis}
	}
	return nil
}
