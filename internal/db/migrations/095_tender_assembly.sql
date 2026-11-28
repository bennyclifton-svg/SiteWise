-- Tender assembly (docs/plans/2026-11-29-tender-assembly.md, section 3).
--
-- The tender page assembles the tender: the documents the firms download
-- (the transmittal), the tender document itself when it is the PM's own
-- file, and the questions close, all on the tender row. package_tenders is
-- captured (080), so Undo covers every new column. Release freezes the list
-- the firms may download (released_document_ids, the transmittal plus the
-- own tender document); null until Release.
ALTER TABLE package_tenders
 ADD COLUMN document_ids uuid[] NOT NULL DEFAULT '{}',
 ADD COLUMN request_document_id uuid,
 ADD COLUMN questions_close date,
 ADD COLUMN released_document_ids uuid[];
-- At most GuestMaxDocuments (store/guest.go) listed; the frozen list may
-- hold the own tender document as well.
ALTER TABLE package_tenders ADD CONSTRAINT package_tenders_documents_cap CHECK (cardinality(document_ids) <= 200);
ALTER TABLE package_tenders ADD CONSTRAINT package_tenders_released_documents_cap CHECK (released_document_ids IS NULL OR cardinality(released_document_ids) <= 201);

-- Backfill, one statement each. No sitewise.change mark is set here, so
-- capture_change records none of it.

-- 1. A tender row for every live package with an RFP or RFT; a combined
-- member's tender is its group's, so members get none.
INSERT INTO package_tenders (org_id, project_id, package_id, updated_at)
SELECT p.org_id, p.project_id, p.id, now() FROM packages p
WHERE p.retired_at IS NULL AND p.group_id IS NULL
  AND EXISTS (SELECT 1 FROM reports r WHERE r.org_id = p.org_id AND r.project_id = p.project_id AND r.package_id = p.id AND r.kind IN ('rfp','rft'))
ON CONFLICT (org_id, package_id) DO NOTHING;

-- The package's RFP or RFT is chosen as store.tenderStates chooses it: the
-- one with an issue first, then the first created. Its newest draft and
-- its newest issue are the sources below.
CREATE TEMP TABLE tender_sources AS
SELECT t.org_id, t.package_id, rep.id AS report_id,
 (SELECT v.id FROM report_versions v WHERE v.org_id = rep.org_id AND v.report_id = rep.id AND v.status = 'draft' ORDER BY v.number DESC LIMIT 1) AS draft_id,
 (SELECT v.id FROM report_versions v WHERE v.org_id = rep.org_id AND v.report_id = rep.id AND v.status = 'issued' ORDER BY v.number DESC LIMIT 1) AS issued_id
FROM package_tenders t
JOIN LATERAL (
 SELECT r.org_id, r.id FROM reports r
 WHERE r.org_id = t.org_id AND r.package_id = t.package_id AND r.kind IN ('rfp','rft')
 ORDER BY EXISTS (SELECT 1 FROM report_versions v WHERE v.org_id = r.org_id AND v.report_id = r.id AND v.status = 'issued') DESC, r.created_at, r.id
 LIMIT 1
) rep ON true;

-- 2. The list: the newest draft's transmittal setting, else (no setting,
-- or one that names no document) the newest issue's printed transmittal;
-- only where the row's list is empty. The setting is the app's
-- json.Marshal([]reports.BriefValue), whose elements carry "ID" (no JSON
-- tags); "id" is read too. A longer list than the cap keeps its first 200.
UPDATE package_tenders t SET document_ids = src.ids[1:200]
FROM (
 SELECT k.org_id, k.package_id, COALESCE(
  (SELECT NULLIF(ARRAY(SELECT DISTINCT COALESCE(e->>'ID', e->>'id')::uuid FROM jsonb_array_elements(rs.value) e
     WHERE jsonb_typeof(e) = 'object' AND COALESCE(e->>'ID', e->>'id') ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'), '{}')
   FROM report_settings rs WHERE rs.org_id = k.org_id AND rs.report_version_id = k.draft_id AND rs.key = 'transmittal' AND jsonb_typeof(rs.value) = 'array'),
  (SELECT ARRAY(SELECT DISTINCT x::uuid FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(b.ids) = 'array' THEN b.ids ELSE '[]'::jsonb END) x
     WHERE x ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$')
   FROM (SELECT jsonb_path_query_first(v.sections, '$[*].blocks[*] ? (@.id == "rfp:project:information").basis.document_ids') AS ids
         FROM report_versions v WHERE v.org_id = k.org_id AND v.id = k.issued_id) b)
 ) AS ids
 FROM tender_sources k
) src
WHERE t.org_id = src.org_id AND t.package_id = src.package_id AND cardinality(t.document_ids) = 0
  AND src.ids IS NOT NULL AND cardinality(src.ids) > 0;

-- 3. The questions close the PM set: on the newest draft, else on the
-- newest issue (an issued RFT has no draft until it is refreshed).
UPDATE package_tenders t SET questions_close = src.day::date
FROM (
 SELECT k.org_id, k.package_id, c.day
 FROM tender_sources k
 JOIN LATERAL (
  SELECT rs.value #>> '{}' AS day FROM report_settings rs
  WHERE rs.org_id = k.org_id AND rs.report_version_id IN (k.draft_id, k.issued_id) AND rs.key = 'field:questions_close'
    AND jsonb_typeof(rs.value) = 'string' AND (rs.value #>> '{}') ~ '^\d{4}-\d{2}-\d{2}$'
  ORDER BY rs.report_version_id = k.draft_id DESC LIMIT 1
 ) c ON true
) src
WHERE t.org_id = src.org_id AND t.package_id = src.package_id AND t.questions_close IS NULL;

-- 4. The proposed closing Release would have pre-filled: the newest draft's
-- (else the newest issue's) closes date at 5:00 pm Sydney, only where no
-- closing is named, the tender is not released, and the date is still to
-- come (Release refuses a closing in the past).
UPDATE package_tenders t SET closes_at = src.at, closes_set = true
FROM (
 SELECT k.org_id, k.package_id, ((c.day || ' 17:00')::timestamp AT TIME ZONE 'Australia/Sydney') AS at
 FROM tender_sources k
 JOIN LATERAL (
  SELECT rs.value #>> '{}' AS day FROM report_settings rs
  WHERE rs.org_id = k.org_id AND rs.report_version_id IN (k.draft_id, k.issued_id) AND rs.key = 'field:closes'
    AND jsonb_typeof(rs.value) = 'string' AND (rs.value #>> '{}') ~ '^\d{4}-\d{2}-\d{2}$'
  ORDER BY rs.report_version_id = k.draft_id DESC LIMIT 1
 ) c ON true
) src
WHERE t.org_id = src.org_id AND t.package_id = src.package_id
  AND t.closes_at IS NULL AND t.released_at IS NULL AND NOT t.closes_set AND src.at > now();

-- 5. What a released tender's firms download: after 095 a released link
-- admits only this list (and issued addenda), so it is every document a
-- link could reach before: the union of the transmittals of the package's
-- RFP and RFT issues at or before Release. With no such issue it stays
-- NULL (nothing was downloadable).
UPDATE package_tenders t SET released_document_ids = src.ids[1:201]
FROM (
 SELECT t2.org_id, t2.package_id, NULLIF(ARRAY(
  SELECT DISTINCT x::uuid
  FROM reports r JOIN report_versions v ON v.org_id = r.org_id AND v.report_id = r.id AND v.status = 'issued' AND v.issued_at <= t2.released_at
  CROSS JOIN LATERAL jsonb_array_elements_text(COALESCE(
   (SELECT CASE WHEN jsonb_typeof(b) = 'array' THEN b END FROM jsonb_path_query_first(v.sections, '$[*].blocks[*] ? (@.id == "rfp:project:information").basis.document_ids') b),
   '[]'::jsonb)) x
  WHERE r.org_id = t2.org_id AND r.package_id = t2.package_id AND r.kind IN ('rfp','rft')
    AND x ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'), '{}') AS ids
 FROM package_tenders t2
 WHERE t2.released_at IS NOT NULL AND t2.released_document_ids IS NULL
) src
WHERE t.org_id = src.org_id AND t.package_id = src.package_id AND src.ids IS NOT NULL;

DROP TABLE tender_sources;
