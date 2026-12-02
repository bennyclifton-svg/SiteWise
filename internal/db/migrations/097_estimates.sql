-- Estimates the PM asked chat for (owner, 29 Nov 2026; docs/decisions.md,
-- 2026-11-29-chat-estimates). An estimate is the model's own figure, so each
-- record says so until the PM edits or confirms it: a cost value's origin, a
-- Program duration's origin, and the fields of an accommodation line.
ALTER TABLE cost_values DROP CONSTRAINT cost_values_origin_check;
ALTER TABLE cost_values ADD CONSTRAINT cost_values_origin_check
 CHECK (origin IN ('document','user','calculation','assumption','estimate'));

ALTER TABLE program_activities DROP CONSTRAINT program_activities_duration_origin_check;
ALTER TABLE program_activities ADD CONSTRAINT program_activities_duration_origin_check
 CHECK (duration_origin IN ('user','document','profile','library','calculation','estimate'));

-- The fields of a line whose value is an estimate. Each is also in
-- set_fields: the value is stored on the line like any other.
ALTER TABLE accommodation_lines ADD COLUMN estimated text[] NOT NULL DEFAULT '{}';
ALTER TABLE accommodation_lines ADD CONSTRAINT accommodation_lines_estimated_check
 CHECK (estimated <@ set_fields AND estimated <@ ARRAY['level', 'area']::text[]);
