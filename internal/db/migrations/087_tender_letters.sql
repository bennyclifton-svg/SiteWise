-- Tender management, slice 5: close out
-- (docs/plans/2026-11-26-tender-management.md, sections 3.3 items 7 and 10,
-- 3.5 and 7).
--
-- Each clarification and close-out letter is an ordinary sent message
-- (mail_messages, with the firm and the package); this table says which
-- tender letter it was, so the sheet, the tender record and chat can say
-- "Clarification sent to Acme, TR-012", and so no firm is sent its
-- close-out letter twice. A filed or sent message is never edited or
-- deleted, and neither is its row here: there is no capture_change trigger,
-- so Undo of an award leaves every letter sent under it recorded.
CREATE TABLE tender_letters (
 org_id uuid NOT NULL,
 project_id uuid NOT NULL,
 package_id uuid NOT NULL,
 firm_id uuid NOT NULL,
 message_id uuid NOT NULL,
 kind text NOT NULL CHECK (kind IN ('clarification','award','unsuccessful')),
 -- The award a close-out letter went under; null for a clarification.
 award_id uuid,
 sent_at timestamptz NOT NULL,
 sent_by uuid NOT NULL,
 PRIMARY KEY (org_id, message_id),
 FOREIGN KEY (org_id, project_id) REFERENCES projects(org_id, id) ON DELETE CASCADE,
 FOREIGN KEY (org_id, project_id, package_id) REFERENCES packages(org_id, project_id, id) ON DELETE CASCADE,
 FOREIGN KEY (org_id, firm_id) REFERENCES firms(org_id, id) ON DELETE CASCADE,
 FOREIGN KEY (org_id, message_id) REFERENCES mail_messages(org_id, id) ON DELETE CASCADE,
 FOREIGN KEY (org_id, project_id, award_id) REFERENCES awards(org_id, project_id, id) ON DELETE CASCADE,
 FOREIGN KEY (org_id, sent_by) REFERENCES users(org_id, id) DEFERRABLE INITIALLY DEFERRED,
 CHECK ((kind = 'clarification') = (award_id IS NULL))
);
-- One close-out letter per firm per package, ever; one award letter per
-- package, ever. A second press, or a second award after an Undo, cannot
-- send either again.
CREATE UNIQUE INDEX tender_letters_one_per_firm ON tender_letters (org_id, package_id, firm_id) WHERE kind <> 'clarification';
CREATE UNIQUE INDEX tender_letters_one_award ON tender_letters (org_id, package_id) WHERE kind = 'award';
CREATE INDEX tender_letters_project ON tender_letters (org_id, project_id, package_id);

-- When a link was first opened, for the tender record. Links opened before
-- this column keep only their last opening.
ALTER TABLE guest_grants ADD COLUMN first_opened_at timestamptz;
