-- Work runs (owner, 8 December 2026; docs/plans/2026-12-08-work-runs.md,
-- section 2). A run is one piece of background model work on a project,
-- asked for by a member or started by a trigger the project's switch
-- allows. It acts as its actor and writes only through operations, so what
-- it changes is in the change log with Undo. One subject has one live run.
CREATE TABLE work_runs (
 org_id uuid NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
 id uuid NOT NULL,
 project_id uuid NOT NULL,
 kind text NOT NULL CHECK (kind IN ('rfp_tailor','respond','cost_tailor','program_tailor','review')),
 subject jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(subject)='object' AND length(subject::text) <= 4000),
 subject_key text NOT NULL CHECK (length(subject_key) BETWEEN 1 AND 120),
 trigger text NOT NULL DEFAULT 'asked' CHECK (trigger IN ('asked','mail','profile')),
 actor_id uuid,
 title text NOT NULL DEFAULT '' CHECK (length(title) <= 200),
 status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','done','failed','stopped','skipped','refused')),
 note text NOT NULL DEFAULT '' CHECK (length(note) <= 1000),
 conversation_id uuid,
 turn_id uuid,
 model text NOT NULL DEFAULT '',
 rounds int NOT NULL DEFAULT 0,
 in_tokens bigint NOT NULL DEFAULT 0,
 out_tokens bigint NOT NULL DEFAULT 0,
 cache_read_tokens bigint NOT NULL DEFAULT 0,
 cache_write_tokens bigint NOT NULL DEFAULT 0,
 cost_micros bigint NOT NULL DEFAULT 0,
 attempts int NOT NULL DEFAULT 0,
 lease_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 started_at timestamptz,
 finished_at timestamptz,
 PRIMARY KEY (org_id,id),
 FOREIGN KEY (org_id,project_id) REFERENCES projects(org_id,id) ON DELETE CASCADE,
 FOREIGN KEY (org_id,actor_id) REFERENCES users(org_id,id) ON DELETE SET NULL (actor_id),
 FOREIGN KEY (org_id,conversation_id) REFERENCES chat_conversations(org_id,id) ON DELETE SET NULL (conversation_id)
);
CREATE UNIQUE INDEX work_runs_one_live ON work_runs(org_id,project_id,subject_key) WHERE status IN ('queued','running');
CREATE INDEX work_runs_recent ON work_runs(org_id,project_id,created_at DESC);
CREATE INDEX work_runs_waiting ON work_runs(status,created_at) WHERE status IN ('queued','running');

-- What the org's background model work cost each month, by model, as
-- estimated from the provider's token counts and SiteWise's price table.
-- Chat is not counted here; the cap reads this table only.
CREATE TABLE org_model_spend (
 org_id uuid NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
 month date NOT NULL CHECK (extract(day FROM month) = 1),
 model text NOT NULL CHECK (length(model) BETWEEN 1 AND 120),
 in_tokens bigint NOT NULL DEFAULT 0,
 out_tokens bigint NOT NULL DEFAULT 0,
 cache_read_tokens bigint NOT NULL DEFAULT 0,
 cache_write_tokens bigint NOT NULL DEFAULT 0,
 cost_micros bigint NOT NULL DEFAULT 0,
 PRIMARY KEY (org_id,month,model)
);

-- The third model pick beside chat and tender reading.
ALTER TABLE orgs
 ADD COLUMN work_model text CHECK (work_model IS NULL OR length(work_model) BETWEEN 3 AND 120);

-- The org's standing notes for work runs: the PM's own words, read after
-- the playbook. They instruct the run; nothing from a document does.
CREATE TABLE org_work_notes (
 org_id uuid PRIMARY KEY REFERENCES orgs(id) ON DELETE CASCADE,
 notes text NOT NULL DEFAULT '' CHECK (length(notes) <= 4000),
 updated_by uuid,
 updated_at timestamptz NOT NULL DEFAULT now()
);

-- The member who switched triggered work on for a project; null is off.
-- Triggered runs act as this member.
ALTER TABLE projects
 ADD COLUMN auto_work_by uuid,
 ADD CONSTRAINT projects_auto_work_by FOREIGN KEY (org_id,auto_work_by) REFERENCES users(org_id,id) ON DELETE SET NULL (auto_work_by);
