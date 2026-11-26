-- Tender management, slice 2: receive and close
-- (docs/plans/2026-11-26-tender-management.md, sections 3.3 items 3 to 5,
-- 4 and 5.2).
--
-- A tender lodged through a firm's link keeps the moment it was lodged by
-- the server's clock (lodged_at) and the closing in force at that moment
-- (closes_at_receipt, null when the released package had no closing).
-- Late is lodged_at at or after closes_at_receipt, worked out at read, so
-- an extension or a shortened closing afterwards changes neither. A PM's
-- own drop keeps both null: its lodgement time is not known, and it is
-- never judged late. Nothing is backfilled: no tender has been lodged by
-- link in a released tender before this.
ALTER TABLE submissions
 ADD COLUMN lodged_at timestamptz,
 ADD COLUMN closes_at_receipt timestamptz,
 ADD CONSTRAINT submissions_closes_at_receipt_check CHECK (closes_at_receipt IS NULL OR lodged_at IS NOT NULL);

-- tender_figures_held is the closing a package's figures are held until at
-- the instant at, or null when nothing is held: the package (or the group
-- it was combined into) was released with a closing still to come (owner,
-- D7). No closing, not released, or past closing: nothing is held. The Go
-- check (store.heldUntil) asks the same function, so the two never differ.
CREATE FUNCTION tender_figures_held(o uuid, pkg uuid, at timestamptz) RETURNS timestamptz LANGUAGE sql STABLE AS $$
 SELECT t.closes_at FROM packages k
 JOIN package_tenders t ON t.org_id = k.org_id AND t.package_id = COALESCE(k.group_id, k.id)
 WHERE k.org_id = o AND k.id = pkg AND t.released_at IS NOT NULL AND t.closes_at > at
$$;

-- Held means held: while a package's figures are held no screen, chat or
-- Undo changes a tender's figure rows (its lines, cells, alignment, adds
-- and subs, an award). The reading that runs on arrival is let through:
-- it sets sitewise.tender_reading for its own transaction only
-- (store.markReading). A delete cascading from a parent (a nested trigger)
-- or from deleting the project is let through, as 073's freeze does. The
-- error carries the closing as Unix seconds in DETAIL, so Go words it.
CREATE FUNCTION refuse_held_figures(o uuid, pkg uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
 held timestamptz;
BEGIN
 IF pkg IS NULL THEN RETURN; END IF;
 held := tender_figures_held(o, pkg, now());
 IF held IS NOT NULL THEN
  RAISE EXCEPTION 'figures are held until closing' USING ERRCODE = 'SWH01', DETAIL = floor(extract(epoch FROM held))::bigint::text;
 END IF;
END $$;

CREATE FUNCTION protect_held_submission_figures() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 o uuid := COALESCE(NEW.org_id, OLD.org_id);
 pkg uuid;
BEGIN
 IF pg_trigger_depth() > 1 OR current_setting('sitewise.deleting_project', true) = '1' OR current_setting('sitewise.tender_reading', true) = 'on' THEN
  IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
 END IF;
 SELECT s.package_id INTO pkg FROM submissions s WHERE s.org_id = o AND s.id = COALESCE(NEW.submission_id, OLD.submission_id);
 PERFORM refuse_held_figures(o, pkg);
 IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;

CREATE FUNCTION protect_held_package_figures() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 o uuid := COALESCE(NEW.org_id, OLD.org_id);
BEGIN
 IF pg_trigger_depth() > 1 OR current_setting('sitewise.deleting_project', true) = '1' OR current_setting('sitewise.tender_reading', true) = 'on' THEN
  IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
 END IF;
 PERFORM refuse_held_figures(o, COALESCE(NEW.package_id, OLD.package_id));
 IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;

CREATE TRIGGER held_figures BEFORE INSERT OR UPDATE OR DELETE ON submission_prices
 FOR EACH ROW EXECUTE FUNCTION protect_held_submission_figures();
CREATE TRIGGER held_figures BEFORE INSERT OR UPDATE OR DELETE ON tender_lines
 FOR EACH ROW EXECUTE FUNCTION protect_held_submission_figures();
CREATE TRIGGER held_figures BEFORE INSERT OR UPDATE OR DELETE ON tender_adjustment_amounts
 FOR EACH ROW EXECUTE FUNCTION protect_held_submission_figures();
CREATE TRIGGER held_figures BEFORE INSERT OR UPDATE OR DELETE ON comparison_alignment
 FOR EACH ROW EXECUTE FUNCTION protect_held_submission_figures();
CREATE TRIGGER held_figures BEFORE INSERT OR UPDATE OR DELETE ON awards
 FOR EACH ROW EXECUTE FUNCTION protect_held_submission_figures();
CREATE TRIGGER held_figures BEFORE INSERT OR UPDATE OR DELETE ON tender_adjustments
 FOR EACH ROW EXECUTE FUNCTION protect_held_package_figures();
