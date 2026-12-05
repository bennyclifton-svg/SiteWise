-- Comments on documents, the record (docs/plans/2026-12-05-document-comments.md,
-- section 6). A comment, a drawn shape and a kept summary are rows of one
-- table: the original file is never changed. A general comment has no page.
-- Nothing here calls Jev or the model.
CREATE TABLE document_marks (
 org_id uuid NOT NULL,
 id uuid NOT NULL,
 project_id uuid NOT NULL,
 document_id uuid NOT NULL,
 -- Null: a general comment on the whole document. The stored page count is
 -- not trusted, so a page past the file's last is refused at Send, not here.
 page integer CHECK (page BETWEEN 1 AND 5000),
 kind text NOT NULL CHECK (kind IN ('comment','box','cloud','line','pen')),
 -- In page points as displayed, origin top left (PDF.js's viewport at
 -- scale 1); {} for a comment with no place. Go checks the shape per kind.
 shape jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(shape)='object' AND octet_length(shape::text) <= 65536),
 body text NOT NULL DEFAULT '' CHECK (length(body) <= 4000),
 colour text NOT NULL DEFAULT 'red' CHECK (colour IN ('red','blue')),
 -- Per document, 1.. in the order made, for marks with words; never reused
 -- (document_mark_numbers keeps the highest given).
 number integer CHECK (number > 0),
 report_at timestamptz,
 sent_message_id uuid,
 sent_at timestamptz,
 closed_at timestamptz,
 closed_by uuid,
 created_by uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
 PRIMARY KEY (org_id, id),
 UNIQUE (org_id, document_id, number),
 FOREIGN KEY (org_id, project_id, document_id) REFERENCES documents(org_id, project_id, id) ON DELETE CASCADE,
 -- A sent message is never deleted except with its project or org, so this
 -- cascade only runs when the mark is going anyway.
 FOREIGN KEY (org_id, sent_message_id) REFERENCES mail_messages(org_id, id) ON DELETE CASCADE,
 CHECK ((sent_message_id IS NULL) = (sent_at IS NULL)),
 CHECK (kind <> 'comment' OR length(btrim(body)) > 0),
 CHECK (page IS NOT NULL OR (kind = 'comment' AND shape = '{}'::jsonb)),
 CHECK (closed_by IS NULL OR closed_at IS NOT NULL)
);
CREATE INDEX document_marks_document ON document_marks (org_id, project_id, document_id);

-- The highest number given per document. No capture trigger on purpose:
-- Undo puts back a mark, never the counter, so a number is never reused
-- (as delivery_numbers, 086). Go raises it under the project lock.
CREATE TABLE document_mark_numbers (
 org_id uuid NOT NULL,
 project_id uuid NOT NULL,
 document_id uuid NOT NULL,
 last integer NOT NULL CHECK (last > 0),
 PRIMARY KEY (org_id, document_id),
 FOREIGN KEY (org_id, project_id, document_id) REFERENCES documents(org_id, project_id, id) ON DELETE CASCADE
);

-- A sent mark is frozen: only the report flag, the close (Slice 7) and the
-- row's own bookkeeping move. It goes only with its document, its project
-- or its org (copied from protect_item_message, 098).
CREATE FUNCTION protect_document_mark() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE movable text[] := ARRAY['report_at','closed_at','closed_by','updated_at','version'];
BEGIN
 IF TG_OP='DELETE' THEN
  IF OLD.sent_message_id IS NULL THEN RETURN OLD; END IF;
  IF NOT EXISTS(SELECT 1 FROM documents WHERE org_id=OLD.org_id AND id=OLD.document_id) THEN RETURN OLD; END IF;
  IF NOT EXISTS(SELECT 1 FROM projects WHERE org_id=OLD.org_id AND id=OLD.project_id) THEN RETURN OLD; END IF;
  IF current_setting('sitewise.deleting_project', true)='1' THEN RETURN OLD; END IF;
  RAISE EXCEPTION 'a sent comment is never deleted' USING ERRCODE='23514';
 END IF;
 IF OLD.sent_message_id IS NOT NULL AND (to_jsonb(OLD) - movable) IS DISTINCT FROM (to_jsonb(NEW) - movable) THEN
  RAISE EXCEPTION 'a sent comment is never edited' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER protect_document_mark BEFORE UPDATE OR DELETE ON document_marks
 FOR EACH ROW EXECUTE FUNCTION protect_document_mark();

-- Every mark write from the screen or chat has one Undo, in the documents
-- area.
CREATE TRIGGER capture_change AFTER INSERT OR UPDATE OR DELETE ON document_marks
 FOR EACH ROW EXECUTE FUNCTION capture_change('version', 'updated_at');

-- The change log's areas: every one allowed before (077), and documents.
ALTER TABLE project_changes DROP CONSTRAINT project_changes_area_check;
ALTER TABLE project_changes ADD CONSTRAINT project_changes_area_check
 CHECK (area IN ('cost_plan','profile','procurement','delivery','reports','variations','claims','mail','documents'));
