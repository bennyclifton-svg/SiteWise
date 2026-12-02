-- A lodged item is never deleted
-- (docs/plans/2026-12-02-correspondence-remaining-slices.md, section 5).
--
-- Undo of an add deletes the register row, and its responses and addressees
-- go with it. Once an item has gone to another party (it has an emailed
-- link) or come from one (its raiser is a claimed address), that party holds
-- a record of it, so the row stays: Undo is refused, as an edit to its words
-- is. Only the project's own deletion removes it, and a project another
-- organisation holds a record on is not deleted at all.
CREATE FUNCTION protect_lodged_item() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF current_setting('sitewise.deleting_project', true)='1' THEN RETURN OLD; END IF;
 IF NOT EXISTS(SELECT 1 FROM orgs WHERE id=OLD.org_id) THEN RETURN OLD; END IF;
 IF EXISTS(SELECT 1 FROM party_links WHERE org_id=OLD.org_id AND item_id=OLD.id)
  OR EXISTS(SELECT 1 FROM item_addressees WHERE org_id=OLD.org_id AND item_id=OLD.id AND party_org_id IS NOT NULL) THEN
  RAISE EXCEPTION 'an item another party holds a record of is never deleted' USING ERRCODE='23514';
 END IF;
 RETURN OLD;
END $$;
CREATE TRIGGER protect_lodged_item BEFORE DELETE ON project_delivery_items
 FOR EACH ROW EXECUTE FUNCTION protect_lodged_item();
