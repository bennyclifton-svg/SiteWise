-- Correspondence between parties, the remaining slices, step A
-- (docs/plans/2026-12-02-correspondence-remaining-slices.md).
--
-- Any item takes responses. A response is a message on the item: who wrote
-- it, to whom, the words, and for a formal one the result it decides. It is
-- its own table because mail_messages admits only a webhook receipt or a
-- numbered transmittal (mail_sent_shape), and a response typed in SiteWise
-- is neither. The standing result stays on the item (details.result), where
-- the totals already read it; this table is the record of each response.
CREATE TABLE item_messages (
 org_id uuid NOT NULL,
 id uuid NOT NULL,
 project_id uuid NOT NULL,
 item_id uuid NOT NULL,
 -- The organisation that wrote it: the host's own, or (step D) a party's.
 -- No key: a party's organisation and user are not the host's rows, and
 -- the name is kept as written.
 author_org_id uuid NOT NULL,
 author_user_id uuid,
 author_name text NOT NULL CHECK (length(author_name) BETWEEN 1 AND 320),
 -- Set when the host records another party's reply as it came back: who
 -- said it. Blank when the author wrote it themselves.
 recorded_for text NOT NULL DEFAULT '' CHECK (length(recorded_for) <= 200),
 body text NOT NULL CHECK (length(body) <= 20000),
 -- Formal: from the item's responder, carrying a result.
 formal boolean NOT NULL DEFAULT false,
 result jsonb CHECK (result IS NULL OR jsonb_typeof(result)='object'),
 to_addrs text[] NOT NULL DEFAULT '{}' CHECK (cardinality(to_addrs) <= 20),
 cc_addrs text[] NOT NULL DEFAULT '{}' CHECK (cardinality(cc_addrs) <= 20),
 document_ids uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(document_ids) <= 20),
 created_at timestamptz NOT NULL DEFAULT now(),
 -- A later formal response supersedes this one; the latest stands.
 superseded_by uuid,
 PRIMARY KEY (org_id, id),
 FOREIGN KEY (org_id, project_id, item_id) REFERENCES project_delivery_items(org_id, project_id, id) ON DELETE CASCADE,
 CHECK (formal = (result IS NOT NULL)),
 CHECK (length(trim(body)) > 0 OR formal)
);
CREATE INDEX item_messages_item ON item_messages (org_id, project_id, item_id, created_at);

-- A message is frozen: only superseded_by moves, once. It goes only with
-- its item (Undo of the add, or the project's deletion).
CREATE FUNCTION protect_item_message() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN
  IF NOT EXISTS(SELECT 1 FROM project_delivery_items WHERE org_id=OLD.org_id AND id=OLD.item_id) THEN RETURN OLD; END IF;
  IF current_setting('sitewise.deleting_project', true)='1' THEN RETURN OLD; END IF;
  RAISE EXCEPTION 'a response is never deleted' USING ERRCODE='23514';
 END IF;
 IF (to_jsonb(OLD) - 'superseded_by') IS DISTINCT FROM (to_jsonb(NEW) - 'superseded_by') OR OLD.superseded_by IS NOT NULL THEN
  RAISE EXCEPTION 'a response is never edited' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER protect_item_message BEFORE UPDATE OR DELETE ON item_messages
 FOR EACH ROW EXECUTE FUNCTION protect_item_message();

-- An instruction and a variation claim are register kinds, numbered in
-- their own runs (INS-1, VC-1). A variation claim holds what was claimed;
-- the Cost Plan's variation (which needs an award) is made from it by the
-- PM's press and is then the record of the money. Every kind allowed
-- before stays (085).
ALTER TABLE project_delivery_items DROP CONSTRAINT project_delivery_items_kind_check,
 ADD CONSTRAINT project_delivery_items_kind_check CHECK (kind IN ('activity','milestone','action','risk','issue','decision','approval','rfi','notice','condition','delay_notice','eot_claim','letter','tender_query','instruction','variation_claim'));
ALTER TABLE project_delivery_items DROP CONSTRAINT delivery_numbered,
 ADD CONSTRAINT delivery_numbered CHECK ((number IS NOT NULL) = (kind IN ('rfi','delay_notice','eot_claim','letter','tender_query','instruction','variation_claim')));

-- The approval limit, an optional project term: an approved amount above
-- it waits for the principal's approval. Null is no limit.
ALTER TABLE delivery_settings ADD COLUMN approval_limit_cents bigint CHECK (approval_limit_cents >= 0);
