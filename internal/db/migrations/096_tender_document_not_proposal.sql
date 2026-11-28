-- A document the PM lists on a tender, or names as its tender document,
-- is not a proposal: an RFT's own words ("tender submission", "response
-- form", "fee schedule") cue the proposal reader, which opens a submission
-- no one placed. SetTender marks such a submission not_proposal in the
-- tender's own change, so Undo puts it back. Only that status move is
-- captured on submissions: a read's or an award's writes keep their own
-- history, as an RFP's report row does (084).
CREATE OR REPLACE FUNCTION capture_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 mark text := current_setting('sitewise.change', true);
 c jsonb; o jsonb; n jsonb; r jsonb; ignore text[] := '{}';
BEGIN
 IF mark IS NULL OR mark = '' THEN RETURN NULL; END IF;
 c := mark::jsonb;
 FOR i IN 0..TG_NARGS-1 LOOP ignore := ignore || TG_ARGV[i]; END LOOP;
 IF TG_OP <> 'INSERT' THEN o := to_jsonb(OLD); END IF;
 IF TG_OP <> 'DELETE' THEN n := to_jsonb(NEW); END IF;
 IF TG_OP = 'UPDATE' AND (o - ignore) = (n - ignore) THEN RETURN NULL; END IF;
 r := COALESCE(n, o);
 IF TG_TABLE_NAME = 'reports' AND r->>'kind' <> 'addendum' THEN RETURN NULL; END IF;
 IF TG_TABLE_NAME = 'submissions' AND (TG_OP <> 'UPDATE' OR (o->>'status') = (n->>'status')
    OR 'not_proposal' NOT IN (o->>'status', n->>'status')) THEN RETURN NULL; END IF;
 IF r->>'org_id' <> c->>'org' OR (r ? 'project_id' AND r->>'project_id' <> c->>'project') THEN
  RAISE EXCEPTION 'change crosses its project' USING ERRCODE='23514';
 END IF;
 INSERT INTO project_changes(org_id,project_id,id,actor,via,turn_id,area)
 VALUES ((c->>'org')::uuid,(c->>'project')::uuid,(c->>'id')::uuid,(c->>'actor')::uuid,
  c->>'via',NULLIF(c->>'turn','')::uuid,c->>'area')
 ON CONFLICT (org_id,id) DO NOTHING;
 INSERT INTO project_change_rows(org_id,change_id,tbl,op,old,new)
 VALUES ((c->>'org')::uuid,(c->>'id')::uuid,TG_TABLE_NAME,TG_OP,o,n);
 RETURN NULL;
END $$;
CREATE TRIGGER capture_change AFTER INSERT OR UPDATE OR DELETE ON submissions
 FOR EACH ROW EXECUTE FUNCTION capture_change('version','updated_at');
