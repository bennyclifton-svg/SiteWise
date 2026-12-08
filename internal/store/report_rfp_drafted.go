package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/knowledge"
	"sitewise/internal/reports"
	"sitewise/internal/reports/render"
	"sitewise/internal/rfp"
)

// Tailored RFPs and RFTs (docs/plans/2026-12-08-work-runs.md, section 7).
// The model writes an RFP's settings from chat or in a work run; each is
// recorded as drafted in the setting's basis (rfp/drafted.go), shown orange
// until the PM keeps it or edits it, undone in one step, and never written
// over a setting the PM typed or kept. Issue refuses while any is orange. A
// draft discipline file no longer blocks issue once the RFP is tailored and
// nothing on it is orange (owner decision 3, 8 December 2026).

// RFPWrite is what an RFP settings write leaves: the draft, the combined
// engagement recomposed with it ("" when none), the keys written, and the
// page count after it when the write was held to the page limit.
type RFPWrite struct {
	Draft ReportDraft     `json:"draft"`
	Group string          `json:"group,omitempty"`
	Keys  []string        `json:"keys"`
	Fit   *render.PageFit `json:"page_fit,omitempty"`
}

// RFPSettingTakenError refuses the model's change to a setting the PM typed
// or kept: a run never overwrites the PM.
type RFPSettingTakenError struct{ Key string }

func (e RFPSettingTakenError) Error() string {
	return e.Key + " was set by the PM; it is theirs to change"
}

// RFPNotDraftedError refuses keeping or clearing a setting that is not the
// model's draft: a PM's setting is never removed this way.
type RFPNotDraftedError struct{ Key string }

func (e RFPNotDraftedError) Error() string { return e.Key + " is not drafted" }

// ErrNothingDrafted: keep all or clear all on an RFP with nothing orange.
var ErrNothingDrafted = errors.New("nothing on this RFP is drafted")

// RFPPageLimitError refuses a drafted change that takes the RFP past its
// page limit. Text is never shrunk and scope never dropped to fit (O1).
type RFPPageLimitError struct{ Pages, Limit int }

func (e RFPPageLimitError) Error() string {
	return fmt.Sprintf("this would make the RFP %d pages; its limit is %d", e.Pages, e.Limit)
}

// RFPDraftedError refuses issue while tailored settings are still orange.
// Its words follow Send's for drafted figures ("3 drafted values still to
// check").
type RFPDraftedError struct{ Count int }

func (e RFPDraftedError) Error() string {
	if e.Count == 1 {
		return "1 tailored line still to check"
	}
	return fmt.Sprintf("%d tailored lines still to check", e.Count)
}

type draftRunKey struct{}

// WithDraftRun names the work run whose writes these are, so a drafted
// setting records it. Only the run's own code sets it.
func WithDraftRun(ctx context.Context, run string) context.Context {
	return context.WithValue(ctx, draftRunKey{}, run)
}

// DraftRunOf is the work run a context's writes belong to, or "".
func DraftRunOf(ctx context.Context) string {
	run, _ := ctx.Value(draftRunKey{}).(string)
	return run
}

// settingBasisFor is the basis one write leaves. The model's change is
// drafted with its source, and refused on a setting the PM set. The PM's
// own write over a setting the model wrote confirms it (an edit is a
// confirmation), keeping where it came from; any other is the PM's alone.
// A write that only adds to a setting (SettingChange.Adds) confirms
// nothing: a drafted setting keeps its drafted basis.
func settingBasisFor(c SettingChange, run, actor string, settings rfp.Settings) (json.RawMessage, error) {
	prev, had := settings[c.Key]
	if c.Source == "" {
		if _, drafted := prev.Drafted(); had && drafted && c.Adds {
			return prev.Basis, nil
		}
		if had {
			return rfp.ConfirmedBasis(prev, actor), nil
		}
		return json.RawMessage(`{}`), nil
	}
	if had {
		if _, drafted := prev.Drafted(); !drafted {
			return nil, RFPSettingTakenError{Key: c.Key}
		}
	}
	source := strings.TrimSpace(c.Source)
	if c.Value == nil || !rfp.ValidSource(source) {
		return nil, ErrInvalidSetting
	}
	return rfp.DraftedBasis(rfp.DraftMark{Source: source, Run: run}), nil
}

// keepDraftedSetting confirms one drafted setting in place: the value stays,
// the PM becomes the one who set it.
func keepDraftedSetting(ctx context.Context, tx pgx.Tx, org, draftID, actor, key string, settings rfp.Settings) error {
	prev, ok := settings[key]
	if _, drafted := prev.Drafted(); !ok || !drafted {
		return RFPNotDraftedError{Key: key}
	}
	basis := rfp.ConfirmedBasis(prev, actor)
	if _, err := tx.Exec(ctx, `UPDATE report_settings SET basis=$4::jsonb,user_id=$5::uuid,version=version+1,updated_at=now() WHERE org_id=$1::uuid AND report_version_id=$2::uuid AND key=$3`, org, draftID, key, []byte(basis), actor); err != nil {
		return err
	}
	settings[key] = rfp.Setting{Value: prev.Value, Basis: basis}
	return nil
}

// draftedPick chooses drafted settings to keep or clear: the named keys,
// each of which must be drafted, or every drafted setting when keys is nil.
func draftedPick(keys []string) func(rfp.Settings) ([]SettingChange, error) {
	return func(settings rfp.Settings) ([]SettingChange, error) {
		marks := settings.DraftMarks()
		if keys == nil {
			for key := range marks {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			if len(keys) == 0 {
				return nil, ErrNothingDrafted
			}
		}
		out := make([]SettingChange, 0, len(keys))
		for _, key := range keys {
			if _, ok := marks[key]; !ok {
				return nil, RFPNotDraftedError{Key: key}
			}
			out = append(out, SettingChange{Key: key})
		}
		return out, nil
	}
}

// DraftRFPSettings is chat's write of an RFP's settings, from a turn or a
// work run: every change recorded as drafted with its source, refused on a
// setting the PM set, validated by the RFP's own rules, and refused as a
// whole when it takes the RFP past its page limit. It writes to the
// current draft.
func (s *Store) DraftRFPSettings(ctx context.Context, org, id, actor string, changes []SettingChange) (RFPWrite, error) {
	for _, c := range changes {
		if c.Source == "" || c.Value == nil {
			return RFPWrite{}, ErrInvalidSetting
		}
	}
	return s.writeReportSettings(ctx, org, id, actor, 0, settingWrite{changes: changes, pageLimit: true})
}

// ClearDraftedRFPSettings takes drafted settings off, so those keys go back
// to SiteWise's standard: the named keys, or all when keys is nil. It never
// removes a setting the PM set. version 0 writes to the current draft.
func (s *Store) ClearDraftedRFPSettings(ctx context.Context, org, id, actor string, keys []string, version int64) (RFPWrite, error) {
	return s.writeReportSettings(ctx, org, id, actor, version, settingWrite{pick: draftedPick(keys)})
}

// KeepDraftedRFPSettings is the PM confirming drafted settings: each keeps
// its value and stops being orange. keys nil keeps all.
func (s *Store) KeepDraftedRFPSettings(ctx context.Context, org, id, actor string, keys []string, version int64) (RFPWrite, error) {
	return s.writeReportSettings(ctx, org, id, actor, version, settingWrite{pick: draftedPick(keys), keep: true})
}

// MarkRFPDoubts lays the second reader's doubt beside drafted settings of a
// report's current draft (plan section 6). It changes no value. A key that
// is not drafted is skipped. The write is captured under change, the change
// that last wrote those settings, so that change's Undo still finds each
// row as it was left and puts the standard RFP back. A doubt is clipped to
// the mark's length.
func (s *Store) MarkRFPDoubts(ctx context.Context, org, id, change string, doubts map[string]string) (int, error) {
	marked, err := s.changeContext(ctx, org, change)
	if err != nil {
		return 0, err
	}
	tx, err := s.pool.Begin(marked)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	r, err := readReport(ctx, tx, org, id)
	if err != nil {
		return 0, err
	}
	if err := lockProject(ctx, tx, org, r.ProjectID); err != nil {
		return 0, err
	}
	if r, err = readReport(ctx, tx, org, id); err != nil {
		return 0, err
	}
	if r.CurrentDraftVersionID == "" {
		return 0, ErrInvalidReport
	}
	settings, err := readReportSettings(ctx, tx, org, r.CurrentDraftVersionID)
	if err != nil {
		return 0, err
	}
	n := 0
	for key, doubt := range doubts {
		doubt = clipRunes(strings.Join(strings.Fields(doubt), " "), rfp.MaxDraftSource)
		if !rfp.ValidSource(doubt) {
			return 0, ErrInvalidSetting
		}
		basis, ok := rfp.WithDoubt(settings[key], doubt)
		if !ok {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE report_settings SET basis=$4::jsonb,updated_at=now() WHERE org_id=$1::uuid AND report_version_id=$2::uuid AND key=$3`, org, r.CurrentDraftVersionID, key, []byte(basis)); err != nil {
			return 0, err
		}
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.finishReportWrite(ctx, tx, org, r, r.CurrentDraftVersionID, "ready")
}

// draftFit is how the draft would paginate at issue, by the issue renderer.
func (s *Store) draftFit(ctx context.Context, tx pgx.Tx, org string, r Report, versionID string) (*render.PageFit, error) {
	d, err := readReportDraft(ctx, tx, org, versionID)
	if err != nil {
		return nil, err
	}
	issued, refs, err := reports.IssueContent(d.Sections, r.Kind, false)
	if err != nil {
		return nil, err
	}
	fit := render.Fit(reports.IssueSnapshot{SchemaVersion: 1, ReportID: r.ID, VersionID: d.ID, Kind: r.Kind, Title: reports.IssueTitle(r.Kind, r.Title, d.Number), ReportingDate: d.ReportingDate, SourceRevisions: d.SourceRevisions, Sections: issued, References: refs, RendererVersion: render.Version})
	return &fit, nil
}

// rfpTailoring says whether an RFP draft is tailored and how many of its
// settings are still drafted. A combined engagement counts its own settings
// and every member's; it is tailored only when each member's RFP is.
func (s *Store) rfpTailoring(ctx context.Context, tx pgx.Tx, org string, r Report, d ReportDraft) (tailored bool, drafted int, err error) {
	if !isRFPTemplate(d.TemplateID) {
		return false, 0, nil
	}
	own, err := readReportSettings(ctx, tx, org, d.ID)
	if err != nil {
		return false, 0, err
	}
	tailored, drafted = own.Tailoring()
	st, ok := groupDraft(d.SourceRevisions)
	if !ok {
		return tailored, drafted, nil
	}
	members, settings, err := memberDraftStates(ctx, tx, org, r.ProjectID, st)
	if err != nil {
		return false, 0, err
	}
	all := len(members) > 0
	for _, m := range members {
		if !isRFPTemplate(m.TemplateID) {
			continue
		}
		t, n := settings[m.ID].Tailoring()
		all = all && t
		drafted += n
	}
	return all, drafted, nil
}

// RFPTailor is what the RFP screen shows above the document: whether the
// model has tailored it, and how many changes are still to check.
type RFPTailor struct {
	Tailored bool `json:"tailored"`
	Drafted  int  `json:"drafted"`
}

// RFPSummary is one RFP or RFT of a project, as chat's rfp read lists it.
type RFPSummary struct {
	ReportID  string
	PackageID string
	Kind      string
	Title     string
	// Draft is the current draft's number and version, 0 when none.
	Draft        int
	DraftVersion int64
	// Issued is the latest issue's number, 0 when never issued.
	Issued   int
	Tailored bool
	Drafted  int
}

// ListRFPs lists the project's RFPs and RFTs with where each stands.
func (s *Store) ListRFPs(ctx context.Context, org, project string) ([]RFPSummary, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.id::text, COALESCE(r.package_id::text,''), r.kind, r.title, COALESCE(v.number,0), COALESCE(v.version,0),
 COALESCE((SELECT max(i.number) FROM report_versions i WHERE i.org_id=r.org_id AND i.report_id=r.id AND i.status='issued'),0),
 EXISTS(SELECT 1 FROM report_settings t WHERE t.org_id=r.org_id AND t.report_version_id=v.id AND (t.basis ? 'drafted' OR t.basis ? 'confirmed')),
 (SELECT count(*) FROM report_settings t WHERE t.org_id=r.org_id AND t.report_version_id=v.id AND t.basis ? 'drafted')
FROM reports r LEFT JOIN report_versions v ON v.org_id=r.org_id AND v.id=r.current_draft_version_id
WHERE r.org_id=$1::uuid AND r.project_id=$2::uuid AND r.kind IN ('rfp','rft')
ORDER BY r.kind, r.title, r.created_at, r.id`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RFPSummary{}
	for rows.Next() {
		var x RFPSummary
		if err := rows.Scan(&x.ReportID, &x.PackageID, &x.Kind, &x.Title, &x.Draft, &x.DraftVersion, &x.Issued, &x.Tailored, &x.Drafted); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// RFPRead is one RFP draft as chat reads it: resolved from its frozen
// drivers and settings, with each setting's mark and the page count. A
// combined engagement lists its members instead of one resolution.
type RFPRead struct {
	Report       Report
	Draft        int
	DraftVersion int64
	Settings     rfp.Settings
	Resolved     rfp.Resolved
	Fit          *render.PageFit
	Tailored     bool
	Drafted      int
	// Members are a combined engagement's member reports, by package title.
	Members []RFPMember
	// Fields are the RFP's own fields (field:<key>): those the Profile does
	// not own and the tender does not hold.
	Fields []knowledge.RFPField
}

type RFPMember struct {
	Title    string
	ReportID string
}

// ReadRFP reads one RFP's current draft for chat. It writes nothing and
// calls neither Jev nor the model.
func (s *Store) ReadRFP(ctx context.Context, org, id string) (RFPRead, error) {
	var out RFPRead
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	r, err := readReport(ctx, tx, org, id)
	if err != nil {
		return out, err
	}
	out.Report = r
	if r.CurrentDraftVersionID == "" {
		return out, nil
	}
	d, err := readDraftState(ctx, tx, org, r.CurrentDraftVersionID)
	if err != nil {
		return out, err
	}
	if !isRFPTemplate(d.TemplateID) {
		return out, ErrInvalidReport
	}
	out.Draft, out.DraftVersion = d.Number, d.Version
	if out.Settings, err = readReportSettings(ctx, tx, org, d.ID); err != nil {
		return out, err
	}
	if out.Tailored, out.Drafted, err = s.rfpTailoring(ctx, tx, org, r, d); err != nil {
		return out, err
	}
	if st, ok := groupDraft(d.SourceRevisions); ok {
		// A combined engagement is several RFPs long: its length is checked
		// at issue, as the editor leaves it (ReadReport).
		for _, m := range st.Members {
			out.Members = append(out.Members, RFPMember{Title: m.Title, ReportID: m.ReportID})
		}
		return out, nil
	}
	_, sk, _, resolved, err := s.storedRFP(d.SourceRevisions, out.Settings)
	if err != nil {
		return out, err
	}
	out.Resolved = resolved
	for _, f := range sk.Fields {
		if f.Profile == "" && !rfp.MovedToTender("field:"+f.Key) {
			out.Fields = append(out.Fields, f)
		}
	}
	out.Fit, err = s.draftFit(ctx, tx, org, r, d.ID)
	return out, err
}

// touchRFPSettingsAfterUndo rebuilds each RFP draft whose settings an undo
// put back, as a setting write does. A setting on a draft that is no longer
// the report's current one (refreshed or issued since) is not put back:
// the screen would not show it.
func (s *Store) touchRFPSettingsAfterUndo(ctx context.Context, tx pgx.Tx, org, project string, versions []string) error {
	for _, id := range versions {
		var reportID string
		var current bool
		err := tx.QueryRow(ctx, `SELECT v.report_id::text, r.current_draft_version_id=v.id FROM report_versions v JOIN reports r ON r.org_id=v.org_id AND r.id=v.report_id
WHERE v.org_id=$1::uuid AND v.project_id=$2::uuid AND v.id=$3::uuid AND v.status='draft'`, org, project, id).Scan(&reportID, &current)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !current {
			return ErrChangedSince
		}
		if err != nil {
			return err
		}
		r, err := readReport(ctx, tx, org, reportID)
		if err != nil {
			return err
		}
		d, err := readDraftState(ctx, tx, org, id)
		if err != nil {
			return err
		}
		if _, ok := groupDraft(d.SourceRevisions); ok {
			if _, err := s.recomposeGroupTx(ctx, tx, org, r); err != nil {
				return err
			}
		} else {
			settings, err := readReportSettings(ctx, tx, org, id)
			if err != nil {
				return err
			}
			_, _, _, resolved, err := s.storedRFP(d.SourceRevisions, settings)
			if err != nil {
				return err
			}
			if _, err := s.rebuildRFPDraftTx(ctx, tx, org, d, resolved); err != nil {
				return err
			}
			if _, err := s.recomposeGroupOf(ctx, tx, org, r); err != nil {
				return err
			}
		}
		payload, _ := json.Marshal(map[string]string{"project_id": project, "report_id": reportID, "version_id": id, "state": "ready"})
		if _, err := appendEvent(ctx, s.q.WithTx(tx), org, "report", "", string(payload)); err != nil {
			return err
		}
	}
	return nil
}

// tailorFor fills the editor's drafted marks and the strip's counts.
func (s *Store) tailorFor(ctx context.Context, tx pgx.Tx, org string, r Report, d ReportDraft) (*RFPTailor, error) {
	tailored, drafted, err := s.rfpTailoring(ctx, tx, org, r, d)
	if err != nil {
		return nil, err
	}
	return &RFPTailor{Tailored: tailored, Drafted: drafted}, nil
}
