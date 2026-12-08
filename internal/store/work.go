package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Work runs (docs/plans/2026-12-08-work-runs.md, section 2): one piece of
// background model work on a project. The store keeps the queue, the lease
// a running run holds, what each run cost and the org's month's spend.

// WorkRun is one run as the screen and the runner read it.
type WorkRun struct {
	OrgID          string            `json:"-"`
	ID             string            `json:"id"`
	ProjectID      string            `json:"-"`
	Kind           string            `json:"kind"`
	Subject        map[string]string `json:"subject"`
	SubjectKey     string            `json:"-"`
	Trigger        string            `json:"trigger"`
	ActorID        string            `json:"-"`
	Title          string            `json:"title"`
	Status         string            `json:"status"`
	Note           string            `json:"note"`
	ConversationID string            `json:"conversation_id"`
	TurnID         string            `json:"-"`
	Model          string            `json:"-"`
	Rounds         int               `json:"-"`
	Usage          WorkUsage         `json:"-"`
	CostMicros     int64             `json:"-"`
	Attempts       int               `json:"-"`
	CreatedAt      time.Time         `json:"created_at"`
	StartedAt      *time.Time        `json:"-"`
	FinishedAt     *time.Time        `json:"finished_at"`
	// Waiting is how many of the run's changes wait for the PM's click;
	// only WorkRuns fills it.
	Waiting int `json:"waiting"`
	// Mine is true on a run that acts as the member reading it: its thread
	// is theirs to open. The route fills it.
	Mine bool `json:"mine"`
}

// WorkUsage is a run's token counts as the provider reported them.
type WorkUsage struct {
	In, Out, CacheRead, CacheWrite int64
}

// Live reports whether the run is queued or running.
func (r WorkRun) Live() bool { return r.Status == "queued" || r.Status == "running" }

// ErrRunLive: the subject already has a queued or running run. The live
// run is returned beside it.
var ErrRunLive = errors.New("a run for this is already under way")

const workRunColumns = `org_id::text, id::text, project_id::text, kind, subject, subject_key, trigger, COALESCE(actor_id::text,''), title, status, note,
 COALESCE(conversation_id::text,''), COALESCE(turn_id::text,''), model, rounds, in_tokens, out_tokens, cache_read_tokens, cache_write_tokens,
 cost_micros, attempts, created_at, started_at, finished_at`

func scanWorkRun(row pgx.Row) (WorkRun, error) {
	var r WorkRun
	var subject []byte
	err := row.Scan(&r.OrgID, &r.ID, &r.ProjectID, &r.Kind, &subject, &r.SubjectKey, &r.Trigger, &r.ActorID, &r.Title, &r.Status, &r.Note,
		&r.ConversationID, &r.TurnID, &r.Model, &r.Rounds, &r.Usage.In, &r.Usage.Out, &r.Usage.CacheRead, &r.Usage.CacheWrite,
		&r.CostMicros, &r.Attempts, &r.CreatedAt, &r.StartedAt, &r.FinishedAt)
	if err != nil {
		return WorkRun{}, err
	}
	r.Subject = map[string]string{}
	_ = json.Unmarshal(subject, &r.Subject)
	return r, nil
}

// QueueWorkRun records a run for a project of the org. A run given the
// status "refused" is recorded as already ended, with its note. A subject
// with a live run gets that run back and ErrRunLive.
func (s *Store) QueueWorkRun(ctx context.Context, org string, r WorkRun) (WorkRun, error) {
	return queueWorkRun(ctx, s.pool, org, r)
}

// workQuerier is a pool or a transaction.
type workQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func queueWorkRun(ctx context.Context, q workQuerier, org string, r WorkRun) (WorkRun, error) {
	if r.Status == "" {
		r.Status = "queued"
	}
	subject, err := json.Marshal(r.Subject)
	if err != nil {
		return WorkRun{}, err
	}
	var actor *string
	if r.ActorID != "" {
		actor = &r.ActorID
	}
	row := q.QueryRow(ctx, `INSERT INTO work_runs(org_id,id,project_id,kind,subject,subject_key,trigger,actor_id,title,status,note,finished_at)
SELECT $1::uuid,$2::uuid,p.id,$4,$5::jsonb,$6,$7,$8::uuid,$9,$10,$11,CASE WHEN $10 IN ('queued','running') THEN NULL ELSE now() END
FROM projects p WHERE p.org_id=$1::uuid AND p.id::text=$3
ON CONFLICT (org_id,project_id,subject_key) WHERE status IN ('queued','running') DO NOTHING
RETURNING `+workRunColumns, org, newID(), r.ProjectID, r.Kind, subject, r.SubjectKey, r.Trigger, actor, r.Title, r.Status, r.Note)
	out, err := scanWorkRun(row)
	if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	// No row: the project is not the org's, or the subject has a live run.
	live, err := scanWorkRun(q.QueryRow(ctx, `SELECT `+workRunColumns+` FROM work_runs
WHERE org_id=$1::uuid AND project_id::text=$2 AND subject_key=$3 AND status IN ('queued','running')`, org, r.ProjectID, r.SubjectKey))
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkRun{}, ErrNotFound
	}
	if err != nil {
		return WorkRun{}, err
	}
	return live, ErrRunLive
}

// ErrTooManyTriggered: the project has started its most runs on its own in
// the window.
var ErrTooManyTriggered = errors.New("too many runs started on their own")

// QueueTriggeredWorkRun queues a run a trigger started, unless the project
// has already started most runs on its own since a time. The count and the
// insert are one transaction under the project's work lock, so two
// triggers at once cannot both pass the count.
func (s *Store) QueueTriggeredWorkRun(ctx context.Context, org string, r WorkRun, since time.Time, most int) (WorkRun, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return WorkRun{}, err
	}
	defer tx.Rollback(ctx)
	// Its own key: a long project write never holds up a trigger, nor the
	// reverse.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('work_runs/' || $1 || '/' || $2, 0))`, org, r.ProjectID); err != nil {
		return WorkRun{}, err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM work_runs WHERE org_id=$1::uuid AND project_id::text=$2 AND trigger<>'asked' AND created_at>=$3`,
		org, r.ProjectID, since).Scan(&n); err != nil {
		return WorkRun{}, err
	}
	if n >= most {
		return WorkRun{}, ErrTooManyTriggered
	}
	out, err := queueWorkRun(ctx, tx, org, r)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

// WorkRuns is a project's latest runs, newest first.
func (s *Store) WorkRuns(ctx context.Context, org, project string, limit int) ([]WorkRun, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+workRunColumns+`,
 (SELECT count(*) FROM chat_prepared p WHERE p.org_id=w.org_id AND p.turn_id=w.turn_id AND p.state='waiting')::int
FROM work_runs w WHERE org_id=$1::uuid AND project_id::text=$2
ORDER BY created_at DESC, id LIMIT $3`, org, project, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkRun{}
	for rows.Next() {
		var waiting int
		r, err := scanWorkRun(waitingRow{rows, &waiting})
		if err != nil {
			return nil, err
		}
		r.Waiting = waiting
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetWorkRun is one run of the org's project.
func (s *Store) GetWorkRun(ctx context.Context, org, project, id string) (WorkRun, error) {
	r, err := scanWorkRun(s.pool.QueryRow(ctx, `SELECT `+workRunColumns+` FROM work_runs WHERE org_id=$1::uuid AND project_id::text=$2 AND id::text=$3`, org, project, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkRun{}, ErrNotFound
	}
	return r, err
}

// ClaimWorkRun takes the oldest queued run and marks it running under a
// lease. A run of an org that already has one running waits while another
// org has a run queued, so one org never holds both of the server's slots
// ahead of another; with no other org waiting it is taken. ok is false
// when nothing is queued.
func (s *Store) ClaimWorkRun(ctx context.Context, now time.Time, lease time.Duration) (WorkRun, bool, error) {
	r, err := scanWorkRun(s.pool.QueryRow(ctx, `UPDATE work_runs w SET status='running', attempts=w.attempts+1, lease_until=$1::timestamptz+$2::interval,
 started_at=COALESCE(w.started_at,$1)
WHERE (w.org_id,w.id) = (SELECT q.org_id,q.id FROM work_runs q WHERE q.status='queued'
 ORDER BY EXISTS (SELECT 1 FROM work_runs b WHERE b.org_id=q.org_id AND b.status='running'), q.created_at, q.id
 LIMIT 1 FOR UPDATE OF q SKIP LOCKED)
RETURNING `+workRunColumns, now, lease.String()))
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkRun{}, false, nil
	}
	return r, err == nil, err
}

// RenewWorkLease keeps a running run's lease. ok is false when the run is
// no longer running (stopped from a screen, or failed by a sweep).
func (s *Store) RenewWorkLease(ctx context.Context, org, id string, until time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE work_runs SET lease_until=$3 WHERE org_id=$1::uuid AND id::text=$2 AND status='running'`, org, id, until)
	return err == nil && tag.RowsAffected() == 1, err
}

// SetWorkTurn records the conversation and turn a run writes into, and
// the model it runs on.
func (s *Store) SetWorkTurn(ctx context.Context, org, id, conversation, turn, model string) error {
	_, err := s.pool.Exec(ctx, `UPDATE work_runs SET conversation_id=$3::uuid, turn_id=$4::uuid, model=$5 WHERE org_id=$1::uuid AND id::text=$2`,
		org, id, conversation, turn, model)
	return err
}

// FinishWorkRun ends a running run. A run already ended (stopped from a
// screen) keeps its status; its usage and cost are still recorded.
func (s *Store) FinishWorkRun(ctx context.Context, org, id, status, note string, rounds int, u WorkUsage, micros int64, now time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE work_runs SET
 status=CASE WHEN status IN ('queued','running') THEN $3 ELSE status END,
 note=CASE WHEN status IN ('queued','running') THEN left($4,1000) ELSE note END,
 rounds=$5, in_tokens=$6, out_tokens=$7, cache_read_tokens=$8, cache_write_tokens=$9, cost_micros=$10,
 lease_until=NULL, finished_at=COALESCE(finished_at,$11)
WHERE org_id=$1::uuid AND id::text=$2`, org, id, status, note, rounds, u.In, u.Out, u.CacheRead, u.CacheWrite, micros, now)
	return err
}

// StopWorkRun ends a live run with the note given. It returns the run as
// it now stands; a run that had already ended is returned unchanged.
func (s *Store) StopWorkRun(ctx context.Context, org, project, id, note string, now time.Time) (WorkRun, error) {
	if _, err := s.pool.Exec(ctx, `UPDATE work_runs SET status='stopped', note=$4, lease_until=NULL, finished_at=$5
WHERE org_id=$1::uuid AND project_id::text=$2 AND id::text=$3 AND status IN ('queued','running')`, org, project, id, note, now); err != nil {
		return WorkRun{}, err
	}
	return s.GetWorkRun(ctx, org, project, id)
}

// SweepWorkRuns ends or puts back runs a restart left running past their
// lease. A run whose turn already applied a change is not run again, since
// a second pass would write it twice (a respond run's register rows): it
// ends failed with stoppedNote, and what it wrote stays with its Undo. Any
// other is put back once; a run already put back is failed with failNote.
// It returns the runs it ended, so their orgs' streams can be woken.
func (s *Store) SweepWorkRuns(ctx context.Context, now time.Time, failNote, stoppedNote string) (requeued int, failed []WorkRun, err error) {
	ended := func(sql string, args ...any) error {
		rows, err := s.pool.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanWorkRun(rows)
			if err != nil {
				return err
			}
			failed = append(failed, r)
		}
		return rows.Err()
	}
	if err := ended(`UPDATE work_runs w SET status='failed', note=$2, lease_until=NULL, finished_at=$1
WHERE w.status='running' AND w.lease_until < $1 AND w.turn_id IS NOT NULL
 AND EXISTS (SELECT 1 FROM project_changes c WHERE c.org_id=w.org_id AND c.turn_id=w.turn_id)
RETURNING `+workRunColumns, now, stoppedNote); err != nil {
		return 0, failed, err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE work_runs SET status='queued', lease_until=NULL WHERE status='running' AND lease_until < $1 AND attempts < 2`, now)
	if err != nil {
		return 0, failed, err
	}
	err = ended(`UPDATE work_runs SET status='failed', note=$2, lease_until=NULL, finished_at=$1
WHERE status='running' AND lease_until < $1 RETURNING `+workRunColumns, now, failNote)
	return int(tag.RowsAffected()), failed, err
}

// EndWorkRuns fails every run still queued or running, with the note: at a
// start with background work off nothing will ever run them, and a run
// left live shows "working" on its screen and holds its subject (409).
// It returns the runs it ended.
func (s *Store) EndWorkRuns(ctx context.Context, now time.Time, note string) ([]WorkRun, error) {
	rows, err := s.pool.Query(ctx, `UPDATE work_runs SET status='failed', note=$2, lease_until=NULL, finished_at=$1
WHERE status IN ('queued','running') RETURNING `+workRunColumns, now, note)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkRun
	for rows.Next() {
		r, err := scanWorkRun(rows)
		if err != nil {
			return out, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Month is the first day of t's month, in UTC: the key spend is kept by.
func Month(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// AddModelSpend adds one call's tokens and estimated cost to the org's
// month for that model.
func (s *Store) AddModelSpend(ctx context.Context, org, model string, at time.Time, u WorkUsage, micros int64) error {
	if model == "" {
		model = "unknown"
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO org_model_spend(org_id,month,model,in_tokens,out_tokens,cache_read_tokens,cache_write_tokens,cost_micros)
VALUES($1::uuid,$2::date,$3,$4,$5,$6,$7,$8)
ON CONFLICT (org_id,month,model) DO UPDATE SET in_tokens=org_model_spend.in_tokens+EXCLUDED.in_tokens,
 out_tokens=org_model_spend.out_tokens+EXCLUDED.out_tokens, cache_read_tokens=org_model_spend.cache_read_tokens+EXCLUDED.cache_read_tokens,
 cache_write_tokens=org_model_spend.cache_write_tokens+EXCLUDED.cache_write_tokens, cost_micros=org_model_spend.cost_micros+EXCLUDED.cost_micros`,
		org, Month(at), model, u.In, u.Out, u.CacheRead, u.CacheWrite, micros)
	return err
}

// MonthSpend is the org's estimated spend on background model work in the
// month of at, in micro-dollars.
func (s *Store) MonthSpend(ctx context.Context, org string, at time.Time) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(cost_micros),0)::bigint FROM org_model_spend WHERE org_id::text=$1 AND month=$2::date`, org, Month(at)).Scan(&n)
	return n, err
}

// MaxWorkNotes bounds the org's standing notes.
const MaxWorkNotes = 4000

// WorkNotes is the org's standing notes for work runs; "" when none.
func (s *Store) WorkNotes(ctx context.Context, org string) (string, error) {
	var notes string
	err := s.pool.QueryRow(ctx, `SELECT notes FROM org_work_notes WHERE org_id::text=$1`, org).Scan(&notes)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return notes, err
}

// SetWorkNotes replaces the org's standing notes.
func (s *Store) SetWorkNotes(ctx context.Context, org, user, notes string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO org_work_notes(org_id,notes,updated_by,updated_at) VALUES($1::uuid,$2,$3::uuid,now())
ON CONFLICT (org_id) DO UPDATE SET notes=EXCLUDED.notes, updated_by=EXCLUDED.updated_by, updated_at=now()`, org, notes, user)
	return err
}

// AutoWorkBy is the member who switched triggered work on for a project,
// or "" when it is off.
func (s *Store) AutoWorkBy(ctx context.Context, org, project string) (string, error) {
	var by string
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(auto_work_by::text,'') FROM projects WHERE org_id::text=$1 AND id::text=$2`, org, project).Scan(&by)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return by, err
}

// SetAutoWork switches triggered work on for a project, acting as user,
// or off when user is "".
func (s *Store) SetAutoWork(ctx context.Context, org, project, user string) error {
	var by *string
	if user != "" {
		by = &user
	}
	tag, err := s.pool.Exec(ctx, `UPDATE projects SET auto_work_by=$3::uuid WHERE org_id::text=$1 AND id::text=$2`, org, project, by)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetWorkModel records the owner's pick of the work model; "" puts it
// back to the server's default. The caller has checked the pick.
func (s *Store) SetWorkModel(ctx context.Context, org, model string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE orgs SET work_model=NULLIF($2,'') WHERE id::text=$1`, org, model)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// waitingRow scans a work run with one more column, the waiting count.
type waitingRow struct {
	pgx.Row
	waiting *int
}

func (w waitingRow) Scan(dest ...any) error { return w.Row.Scan(append(dest, w.waiting)...) }

// ScopeSystems are the building systems of the project's included work,
// each once, in id order.
func (s *Store) ScopeSystems(ctx context.Context, org, project string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT system_id FROM work_items WHERE org_id::text=$1 AND project_id::text=$2
 AND inclusion='included' AND retired_at IS NULL AND NOT is_group AND system_id IS NOT NULL ORDER BY system_id`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// WorkSubject is what a run's subject names, read from the project's own
// records: a title for the run's chat thread and, for an RFP, the
// package's discipline.
type WorkSubject struct {
	Title, Discipline, ReportKind string
	// From, Subject and Body are a message's, for a respond run, and
	// Status is filed or held.
	From, Subject, Body, Status string
}

// ReadWorkSubject finds what a subject names in the org's project: field
// is report, message, document or item. ErrNotFound for anything else.
func (s *Store) ReadWorkSubject(ctx context.Context, org, project, field, id string) (WorkSubject, error) {
	if !validUUID(id) {
		return WorkSubject{}, ErrNotFound
	}
	var w WorkSubject
	var err error
	switch field {
	case "report":
		err = s.pool.QueryRow(ctx, `SELECT r.title, COALESCE(p.discipline_id,''), r.kind FROM reports r
 LEFT JOIN packages p ON p.org_id=r.org_id AND p.id=r.package_id
 WHERE r.org_id::text=$1 AND r.project_id::text=$2 AND r.id::text=$3`, org, project, id).Scan(&w.Title, &w.Discipline, &w.ReportKind)
	case "message":
		err = s.pool.QueryRow(ctx, `SELECT subject, sender, subject, body, status
 FROM mail_messages WHERE org_id::text=$1 AND project_id::text=$2 AND id::text=$3`, org, project, id).Scan(&w.Title, &w.From, &w.Subject, &w.Body, &w.Status)
	case "document":
		err = s.pool.QueryRow(ctx, `SELECT filename FROM documents WHERE org_id::text=$1 AND project_id::text=$2 AND id::text=$3`, org, project, id).Scan(&w.Title)
	case "item":
		err = s.pool.QueryRow(ctx, `SELECT title FROM project_delivery_items WHERE org_id::text=$1 AND project_id::text=$2 AND id::text=$3`, org, project, id).Scan(&w.Title)
	default:
		return WorkSubject{}, ErrNotFound
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkSubject{}, ErrNotFound
	}
	return w, err
}

// DocumentProject is the project a document of the org belongs to; "" when
// the document is gone.
func (s *Store) DocumentProject(ctx context.Context, org, document string) (string, error) {
	if !validUUID(org) || !validUUID(document) {
		return "", nil
	}
	var project string
	err := s.pool.QueryRow(ctx, `SELECT project_id::text FROM documents WHERE org_id=$1::uuid AND id=$2::uuid`, org, document).Scan(&project)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return project, err
}

// ProfileSettled finds the project a document belongs to and reports
// whether its Profile update has finished: no label or evidence job of the
// project's documents is still queued or leased. A document that is gone
// answers "" and false.
func (s *Store) ProfileSettled(ctx context.Context, org, document string) (project string, settled bool, err error) {
	if !validUUID(org) || !validUUID(document) {
		return "", false, nil
	}
	err = s.pool.QueryRow(ctx, `SELECT d.project_id::text, NOT EXISTS (SELECT 1 FROM jobs j
  WHERE j.org_id=d.org_id AND j.document_id = ANY(ARRAY(SELECT id FROM documents WHERE org_id=d.org_id AND project_id=d.project_id))
  AND j.kind IN ('label','evidence') AND j.status IN ('queued','leased'))
 FROM documents d WHERE d.org_id=$1::uuid AND d.id=$2::uuid`, org, document).Scan(&project, &settled)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return project, settled, err
}

// ReportsToTailor lists the project's RFP and RFT drafts a finished Profile
// update may tailor (docs/plans/2026-12-08-work-runs.md, section 8): never
// issued, not on a package whose tender is released, and with no tailoring
// run queued, running or finished since the project's newest document
// came in. A run that failed, was stopped or was refused does not count,
// so the next update tries again.
func (s *Store) ReportsToTailor(ctx context.Context, org, project string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.id::text FROM reports r
 JOIN report_versions v ON v.org_id=r.org_id AND v.id=r.current_draft_version_id
 WHERE r.org_id=$1::uuid AND r.project_id::text=$2 AND r.kind IN ('rfp','rft') AND v.status='draft'
  AND NOT EXISTS (SELECT 1 FROM report_versions i WHERE i.org_id=r.org_id AND i.report_id=r.id AND i.status='issued')
  AND NOT EXISTS (SELECT 1 FROM package_tenders t WHERE t.org_id=r.org_id AND t.package_id=r.package_id AND t.released_at IS NOT NULL)
  AND NOT EXISTS (SELECT 1 FROM work_runs w WHERE w.org_id=r.org_id AND w.project_id=r.project_id AND w.kind='rfp_tailor'
   AND w.subject->>'report'=r.id::text AND w.status IN ('queued','running','done','skipped')
   AND w.created_at >= COALESCE((SELECT max(d.created_at) FROM documents d WHERE d.org_id=r.org_id AND d.project_id=r.project_id), '-infinity'::timestamptz))
 ORDER BY r.created_at, r.id`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
