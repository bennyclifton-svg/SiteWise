-- Tailored RFPs (docs/plans/2026-12-08-work-runs.md, section 7). Chat and
-- work runs write an RFP's settings, each recorded as drafted in its basis,
-- and each change has one Undo: the change log captures report_settings.
-- A screen write is not marked, so it is not captured, as before. The
-- version and the time may move without counting; the value, the basis
-- (the drafted mark) and who set it are what Undo puts back.
CREATE TRIGGER capture_change AFTER INSERT OR UPDATE OR DELETE ON report_settings
 FOR EACH ROW EXECUTE FUNCTION capture_change('version', 'updated_at');
