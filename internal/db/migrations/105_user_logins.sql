-- Sign in with Google or Microsoft (owner, 6 December 2026;
-- docs/plans/2026-12-06-sign-in-with-google-microsoft.md). One row links a
-- provider's own id for a person to the SiteWise user they sign in as. A
-- provider id is one person, so it names one user; a user has at most one
-- id per provider. The email is the one the provider confirmed when linked.
CREATE TABLE user_logins (
    provider text NOT NULL CHECK (provider IN ('google', 'microsoft')),
    subject text NOT NULL CHECK (length(subject) BETWEEN 1 AND 255),
    org_id uuid NOT NULL,
    user_id uuid NOT NULL,
    email text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject),
    UNIQUE (org_id, user_id, provider),
    FOREIGN KEY (org_id, user_id) REFERENCES users (org_id, id) ON DELETE CASCADE
);
