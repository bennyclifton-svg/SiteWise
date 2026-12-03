-- SiteWise's own administration (docs/plans/2026-12-03-admin-page.md): the
-- operator's page over every account. Only the /admin routes read across
-- organisations, and only for an address the server names
-- (SITEWISE_ADMIN_EMAILS).

-- When a person last proved who they are (password, reset link, invite).
-- Every way in opens a session row, so one trigger covers them all.
ALTER TABLE users ADD COLUMN last_sign_in_at timestamptz;
CREATE FUNCTION note_sign_in() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE users SET last_sign_in_at = NEW.created_at WHERE org_id = NEW.org_id AND id = NEW.user_id;
 RETURN NEW;
END $$;
CREATE TRIGGER note_sign_in AFTER INSERT ON sessions
 FOR EACH ROW EXECUTE FUNCTION note_sign_in();

-- A suspended org keeps everything and nobody in it can sign in or work.
-- A plan the operator sets without payment sits beside Stripe's plan, so a
-- webhook never clears it, and it ends on its own date.
ALTER TABLE orgs
 ADD COLUMN suspended_at timestamptz,
 ADD COLUMN plan_override text NOT NULL DEFAULT '' CHECK (plan_override IN ('', 'free', 'starter', 'team')),
 ADD COLUMN plan_override_until timestamptz,
 ADD CONSTRAINT orgs_plan_override_dated CHECK (plan_override = '' OR plan_override_until IS NOT NULL);

-- Every admin action: who, when, on whom, and why. org_id carries no foreign
-- key so the history outlives the account it is about.
CREATE TABLE admin_actions (
 id uuid PRIMARY KEY,
 at timestamptz NOT NULL DEFAULT now(),
 admin_email text NOT NULL CHECK (length(admin_email) BETWEEN 3 AND 320),
 org_id uuid NOT NULL,
 user_email text NOT NULL DEFAULT '' CHECK (length(user_email) <= 320),
 action text NOT NULL CHECK (length(action) BETWEEN 1 AND 60),
 detail text NOT NULL DEFAULT '' CHECK (length(detail) <= 500),
 reason text NOT NULL DEFAULT '' CHECK (length(reason) <= 500)
);
CREATE INDEX admin_actions_org ON admin_actions (org_id, at DESC);

CREATE FUNCTION protect_admin_action() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'the admin history is never edited or deleted' USING ERRCODE='23514';
END $$;
CREATE TRIGGER protect_admin_action BEFORE UPDATE OR DELETE ON admin_actions
 FOR EACH ROW EXECUTE FUNCTION protect_admin_action();
