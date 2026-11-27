-- Tender management, slice 4: queries
-- (docs/plans/2026-11-26-tender-management.md, sections 3.4, 4, 5.2 and 7).
-- The plan numbered this 083; 080 to 084 went to slices 1 to 3.
--
-- A tenderer's question is a register kind, numbered in its own run
-- (TQ-1) across the project, on the package it was asked about
-- (package_id, the existing column). Its details hold the firm, how it
-- came (the firm's link page, or typed by the PM), whether it is private
-- with the reason, and the addendum that answered it. It uses statuses
-- already allowed (open, answered, withdrawn). Every kind allowed before
-- stays (066, 068, 079).
ALTER TABLE project_delivery_items DROP CONSTRAINT project_delivery_items_kind_check,
 ADD CONSTRAINT project_delivery_items_kind_check CHECK (kind IN ('activity','milestone','action','risk','issue','decision','approval','rfi','notice','condition','delay_notice','eot_claim','letter','tender_query'));
ALTER TABLE project_delivery_items DROP CONSTRAINT delivery_numbered,
 ADD CONSTRAINT delivery_numbered CHECK ((number IS NOT NULL) = (kind IN ('rfi','delay_notice','eot_claim','letter','tender_query')));
-- A query is always about one package, and only these three statuses.
ALTER TABLE project_delivery_items
 ADD CONSTRAINT delivery_tender_query CHECK (kind <> 'tender_query' OR (package_id IS NOT NULL AND status IN ('open','answered','withdrawn')));
-- The Tender sheet and a firm's link page read one package's queries.
CREATE INDEX delivery_tender_query_idx ON project_delivery_items (org_id, project_id, package_id) WHERE kind = 'tender_query';
