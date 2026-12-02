-- Correspondence between parties, the remaining slices, steps D and E
-- (docs/plans/2026-12-02-correspondence-remaining-slices.md): people from
-- outside the host organisation.
--
-- Nobody from outside is ever a member of the host's organisation. A person
-- addressed on an item gets an emailed link that opens that one item,
-- read-only. To reply they sign in from a second, single-use link sent to
-- the same address; that makes (or finds) their own account and
-- organisation. What they may then read on the host's project is decided by
-- these tables alone, and only the /party routes read them.

-- Who an item is addressed to. The email is as typed, lower-cased. A row is
-- claimed (party_org_id) when the person at that address signs in.
CREATE TABLE item_addressees (
 org_id uuid NOT NULL,
 project_id uuid NOT NULL,
 item_id uuid NOT NULL,
 email text NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 320 AND position('@' IN email) > 1),
 role text NOT NULL CHECK (role IN ('raiser','responder','to','cc')),
 party_org_id uuid,
 created_by uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (org_id, item_id, email, role),
 FOREIGN KEY (org_id, project_id, item_id) REFERENCES project_delivery_items(org_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX item_addressees_party ON item_addressees (party_org_id, project_id) WHERE party_org_id IS NOT NULL;
CREATE INDEX item_addressees_email ON item_addressees (email) WHERE party_org_id IS NULL;

-- A grant: one outside organisation may read part of one project.
--  party:    only the items addressed or copied to it
--  register: every item and message, and design documents (step E)
--  project:  every item, message and document (step E)
-- created_by is the host's member who addressed or named them; a party's
-- formal response is recorded against that member, with the party as the
-- message's author.
CREATE TABLE project_grants (
 org_id uuid NOT NULL,
 project_id uuid NOT NULL,
 grantee_org_id uuid NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
 level text NOT NULL CHECK (level IN ('party','register','project')),
 created_by uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (org_id, project_id, grantee_org_id),
 FOREIGN KEY (org_id, project_id) REFERENCES projects(org_id, id) ON DELETE CASCADE,
 CHECK (grantee_org_id <> org_id)
);
CREATE INDEX project_grants_grantee ON project_grants (grantee_org_id);

-- The emailed link: one item, one address, read-only. The token is kept
-- only as its SHA-256, as a guest link's is.
CREATE TABLE party_links (
 org_id uuid NOT NULL,
 id uuid NOT NULL,
 project_id uuid NOT NULL,
 item_id uuid NOT NULL,
 email text NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 320),
 token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
 created_by uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 opens integer NOT NULL DEFAULT 0 CHECK (opens >= 0),
 last_opened_at timestamptz,
 PRIMARY KEY (org_id, id),
 FOREIGN KEY (org_id, project_id, item_id) REFERENCES project_delivery_items(org_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX party_links_item ON party_links (org_id, item_id, email);

-- The sign-in link: single use, one hour, sent only to the link's address.
CREATE TABLE party_signins (
 id uuid PRIMARY KEY,
 link_org_id uuid NOT NULL,
 link_id uuid NOT NULL,
 token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 used_at timestamptz,
 FOREIGN KEY (link_org_id, link_id) REFERENCES party_links(org_id, id) ON DELETE CASCADE
);
