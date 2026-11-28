package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/procurement"
	"sitewise/internal/profile"
)

var ErrInvalidPackage = errors.New("invalid package")

var ErrDuplicatePackage = errors.New("discipline already has a package")

// PackageOverview is everything the Packages tab proposes, read from one
// consistent snapshot. Proposals are computed here and never stored.
type PackageOverview struct {
	Items        []procurement.Package           `json:"items"`
	Suggestions  []procurement.PackageSuggestion `json:"suggestions"`
	Route        RouteState                      `json:"route"`
	ProposedWork *procurement.WorksProposal      `json:"proposed_works"`
	Gaps         []procurement.Gap               `json:"gaps"`
	// Prompts offer to combine rows made before combined engagements
	// (docs/plans/2026-11-07-combined-engagements-slice5.md).
	Prompts []procurement.CombinePrompt `json:"prompts"`
}

// RouteState is the procurement route packages follow. Value is empty when
// the profile has no applied answer and D&C is assumed.
type RouteState struct {
	Value          string `json:"value"`
	BuilderDesigns bool   `json:"builder_designs"`
	Confirm        bool   `json:"confirm"`
}

func (s *Store) ReadPackageOverview(ctx context.Context, org, project string) ([]procurement.Package, []procurement.PackageSuggestion, error) {
	o, err := s.ReadPackageProposals(ctx, org, project)
	return o.Items, o.Suggestions, err
}

func (s *Store) ReadPackageProposals(ctx context.Context, org, project string) (PackageOverview, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return PackageOverview{}, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE org_id=$1::uuid AND id=$2::uuid)`, org, project).Scan(&exists); err != nil {
		return PackageOverview{}, err
	}
	if !exists {
		return PackageOverview{}, ErrNotFound
	}
	o, err := s.packageOverview(ctx, tx, org, project)
	if err != nil {
		return o, err
	}
	return o, tx.Commit(ctx)
}

func (s *Store) packageOverview(ctx context.Context, tx pgx.Tx, org, project string) (PackageOverview, error) {
	var o PackageOverview
	items, err := readPackages(ctx, tx, org, project)
	if err != nil {
		return o, err
	}
	facts, err := readPackageFacts(ctx, tx, org, project)
	if err != nil {
		return o, err
	}
	classes, workTypes, scope := profile.PackageBaselineFacts(s.workCatalog(), facts)
	complexity := profile.PackageComplexityFacts(facts)
	route := complexity["procurement_route"]
	o.Route = RouteState{Value: route, BuilderDesigns: procurement.BuilderDesigns(route), Confirm: procurement.RouteNeedsConfirm(route)}
	o.Items = items
	// A consultant the PM removed stays removed, so retired titles and
	// dismissed suggestions count too.
	removed, err := readRetiredServiceTitles(ctx, tx, org, project)
	if err != nil {
		return o, err
	}
	decisions, err := readProposalDecisions(ctx, tx, org, project)
	if err != nil {
		return o, err
	}
	dismissed := map[string]bool{}
	for key, d := range decisions {
		if d.Decision == "dismissed" {
			dismissed[key] = true
		}
	}
	o.Suggestions = procurement.SuggestedPackages(s.workCatalog(), procurement.SuggestionInputs{Classes: classes, WorkTypes: workTypes, Scope: scope,
		Facts: complexity, Existing: append(append([]procurement.Package{}, items...), removed...), Dismissed: dismissed})
	// Under D&C a consultant is proposed with novation as an option the
	// client elects later, never as a novation.
	for i := range o.Suggestions {
		o.Suggestions[i].Novation = procurement.DefaultNovation(route)
	}
	work, err := readWorkItems(ctx, tx, org, project)
	if err != nil {
		return o, err
	}
	assignments, err := readAssignments(ctx, tx, org, project)
	if err != nil {
		return o, err
	}
	o.Gaps, err = procurement.CheckGaps(work, items, assignments, s.workCatalog())
	if err != nil {
		return o, err
	}
	o.ProposedWork = procurement.ProposeHeadContract(o.Gaps, work, items, route)
	awarded, err := awardedPackages(ctx, tx, org, project)
	if err != nil {
		return o, err
	}
	o.Prompts = procurement.CombinePrompts(items, s.namesSubconsultants, awarded, dismissed)
	return o, nil
}

// namesSubconsultants reports a discipline whose RFP role names the
// consultants it engages: the lead an "engaged by" row belongs with.
func (s *Store) namesSubconsultants(discipline string) bool {
	cat := s.workCatalog()
	if cat == nil {
		return false
	}
	d, ok := cat.RFPForDiscipline(discipline)
	if !ok {
		return false
	}
	for _, row := range d.Role {
		if strings.Contains(row.Text, "{engagement}") {
			return true
		}
	}
	return false
}

// awardedPackages holds the project's packages with a live award.
func awardedPackages(ctx context.Context, q rowQuerier, org, project string) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT package_id::text FROM awards WHERE org_id=$1::uuid AND project_id=$2::uuid AND undone_at IS NULL`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// readPackageFacts reads the profile rows packages are proposed from.
func readPackageFacts(ctx context.Context, tx pgx.Tx, org, project string) ([]profile.Row, error) {
	rows, err := tx.Query(ctx, `SELECT r.key,COALESCE(r.value,''),r.band,r.origin,r.meaning,r.review_status,r.value_state FROM profile_rows r JOIN project_parts p ON p.org_id=r.org_id AND p.site_id=r.site_id AND p.id=r.part_id WHERE r.org_id=$1::uuid AND r.project_id=$2::uuid AND (r.key='hdr.work_type' OR r.key='hdr.building_class' OR (p.kind='whole' AND (r.key LIKE 'det.%' OR r.key LIKE 'hdr.cond.%' OR r.key LIKE 'scope.%')))`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	facts := []profile.Row{}
	for rows.Next() {
		var row profile.Row
		if err := rows.Scan(&row.Key, &row.Value, &row.Band, &row.Origin, &row.Meaning, &row.ReviewStatus, &row.ValueState); err != nil {
			return nil, err
		}
		facts = append(facts, row)
	}
	return facts, rows.Err()
}

// readRetiredServiceTitles lists removed consultant packages as packages
// carrying only kind and title, enough to keep them out of the suggestions.
func readRetiredServiceTitles(ctx context.Context, q rowQuerier, org, project string) ([]procurement.Package, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT title FROM packages WHERE org_id=$1::uuid AND project_id=$2::uuid AND kind='services' AND role='single' AND retired_at IS NOT NULL`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []procurement.Package{}
	for rows.Next() {
		p := procurement.Package{Kind: "services"}
		if err := rows.Scan(&p.Title); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func readPackages(ctx context.Context, q rowQuerier, org, project string) ([]procurement.Package, error) {
	rows, err := q.Query(ctx, `SELECT to_jsonb(p)||jsonb_build_object('stages',COALESCE((SELECT jsonb_agg(to_jsonb(s) ORDER BY ordinal,label,id) FROM package_stages s WHERE s.org_id=p.org_id AND s.project_id=p.project_id AND s.package_id=p.id AND s.retired_at IS NULL),'[]'::jsonb)) FROM packages p WHERE org_id=$1::uuid AND project_id=$2::uuid AND retired_at IS NULL ORDER BY title,id`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []procurement.Package{}
	for rows.Next() {
		var raw []byte
		var p procurement.Package
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ReadPackages(ctx context.Context, org, project string) ([]procurement.Package, error) {
	if _, err := s.GetProject(ctx, org, project); err != nil {
		return nil, err
	}
	return readPackages(ctx, s.pool, org, project)
}

// errEngagedByRetired refuses a new "engaged by" value: a subconsultant is
// combined with its lead (combined engagements slice 5, owner decision 3).
// Stored values stay and keep their RFP wording until the PM combines.
var errEngagedByRetired = fmt.Errorf("%w: engaged by is retired; combine the consultant with its lead on Procurement instead", ErrInvalidPackage)

func (s *Store) CreatePackage(ctx context.Context, org, project, actor string, p procurement.Package) (procurement.Package, error) {
	if p.EngagedBy != "" {
		return p, errEngagedByRetired
	}
	if len(p.Stages) > 100 {
		return p, fmt.Errorf("%w: too many stages", ErrInvalidPackage)
	}
	if err := procurement.ValidatePackage(p); err != nil {
		return p, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return p, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return p, err
	}
	if p, err = s.createPackageTx(ctx, tx, org, project, actor, p); err != nil {
		return p, err
	}
	if err := s.finishPackagesWrite(ctx, tx, org, project); err != nil {
		return p, err
	}
	return p, nil
}

// createPackageTx is CreatePackage in the caller's transaction, under its
// project lock, without the packages event: POST /tenders makes a titled
// package and its tender row together.
func (s *Store) createPackageTx(ctx context.Context, tx pgx.Tx, org, project, actor string, p procurement.Package) (procurement.Package, error) {
	if err := procurement.ValidatePackage(p); err != nil {
		return p, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	var projectExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE org_id=$1::uuid AND id=$2::uuid)`, org, project).Scan(&projectExists); err != nil {
		return p, err
	}
	if !projectExists {
		return p, ErrNotFound
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return p, err
	}
	p.ID, p.ProjectID, p.Version = newID(), project, 1
	p.Origin, p.ReviewStatus, p.Meaning = "user", "accepted_for_planning", "stated"
	p.SourceProposalKey, p.RetiredAt = "", nil
	p.Provenance, _ = json.Marshal(map[string]string{"actor": actor})
	_, err := tx.Exec(ctx, `INSERT INTO packages(org_id,id,project_id,kind,works_scope,discipline_id,title,novation,lifecycle_status,origin,review_status,meaning,provenance,engaged_by) VALUES($1::uuid,$2::uuid,$3::uuid,$4,NULLIF($5,''),NULLIF($6,''),$7,$8,$9,'user','accepted_for_planning','stated',$10::jsonb,NULLIF($11,''))`, org, p.ID, project, p.Kind, p.WorksScope, p.DisciplineID, p.Title, p.NovationState(), p.LifecycleStatus, p.Provenance, p.EngagedBy)
	if err != nil {
		return p, err
	}
	plan, err := readStagePlan(ctx, tx, org, project, false)
	if err != nil {
		return p, err
	}
	if p.Stages == nil {
		p.Stages = s.defaultStages(p, plan)
	} else {
		for i := range p.Stages {
			p.Stages[i].Origin = "user"
		}
	}
	for i := range p.Stages {
		stage, err := s.insertPackageStage(ctx, tx, org, p, p.Stages[i], plan)
		if err != nil {
			return p, err
		}
		p.Stages[i] = stage
	}
	return p, nil
}

// CreateDisciplinePackage saves the package a Procurement row stands for.
// The caller supplies a package from procurement.DisciplinePackage; novation
// follows the procurement route, as for accepted proposals. One live
// package per discipline keeps the table one row per discipline.
func (s *Store) CreateDisciplinePackage(ctx context.Context, org, project, actor string, p procurement.Package) (procurement.Package, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return p, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return p, err
	}
	if p, err = s.createDisciplinePackageTx(ctx, tx, org, project, actor, p); err != nil {
		return p, err
	}
	return p, s.finishPackagesWrite(ctx, tx, org, project)
}

// createDisciplinePackageTx is CreateDisciplinePackage in the caller's
// transaction, under its project lock, without the packages event.
func (s *Store) createDisciplinePackageTx(ctx context.Context, tx pgx.Tx, org, project, actor string, p procurement.Package) (procurement.Package, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE org_id=$1::uuid AND id=$2::uuid)`, org, project).Scan(&exists); err != nil {
		return p, err
	}
	if !exists {
		return p, ErrNotFound
	}
	if p.DisciplineID == "" {
		return p, ErrInvalidPackage
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return p, err
	}
	facts, err := readPackageFacts(ctx, tx, org, project)
	if err != nil {
		return p, err
	}
	p.Novation = procurement.NovationNo
	if p.Kind == "services" {
		p.Novation = procurement.DefaultNovation(profile.PackageComplexityFacts(facts)["procurement_route"])
	}
	if err := procurement.ValidatePackage(p); err != nil {
		return p, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	plan, err := readStagePlan(ctx, tx, org, project, false)
	if err != nil {
		return p, err
	}
	p.Stages = s.defaultStages(p, plan)
	provenance, _ := json.Marshal(map[string]string{"actor": actor, "discipline": p.DisciplineID})
	// A discipline the user picked is their choice, not a calculation.
	// insertProposedPackage refuses a discipline a live package holds.
	p.Origin = "user"
	return s.insertProposedPackage(ctx, tx, org, project, p, provenance, plan)
}

func packageActor(ctx context.Context, tx pgx.Tx, org, actor string) error {
	if actor == "" {
		return ErrNotFound
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE org_id=$1::uuid AND id=$2::uuid)`, org, actor).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

// insertPackageStage creates one stage. plan is the program's stage plan
// (nil when the project has none): the stage points at its program stage
// and the package records the plan the first time one of its stages does.
func (s *Store) insertPackageStage(ctx context.Context, tx pgx.Tx, org string, p procurement.Package, stage procurement.Stage, plan *stagePlan) (procurement.Stage, error) {
	if err := s.linkPackageStage(p, &stage, plan); err != nil {
		return stage, err
	}
	if err := procurement.ValidateStage(stage, p, s.workCatalog()); err != nil {
		return stage, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	stage.ID, stage.ProjectID, stage.PackageID, stage.Version, stage.RetiredAt, stage.RemovedFromProgram = newID(), p.ProjectID, p.ID, 1, nil, nil
	// Caller-supplied stages are user choices; only the service creates defaults.
	if stage.Origin != "calculation" {
		stage.Origin = "user"
	}
	_, err := tx.Exec(ctx, `INSERT INTO package_stages(org_id,id,project_id,package_id,stage_id,label,ordinal,novation_phase,origin,program_stage_id,stage_revision) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,NULLIF($11,0))`, org, stage.ID, p.ProjectID, p.ID, stage.StageID, stage.Label, stage.Ordinal, stage.NovationPhase, stage.Origin, stage.ProgramStageID, stage.StageRevision)
	if err != nil || stage.ProgramStageID == "" {
		return stage, err
	}
	raw, _ := json.Marshal(plan.recorded())
	_, err = tx.Exec(ctx, `UPDATE packages SET stage_plan=$4::jsonb,stage_revision=$5 WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND stage_plan IS NULL`, org, p.ProjectID, p.ID, raw, plan.Revision)
	return stage, err
}

func (s *Store) finishPackagesWrite(ctx context.Context, tx pgx.Tx, org, project string) error {
	if err := s.packagesChanged(ctx, tx, org, project); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// packagesChanged bumps the packages revision and tells Packages listeners,
// without committing, so a write that also touches reports can share it.
func (s *Store) packagesChanged(ctx context.Context, tx pgx.Tx, org, project string) error {
	if err := matchUnassignedSubmissions(ctx, tx, org, project, ""); err != nil {
		return err
	}
	if err := BumpRevision(ctx, tx, org, project, "packages"); err != nil {
		return err
	}
	revisions, err := readRevisions(ctx, tx, org, project)
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"project_id": project, "revision": revisions.Packages})
	_, err = appendEvent(ctx, s.q.WithTx(tx), org, "packages", "", string(payload))
	return err
}
