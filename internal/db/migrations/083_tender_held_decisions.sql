-- Tender management, slice 2 review: the hold (082) reaches every figure
-- of a held tender, not only its lines and cells. A price decision (a
-- submission_decisions row whose field is price:...) and the figures kept
-- on the submission itself (its stated total, its quote review, its
-- professional indemnity limit) are refused while the package holds its
-- figures, except by the reading on arrival (sitewise.tender_reading).
CREATE FUNCTION protect_held_price_decisions() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 o uuid := COALESCE(NEW.org_id, OLD.org_id);
 pkg uuid;
BEGIN
 IF pg_trigger_depth() > 1 OR current_setting('sitewise.deleting_project', true) = '1' OR current_setting('sitewise.tender_reading', true) = 'on'
    OR COALESCE(NEW.field, OLD.field) NOT LIKE 'price:%' THEN
  IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
 END IF;
 SELECT s.package_id INTO pkg FROM submissions s WHERE s.org_id = o AND s.id = COALESCE(NEW.submission_id, OLD.submission_id);
 PERFORM refuse_held_figures(o, pkg);
 IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;

CREATE TRIGGER held_figures BEFORE INSERT OR UPDATE OR DELETE ON submission_decisions
 FOR EACH ROW EXECUTE FUNCTION protect_held_price_decisions();

CREATE FUNCTION protect_held_submission_columns() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF pg_trigger_depth() > 1 OR current_setting('sitewise.tender_reading', true) = 'on' THEN
  RETURN NEW;
 END IF;
 PERFORM refuse_held_figures(OLD.org_id, OLD.package_id);
 RETURN NEW;
END $$;

-- Only a change to one of the three figures fires it: every other edit of
-- a held submission (its firm, its status, a withdrawal) goes as before.
CREATE TRIGGER held_figures BEFORE UPDATE OF stated_total_cents, quote_review, pi_limit_cents ON submissions
 FOR EACH ROW WHEN (OLD.stated_total_cents IS DISTINCT FROM NEW.stated_total_cents
  OR OLD.quote_review IS DISTINCT FROM NEW.quote_review
  OR OLD.pi_limit_cents IS DISTINCT FROM NEW.pi_limit_cents)
 EXECUTE FUNCTION protect_held_submission_columns();
