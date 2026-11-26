-- Tender period: whether the PM has named the closing (a date, or none) on
-- a package before Release, so the sheet can tell a closing cleared on
-- purpose from a tender row made only for the late switch. Captured with
-- the row (080), so Undo puts it back. Release always names the closing.
ALTER TABLE package_tenders ADD COLUMN closes_set boolean NOT NULL DEFAULT false;
UPDATE package_tenders SET closes_set = true WHERE closes_at IS NOT NULL OR released_at IS NOT NULL;
