-- Tender management, slice 1: Release and the sheet
-- (docs/plans/2026-11-26-tender-management.md, sections 4 and 5.2).
--
-- A package's tender: when it was released to its firms, when it closes
-- (null: no closing, nothing is late) and whether a late tender is taken.
-- The plan put these on packages; packages carries no capture trigger, so
-- the PM's closing and late switch could not be undone there. They live in
-- their own row, captured like package_invitations, one per package.
-- Statuses (Draft, Issued, Out to tender, Closed, Awarded) are computed at
-- read from this row, the RFT's issue and the award; none is stored.
CREATE TABLE package_tenders (
 org_id uuid NOT NULL,
 project_id uuid NOT NULL,
 package_id uuid NOT NULL,
 closes_at timestamptz,
 released_at timestamptz,
 accept_late boolean NOT NULL DEFAULT true,
 version bigint NOT NULL DEFAULT 1,
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (org_id, package_id),
 FOREIGN KEY (org_id, project_id, package_id) REFERENCES packages(org_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX package_tenders_project ON package_tenders (org_id, project_id);
CREATE TRIGGER capture_change AFTER INSERT OR UPDATE OR DELETE ON package_tenders
 FOR EACH ROW EXECUTE FUNCTION capture_change('version','updated_at');

-- A firm that declined to tender, with its reason. Declined firms get
-- nothing further. package_invitations is already captured (063), so Undo
-- puts a decline back.
ALTER TABLE package_invitations
 ADD COLUMN declined_at timestamptz,
 ADD COLUMN declined_reason text NOT NULL DEFAULT '' CHECK (length(declined_reason) <= 300),
 ADD CONSTRAINT package_invitations_declined_check CHECK (declined_at IS NOT NULL OR declined_reason = '');

-- A document listed on a transmittal sheet but not attached: Release sends
-- each firm its link, and the firm downloads the documents from its page.
-- The part keeps the document's identity for who-holds-which-revision, and
-- no bytes (sha256 stays null, as for every skipped part).
ALTER TABLE mail_parts DROP CONSTRAINT IF EXISTS mail_parts_skipped_check;
ALTER TABLE mail_parts ADD CONSTRAINT mail_parts_skipped_check
 CHECK (skipped IN ('','inline_image','calendar','winmail','not_kept','listed'));
