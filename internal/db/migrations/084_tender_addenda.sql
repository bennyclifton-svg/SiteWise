-- Tender management, slice 3: addenda
-- (docs/plans/2026-11-26-tender-management.md, sections 4, 5.2 and 7).
-- The plan numbered this 082; 080 to 083 went to slices 1 and 2.
--
-- An addendum is a report of its own kind on the package, as a payment
-- schedule is (073): drafted with up to three parts (answers, documents, a
-- new closing), numbered per package on issue, and frozen by the issue.
-- Every kind 073 allowed stays (migrations may run out of number order).
ALTER TABLE reports DROP CONSTRAINT reports_kind_check;
ALTER TABLE reports ADD CONSTRAINT reports_kind_check CHECK (kind IN ('pmp','rfp','rft','monthly','payment_schedule','addendum'));

-- addendum_no is null while it is a draft and set once, by the issue.
-- closes_at_after is the closing it moves the tender to, or null.
-- addendum_parts holds the draft's answers and documents, and on issue the
-- firms it went to and the closing it replaced. All three are an
-- addendum's alone.
ALTER TABLE reports
 ADD COLUMN addendum_no integer CHECK (addendum_no IS NULL OR addendum_no > 0),
 ADD COLUMN closes_at_after timestamptz,
 ADD COLUMN addendum_parts jsonb CHECK (addendum_parts IS NULL OR jsonb_typeof(addendum_parts) = 'object'),
 ADD CONSTRAINT reports_addendum_check CHECK (kind = 'addendum' OR (addendum_no IS NULL AND closes_at_after IS NULL AND addendum_parts IS NULL)),
 ADD CONSTRAINT reports_addendum_has_parts CHECK (kind <> 'addendum' OR addendum_parts IS NOT NULL);
-- Numbered per package: two issues at once cannot both be Addendum 2.
CREATE UNIQUE INDEX reports_addendum_no ON reports (org_id, package_id, addendum_no) WHERE kind = 'addendum' AND addendum_no IS NOT NULL;
-- One draft per package at a time.
CREATE UNIQUE INDEX reports_one_addendum_draft ON reports (org_id, package_id) WHERE kind = 'addendum' AND addendum_no IS NULL;

-- A draft addendum is captured for Undo, so chat's draft has Undo. Only an
-- addendum's report row is captured: every other report keeps its own
-- history (report_edits), and an RFP refresh writes no change rows.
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
CREATE TRIGGER capture_change AFTER INSERT OR UPDATE OR DELETE ON reports
 FOR EACH ROW EXECUTE FUNCTION capture_change('version','updated_at');

-- Frozen means frozen: an issued addendum is never changed or deleted, by a
-- screen, by chat or by Undo. The issue itself sets addendum_no on a draft,
-- which this lets through. A delete cascading from the project (a nested
-- trigger) is let through, as 073's freeze does.
CREATE FUNCTION protect_issued_addendum() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.kind = 'addendum' AND OLD.addendum_no IS NOT NULL
    AND pg_trigger_depth() <= 1 AND current_setting('sitewise.deleting_project', true) IS DISTINCT FROM '1' THEN
  RAISE EXCEPTION 'an issued addendum is frozen' USING ERRCODE = '23514';
 END IF;
 IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER addendum_issued BEFORE UPDATE OR DELETE ON reports
 FOR EACH ROW EXECUTE FUNCTION protect_issued_addendum();

-- Which addenda a lodged tender acknowledges: Go's cited-number rule over
-- the tender's text ('rule'), the PM's tick or untick ('pm'), or later a
-- Jev pick the PM accepted ('jev', not built: no answer key yet).
-- acknowledged false is the PM's untick, kept so a re-read's rule never
-- puts back what the PM took off. Captured, so the PM's tick has Undo.
CREATE TABLE tender_acknowledgements (
 org_id uuid NOT NULL,
 project_id uuid NOT NULL,
 submission_id uuid NOT NULL,
 report_id uuid NOT NULL,
 acknowledged boolean NOT NULL DEFAULT true,
 source text NOT NULL CHECK (source IN ('rule','pm','jev')),
 at timestamptz NOT NULL DEFAULT now(),
 decided_by uuid,
 PRIMARY KEY (org_id, submission_id, report_id),
 FOREIGN KEY (org_id, project_id) REFERENCES projects(org_id, id) ON DELETE CASCADE,
 FOREIGN KEY (org_id, project_id, submission_id) REFERENCES submissions(org_id, project_id, id) ON DELETE CASCADE,
 FOREIGN KEY (org_id, project_id, report_id) REFERENCES reports(org_id, project_id, id) ON DELETE CASCADE,
 FOREIGN KEY (org_id, decided_by) REFERENCES users(org_id, id) DEFERRABLE INITIALLY DEFERRED,
 CHECK ((source = 'rule') = (decided_by IS NULL)),
 CHECK (acknowledged OR source = 'pm')
);
CREATE INDEX tender_acknowledgements_project ON tender_acknowledgements (org_id, project_id);
CREATE INDEX tender_acknowledgements_report ON tender_acknowledgements (org_id, project_id, report_id);
CREATE TRIGGER capture_change AFTER INSERT OR UPDATE OR DELETE ON tender_acknowledgements
 FOR EACH ROW EXECUTE FUNCTION capture_change();
