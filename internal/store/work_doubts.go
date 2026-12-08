package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The second reader (docs/plans/2026-12-08-work-runs.md, section 6) reads
// back what a run drafted and stores a doubt beside a drafted mark. A
// doubt changes no value. It is written under the change that last wrote
// the row, so the run's Undo still puts the row back whole.

// DraftedValue is one value a run's turn left marked drafted.
type DraftedValue struct {
	// Item is a register item's id; Report, Version and Key name an RFP
	// setting instead.
	Item, Label          string
	Report, Version, Key string
	Field, Value, Source string
	ChangeID             string
}

// MaxDoubt bounds one doubt's words.
const MaxDoubt = 200

// DraftedInTurn lists the drafted marks still standing on the register
// items a turn's changes wrote, with the change that last wrote each. The
// owner mark is left out: it holds no value a source could support.
func (s *Store) DraftedInTurn(ctx context.Context, org, project, turn string) ([]DraftedValue, error) {
	rows, err := s.pool.Query(ctx, `WITH touched AS (
 SELECT DISTINCT ON (COALESCE(r.new,r.old)->>'id') COALESCE(r.new,r.old)->>'id' AS item_id, c.id::text AS change_id
 FROM project_changes c JOIN project_change_rows r ON r.org_id=c.org_id AND r.change_id=c.id
 WHERE c.org_id::text=$1 AND c.project_id::text=$2 AND c.turn_id::text=$3 AND c.undone_at IS NULL AND r.tbl='project_delivery_items'
 ORDER BY COALESCE(r.new,r.old)->>'id', r.n DESC)
SELECT i.id::text, CASE WHEN i.number IS NULL THEN i.kind ELSE upper(i.kind)||'-'||i.number END || ': ' || i.title,
 d.key, d.value, COALESCE(i.details->>d.key, to_jsonb(i)->>d.key, ''), t.change_id
FROM touched t JOIN project_delivery_items i ON i.org_id::text=$1 AND i.project_id::text=$2 AND i.id::text=t.item_id
 CROSS JOIN LATERAL jsonb_each_text(CASE WHEN jsonb_typeof(i.details->'drafted')='object' THEN i.details->'drafted' ELSE '{}'::jsonb END) d
WHERE d.key <> 'owner'
ORDER BY i.id, d.key`, org, project, turn)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DraftedValue
	for rows.Next() {
		var v DraftedValue
		if err := rows.Scan(&v.Item, &v.Label, &v.Field, &v.Source, &v.Value, &v.ChangeID); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AddedInTurn reports whether a turn's own changes, not undone, added the
// register item: a run may draft over what it wrote itself in that turn.
func (s *Store) AddedInTurn(ctx context.Context, org, project, turn, item string) (bool, error) {
	if turn == "" || item == "" {
		return false, nil
	}
	var added bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM project_changes c JOIN project_change_rows r ON r.org_id=c.org_id AND r.change_id=c.id
 WHERE c.org_id::text=$1 AND c.project_id::text=$2 AND c.turn_id::text=$3 AND c.undone_at IS NULL
  AND r.tbl='project_delivery_items' AND r.old IS NULL AND r.new->>'id'=$4)`, org, project, turn, item).Scan(&added)
	return added, err
}

// RFPDraftedInRun lists the RFP settings a run drafted that still carry its
// mark: basis {"drafted": {"source", "run"}} on the report's draft, each
// with the change that last wrote it, so a doubt is laid under that change
// (MarkRFPDoubts). A report whose settings carry no such key lists nothing.
func (s *Store) RFPDraftedInRun(ctx context.Context, org, project, run string) ([]DraftedValue, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.id::text, r.title, v.id::text, st.key, COALESCE(st.basis->'drafted'->>'source',''), st.value::text,
 COALESCE((SELECT c.id::text FROM project_change_rows cr JOIN project_changes c ON c.org_id=cr.org_id AND c.id=cr.change_id
  WHERE cr.org_id=st.org_id AND cr.tbl='report_settings' AND c.undone_at IS NULL
   AND cr.new->>'report_version_id'=v.id::text AND cr.new->>'key'=st.key
  ORDER BY c.n DESC, cr.n DESC LIMIT 1),'')
FROM reports r JOIN report_versions v ON v.org_id=r.org_id AND v.id=r.current_draft_version_id
 JOIN report_settings st ON st.org_id=v.org_id AND st.report_version_id=v.id
WHERE r.org_id::text=$1 AND r.project_id::text=$2 AND jsonb_typeof(st.basis->'drafted')='object' AND st.basis->'drafted'->>'run'=$3
ORDER BY r.id, st.key`, org, project, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DraftedValue
	for rows.Next() {
		var v DraftedValue
		var raw string
		if err := rows.Scan(&v.Report, &v.Label, &v.Version, &v.Key, &v.Source, &raw, &v.ChangeID); err != nil {
			return nil, err
		}
		v.Field, v.Value = v.Key, settingText(raw)
		out = append(out, v)
	}
	return out, rows.Err()
}

// settingText is a setting's value as words: a JSON string unquoted, any
// other value as its JSON.
func settingText(raw string) string {
	var s string
	if json.Unmarshal([]byte(raw), &s) == nil {
		return s
	}
	return raw
}

// SetItemDoubts stores the second reader's doubts beside a register item's
// drafted marks (details.doubts, field to reason), under change so Undo
// still puts the item back. A field no longer drafted takes no doubt; an
// empty map clears them.
func (s *Store) SetItemDoubts(ctx context.Context, org, project, item, change string, doubts map[string]string) error {
	clean := map[string]string{}
	for k, v := range doubts {
		if v = strings.TrimSpace(v); v != "" {
			clean[k] = clipRunes(v, MaxDoubt)
		}
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	marked, err := s.changeContext(ctx, org, change)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(marked)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Only fields still marked drafted keep a doubt.
	_, err = tx.Exec(ctx, `UPDATE project_delivery_items i SET details =
 CASE WHEN kept = '{}'::jsonb THEN i.details - 'doubts' ELSE jsonb_set(i.details, '{doubts}', kept) END
FROM (SELECT id, COALESCE((SELECT jsonb_object_agg(k, v) FROM jsonb_each($4::jsonb) e(k, v)
  WHERE jsonb_typeof(p.details->'drafted')='object' AND p.details->'drafted' ? k), '{}'::jsonb) AS kept
  FROM project_delivery_items p WHERE p.org_id::text=$1 AND p.project_id::text=$2 AND p.id::text=$3) k
WHERE i.org_id::text=$1 AND i.project_id::text=$2 AND i.id=k.id
 AND i.details->'doubts' IS DISTINCT FROM CASE WHEN kept = '{}'::jsonb THEN NULL ELSE kept END`, org, project, item, raw)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// changeContext marks a context's writes as part of an existing change,
// with the change's own actor, via, turn and area, so the capture adds
// rows to it. A change that does not exist leaves the context unmarked.
func (s *Store) changeContext(ctx context.Context, org, change string) (context.Context, error) {
	if change == "" {
		return ctx, nil
	}
	var c Change
	err := s.pool.QueryRow(ctx, `SELECT id::text, org_id::text, project_id::text, actor::text, via, COALESCE(turn_id::text,''), area
FROM project_changes WHERE org_id::text=$1 AND id::text=$2`, org, change).Scan(&c.ID, &c.OrgID, &c.ProjectID, &c.Actor, &c.Via, &c.TurnID, &c.Area)
	if errors.Is(err, pgx.ErrNoRows) {
		return ctx, nil
	}
	if err != nil {
		return nil, err
	}
	return WithChange(ctx, c), nil
}
