-- Register numbers are never reused (tender plan, slice 4 review).
--
-- A numbered register row (RFI-007, EOT-4, TQ-3) took the next number
-- after the highest row of its kind. Undo of an add deletes the row, so the
-- next row took the same number again: two different queries could both
-- have been TQ-1 in what people had already read. This table keeps the
-- highest number ever given per project and kind. It carries no
-- capture_change trigger on purpose: Undo puts back the row, never the
-- counter. Go raises it under the project lock.
CREATE TABLE delivery_numbers (
 org_id uuid NOT NULL,
 project_id uuid NOT NULL,
 kind text NOT NULL,
 last integer NOT NULL CHECK (last > 0),
 PRIMARY KEY (org_id, project_id, kind),
 FOREIGN KEY (org_id, project_id) REFERENCES projects(org_id, id) ON DELETE CASCADE
);
-- Start each run at the highest number it holds now, retired rows included.
INSERT INTO delivery_numbers (org_id, project_id, kind, last)
SELECT org_id, project_id, kind, max(number) FROM project_delivery_items WHERE number IS NOT NULL GROUP BY org_id, project_id, kind;
