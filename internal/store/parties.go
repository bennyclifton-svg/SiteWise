package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/delivery"
	"sitewise/internal/knowledge"
)

// People from outside the host organisation
// (docs/plans/2026-12-02-correspondence-remaining-slices.md, steps D and E).
//
// Nobody from outside is a member of the host's organisation. What an
// outside organisation may read on a host's project is decided here, from
// project_grants and item_addressees, and nowhere else: every function
// below that reads for a party takes the host organisation and the project
// from the grant row, never from the caller. Only the /party routes call
// them. Nothing here calls Jev or the model.

// Grant levels.
const (
	LevelParty    = "party"
	LevelRegister = "register"
	LevelProject  = "project"
)

// PartyLinkLife is how long an emailed item link opens its item, and
// PartySigninLife how long a sign-in link can be used, once.
const (
	PartyLinkLife   = 90 * 24 * time.Hour
	PartySigninLife = time.Hour
)

var (
	// ErrPartyGone is the one answer for a link or sign-in token that is
	// wrong, used or expired.
	ErrPartyGone = errors.New("link expired or withdrawn")
	// ErrPartySignIn: the address already has an account that has not
	// confirmed it, so the link cannot sign it in.
	ErrPartySignIn = errors.New("sign in to your account")
	// ErrProjectHasParties refuses deleting a project other organisations
	// hold a record on.
	ErrProjectHasParties = errors.New("project has outside parties")
	// ErrLodged refuses an edit to the words of an item that has gone to,
	// or come from, another party.
	ErrLodged = errors.New("lodged item is frozen")
)

// Addressee is one address an item is addressed to (delivery.Addressee).
type Addressee = delivery.Addressee

// Addressing is who an item goes to, as the host sets it.
type Addressing struct {
	To        []string `json:"to"`
	Cc        []string `json:"cc"`
	Responder string   `json:"responder"`
}

// SetAddressees replaces who an item is addressed to (to, cc and the one
// responder; the raiser is kept). It returns the outside addresses, for
// the caller to link and notify. An address whose owner already has a
// confirmed SiteWise account is claimed at once, and that organisation is
// granted the items addressed to it.
func (s *Store) SetAddressees(ctx context.Context, org, project, item, actor string, in Addressing) ([]string, error) {
	to, err := cleanAddresses(in.To)
	if err != nil {
		return nil, err
	}
	cc, err := cleanAddresses(in.Cc)
	if err != nil {
		return nil, err
	}
	var responder []string
	if strings.TrimSpace(in.Responder) != "" {
		if responder, err = cleanAddresses([]string{in.Responder}); err != nil {
			return nil, err
		}
	}
	if len(to)+len(cc) > delivery.MaxRecipients {
		return nil, fmt.Errorf("%w: an item goes to at most %d addresses", ErrInvalidDelivery, delivery.MaxRecipients)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return nil, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return nil, err
	}
	var kind string
	err = tx.QueryRow(ctx, `SELECT kind FROM project_delivery_items WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND retired_at IS NULL`, org, project, item).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !respondable(kind) {
		return nil, fmt.Errorf("%w: this kind of record is not addressed to anyone", ErrInvalidDelivery)
	}
	// A party that has signed in keeps its place on the item: its record
	// is its own to keep, so the host cannot take the item away from it.
	if _, err := tx.Exec(ctx, `DELETE FROM item_addressees WHERE org_id=$1::uuid AND item_id=$2::uuid AND role<>'raiser' AND party_org_id IS NULL`, org, item); err != nil {
		return nil, err
	}
	var outside []string
	add := func(role string, emails []string) error {
		for _, email := range emails {
			if _, err := tx.Exec(ctx, `INSERT INTO item_addressees(org_id,project_id,item_id,email,role,created_by) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6::uuid) ON CONFLICT DO NOTHING`, org, project, item, email, role, actor); err != nil {
				return err
			}
			member, err := hostMember(ctx, tx, org, email)
			if err != nil {
				return err
			}
			if !member && !slices.Contains(outside, email) {
				outside = append(outside, email)
			}
		}
		return nil
	}
	for role, emails := range map[string][]string{"to": to, "cc": cc, "responder": responder} {
		if err := add(role, emails); err != nil {
			return nil, err
		}
	}
	for _, email := range outside {
		if err := claimKnown(ctx, tx, org, project, email, actor); err != nil {
			return nil, err
		}
	}
	return outside, s.finishDeliveryWrite(ctx, tx, org, project)
}

// hostMember reports an address that belongs to a user of the host
// organisation: someone inside, who needs no link.
func hostMember(ctx context.Context, tx pgx.Tx, org, email string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE org_id=$1::uuid AND lower(email)=$2)`, org, email).Scan(&ok)
	return ok, err
}

// claimKnown claims an outside address for the organisation that already
// proved it owns it: one that signed in from a link on this host's
// projects, or a confirmed account elsewhere. It then makes sure that
// organisation holds a grant on this project. An address nobody has proved
// stays unclaimed until its owner signs in from the emailed link.
func claimKnown(ctx context.Context, tx pgx.Tx, org, project, email, actor string) error {
	var party string
	err := tx.QueryRow(ctx, `SELECT u.org_id::text FROM users u WHERE lower(u.email)=$2 AND u.email_verified AND u.org_id<>$1::uuid
 ORDER BY (u.password_hash IS NOT NULL) DESC, u.id LIMIT 1`, org, email).Scan(&party)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return claimFor(ctx, tx, party, email, org, project, actor)
}

// claimFor marks an address's rows on one project as the party's, and
// grants the party that project at the party level unless it already holds
// a grant.
func claimFor(ctx context.Context, tx pgx.Tx, party, email, org, project, actor string) error {
	if _, err := tx.Exec(ctx, `UPDATE item_addressees SET party_org_id=$1::uuid WHERE org_id=$2::uuid AND project_id=$3::uuid AND email=$4 AND party_org_id IS NULL`, party, org, project, email); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO project_grants(org_id,project_id,grantee_org_id,level,created_by) VALUES($1::uuid,$2::uuid,$3::uuid,'party',$4::uuid) ON CONFLICT DO NOTHING`, org, project, party, actor)
	return err
}

// itemAddressees reads who each item of the project is addressed to.
func itemAddressees(ctx context.Context, tx pgx.Tx, org, project string) (map[string][]Addressee, error) {
	rows, err := tx.Query(ctx, `SELECT a.item_id::text, a.email, a.role, a.party_org_id IS NOT NULL,
 NOT EXISTS(SELECT 1 FROM users u WHERE u.org_id=a.org_id AND lower(u.email)=a.email),
 COALESCE((SELECT to_char(max(l.last_opened_at) AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"') FROM party_links l WHERE l.org_id=a.org_id AND l.item_id=a.item_id AND l.email=a.email),'')
 FROM item_addressees a WHERE a.org_id=$1::uuid AND a.project_id=$2::uuid ORDER BY a.item_id, a.role, a.email`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Addressee{}
	for rows.Next() {
		var item string
		var a Addressee
		if err := rows.Scan(&item, &a.Email, &a.Role, &a.Claimed, &a.Outside, &a.Opened); err != nil {
			return nil, err
		}
		out[item] = append(out[item], a)
	}
	return out, rows.Err()
}

// lodgedKeys are the words and figures of an item that belong to whoever
// raised it. Once the item has gone to, or come from, another party they
// are frozen: a mistake is fixed by withdrawing it and lodging another.
var lodgedKeys = []string{"direction", "raised_by", "received_on", "raised_on", "cause", "delay_from", "delay_to", "days_claimed", "body", "question", "description", "claimed_cents", "notice_id"}

// lodged reports an item another party has been sent, or raised.
func lodged(ctx context.Context, tx pgx.Tx, org, item string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM party_links WHERE org_id=$1::uuid AND item_id=$2::uuid)
 OR EXISTS(SELECT 1 FROM item_addressees WHERE org_id=$1::uuid AND item_id=$2::uuid AND role='raiser' AND party_org_id IS NOT NULL)`, org, item).Scan(&ok)
	return ok, err
}

// checkLodged refuses an edit that changes a lodged item's words, or
// removes it from the register.
func checkLodged(ctx context.Context, tx pgx.Tx, org string, before, after delivery.Content, id string, retire bool) error {
	if !respondable(before.Kind) {
		return nil
	}
	changed := retire || before.Title != after.Title
	if !changed {
		var a, b map[string]json.RawMessage
		_ = json.Unmarshal(before.Details, &a)
		_ = json.Unmarshal(after.Details, &b)
		for _, k := range lodgedKeys {
			if string(a[k]) != string(b[k]) && !(blankJSON(a[k]) && blankJSON(b[k])) {
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	is, err := lodged(ctx, tx, org, id)
	if err != nil || !is {
		return err
	}
	return fmt.Errorf("%w: %w: this item has gone to another party, so its words are frozen. Withdraw it and lodge another", ErrInvalidDelivery, ErrLodged)
}

func blankJSON(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s == "" || s == "null" || s == `""`
}

// PartyLink is an emailed link to one item for one address.
type PartyLink struct {
	ID, OrgID, ProjectID, ItemID, Email string
	ExpiresAt                           time.Time
}

// CreatePartyLink records the link mailed to an address the item is
// addressed to. The caller holds the raw token; only its hash is kept.
func (s *Store) CreatePartyLink(ctx context.Context, org, project, item, email, actor string, tokenHash []byte, now time.Time) error {
	if len(tokenHash) != 32 {
		return ErrInvalidInput
	}
	tag, err := s.pool.Exec(ctx, `INSERT INTO party_links(org_id,id,project_id,item_id,email,token_hash,created_by,expires_at)
 SELECT a.org_id,$5::uuid,a.project_id,a.item_id,a.email,$6,$7::uuid,$8 FROM item_addressees a
 WHERE a.org_id=$1::uuid AND a.project_id=$2::uuid AND a.item_id=$3::uuid AND a.email=$4 LIMIT 1`, org, project, item, email, newID(), tokenHash, actor, now.Add(PartyLinkLife))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

// PartyLinkByToken finds a live link: not expired, on an item still on the
// register and still addressed to that address.
func (s *Store) PartyLinkByToken(ctx context.Context, hash []byte, now time.Time) (PartyLink, error) {
	var l PartyLink
	if len(hash) != 32 {
		return l, ErrPartyGone
	}
	err := s.pool.QueryRow(ctx, `SELECT l.id::text, l.org_id::text, l.project_id::text, l.item_id::text, l.email, l.expires_at FROM party_links l
 JOIN project_delivery_items i ON i.org_id=l.org_id AND i.id=l.item_id AND i.retired_at IS NULL
 WHERE l.token_hash=$1 AND l.expires_at>$2
 AND EXISTS(SELECT 1 FROM item_addressees a WHERE a.org_id=l.org_id AND a.item_id=l.item_id AND a.email=l.email)`, hash, now).
		Scan(&l.ID, &l.OrgID, &l.ProjectID, &l.ItemID, &l.Email, &l.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, ErrPartyGone
	}
	return l, err
}

// TouchPartyLink records that a link was opened.
func (s *Store) TouchPartyLink(ctx context.Context, l PartyLink, now time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE party_links SET opens=opens+1, last_opened_at=$3 WHERE org_id=$1::uuid AND id=$2::uuid`, l.OrgID, l.ID, now)
	return err
}

// CreatePartySignin records a single-use sign-in token for a link's address.
func (s *Store) CreatePartySignin(ctx context.Context, l PartyLink, tokenHash []byte, now time.Time) error {
	if len(tokenHash) != 32 {
		return ErrInvalidInput
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO party_signins(id,link_org_id,link_id,token_hash,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5)`,
		newID(), l.OrgID, l.ID, tokenHash, now.Add(PartySigninLife))
	return err
}

// ConsumePartySignin spends a sign-in token. The token was mailed to the
// link's address, so it proves that address: it signs in the confirmed
// account that has it, or makes one (with its own organisation, no
// password, terms accepted now). It never signs in an account that has a
// password but has not confirmed the address: someone else may have made
// that account. It then claims every item addressed to the address and
// grants the organisation those projects.
func (s *Store) ConsumePartySignin(ctx context.Context, tokenHash []byte, terms string, now time.Time) (Session, PartyLink, error) {
	var l PartyLink
	if len(tokenHash) != 32 {
		return Session{}, l, ErrPartyGone
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, l, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `UPDATE party_signins s SET used_at=$2 FROM party_links l
 WHERE s.token_hash=$1 AND s.used_at IS NULL AND s.expires_at>$2 AND l.org_id=s.link_org_id AND l.id=s.link_id AND l.expires_at>$2
 RETURNING l.id::text, l.org_id::text, l.project_id::text, l.item_id::text, l.email, l.expires_at`, tokenHash, now).
		Scan(&l.ID, &l.OrgID, &l.ProjectID, &l.ItemID, &l.Email, &l.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, l, ErrPartyGone
	}
	if err != nil {
		return Session{}, l, err
	}
	// One account per address: two links spent at once must not make two.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('party-signin/' || $1, 0))`, l.Email); err != nil {
		return Session{}, l, err
	}
	var org, user string
	var verified, hasPassword bool
	err = tx.QueryRow(ctx, `SELECT org_id::text, id::text, email_verified, password_hash IS NOT NULL FROM users WHERE lower(email)=$1
 ORDER BY email_verified DESC, (password_hash IS NOT NULL) DESC, id LIMIT 1`, l.Email).Scan(&org, &user, &verified, &hasPassword)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		org, user = newID(), newID()
		if _, err := tx.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ($1, $2)`, org, l.Email); err != nil {
			return Session{}, l, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO users (org_id, id, email, email_verified, terms_accepted_at, terms_version) VALUES ($1, $2, $3, true, $4, $5)`, org, user, l.Email, now, terms); err != nil {
			return Session{}, l, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, 'owner')`, org, user); err != nil {
			return Session{}, l, err
		}
	case err != nil:
		return Session{}, l, err
	case !verified && hasPassword:
		return Session{}, l, ErrPartySignIn
	case !verified:
		// An account with no password and no confirmation cannot be signed
		// in any other way; the mailed token confirms it.
		if _, err := tx.Exec(ctx, `UPDATE users SET email_verified=true WHERE org_id=$1::uuid AND id=$2::uuid`, org, user); err != nil {
			return Session{}, l, err
		}
	}
	if org == l.OrgID {
		// The address is the host's own member: nothing to claim.
		return Session{}, l, ErrPartyGone
	}
	// Every project that addressed this address, on any host.
	rows, err := tx.Query(ctx, `SELECT DISTINCT org_id::text, project_id::text, (array_agg(created_by::text ORDER BY created_at))[1] FROM item_addressees
 WHERE email=$1 AND party_org_id IS NULL AND org_id<>$2::uuid GROUP BY org_id, project_id`, l.Email, org)
	if err != nil {
		return Session{}, l, err
	}
	type claim struct{ org, project, by string }
	var claims []claim
	for rows.Next() {
		var c claim
		if err := rows.Scan(&c.org, &c.project, &c.by); err != nil {
			rows.Close()
			return Session{}, l, err
		}
		claims = append(claims, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Session{}, l, err
	}
	for _, c := range claims {
		if err := claimFor(ctx, tx, org, l.Email, c.org, c.project, c.by); err != nil {
			return Session{}, l, err
		}
	}
	session := Session{ID: newID(), OrgID: org, UserID: user}
	if _, err := tx.Exec(ctx, `INSERT INTO sessions (org_id, id, user_id) VALUES ($1, $2, $3)`, org, session.ID, user); err != nil {
		return Session{}, l, err
	}
	return session, l, tx.Commit(ctx)
}

// Grant is one outside organisation's right to read part of one project.
// HostOrg and Project come from the row; Actor is the host's member a
// party's formal response is recorded against.
type Grant struct {
	HostOrg, Project, Grantee, Level, Actor string
	HostName, ProjectName                   string
}

// PartyGrant is the grantee's live grant on a project, or ErrNotFound. It
// is the one check every signed-in /party route passes.
func (s *Store) PartyGrant(ctx context.Context, grantee, project string) (Grant, error) {
	g := Grant{Grantee: grantee, Project: project}
	if !validUUID(grantee) || !validUUID(project) {
		return g, ErrNotFound
	}
	err := s.pool.QueryRow(ctx, `SELECT g.org_id::text, g.level, g.created_by::text, o.name, p.name FROM project_grants g
 JOIN projects p ON p.org_id=g.org_id AND p.id=g.project_id JOIN orgs o ON o.id=g.org_id
 WHERE g.grantee_org_id=$1::uuid AND g.project_id=$2::uuid`, grantee, project).Scan(&g.HostOrg, &g.Level, &g.Actor, &g.HostName, &g.ProjectName)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, ErrNotFound
	}
	return g, err
}

// PartyProject is one project an organisation is a party to.
type PartyProject struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	Level   string `json:"level"`
	Waiting int    `json:"waiting"`
}

// PartyProjects lists the projects the organisation holds a grant on.
func (s *Store) PartyProjects(ctx context.Context, grantee string) ([]PartyProject, error) {
	rows, err := s.pool.Query(ctx, `SELECT g.project_id::text, p.name, o.name, g.level FROM project_grants g
 JOIN projects p ON p.org_id=g.org_id AND p.id=g.project_id JOIN orgs o ON o.id=g.org_id
 WHERE g.grantee_org_id=$1::uuid ORDER BY p.name, g.project_id`, grantee)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PartyProject{}
	for rows.Next() {
		var p PartyProject
		if err := rows.Scan(&p.ID, &p.Name, &p.Host, &p.Level); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PartyItem is a register item as a party reads it: the item's own words
// and dates, the roles the viewer holds on it, and the responses the viewer
// may see. It carries nothing of the host's provenance, sources, readings,
// packages or cost records.
type PartyItem struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Number   *int            `json:"number,omitempty"`
	Label    string          `json:"label"`
	Title    string          `json:"title"`
	Status   string          `json:"status"`
	Version  int64           `json:"version"`
	Due      *string         `json:"due,omitempty"`
	DueBasis string          `json:"due_basis,omitempty"`
	LateDays *int            `json:"late_days,omitempty"`
	With     string          `json:"with"`
	Roles    []string        `json:"roles"`
	Details  json.RawMessage `json:"details"`
	// Waiting is true when the next move is the viewer's.
	Waiting      bool               `json:"waiting"`
	Messages     []delivery.Message `json:"messages"`
	LastActivity string             `json:"last_activity,omitempty"`
}

// partyDetails are the details keys a party reads: the item's words,
// dates, figures and standing result. Ids that point into the host's
// records stay behind.
var partyDetails = []string{"direction", "ref", "raised_by", "received_on", "raised_on", "cause", "delay_from", "delay_to", "days_claimed", "body", "question",
	"description", "claimed_cents", "answer", "result"}

// viewer is who is reading for a party: an organisation with a grant, or
// (from an emailed link, before sign-in) one address.
type viewer struct {
	org    string   // "" for a link
	emails []string // the addresses the viewer has proved
	level  string
}

// partyItems reads the items a viewer may see on a host's project.
func (s *Store) partyItems(ctx context.Context, hostOrg, project, hostName string, v viewer, today string) ([]PartyItem, error) {
	view := RegisterView{Today: today}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if view, err = s.readRegisterTx(ctx, tx, hostOrg, project, RegisterQuery{}, view); err != nil {
		return nil, err
	}
	// Roles by item, for this viewer only.
	rows, err := tx.Query(ctx, `SELECT item_id::text, role FROM item_addressees WHERE org_id=$1::uuid AND project_id=$2::uuid
 AND (($3<>'' AND party_org_id=NULLIF($3,'')::uuid) OR email=ANY($4::text[]))`, hostOrg, project, v.org, v.emails)
	if err != nil {
		return nil, err
	}
	roles := map[string][]string{}
	for rows.Next() {
		var item, role string
		if err := rows.Scan(&item, &role); err != nil {
			rows.Close()
			return nil, err
		}
		if !slices.Contains(roles[item], role) {
			roles[item] = append(roles[item], role)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	hostEmails, err := hostAddresses(ctx, tx, hostOrg)
	if err != nil {
		return nil, err
	}
	authors, err := messageAuthors(ctx, tx, hostOrg, project)
	if err != nil {
		return nil, err
	}
	out := []PartyItem{}
	for _, it := range view.Items {
		mine := roles[it.ID]
		if !respondable(it.Kind) || (v.level == LevelParty && len(mine) == 0) {
			continue
		}
		p := PartyItem{ID: it.ID, Kind: it.Kind, Title: it.Title, Status: it.Status, Version: it.Version, Due: it.TargetDate, DueBasis: it.DueBasis, LateDays: it.LateDays,
			Roles: mine, Messages: []delivery.Message{}, LastActivity: it.LastActivity}
		if p.Roles == nil {
			p.Roles = []string{}
		}
		if it.Number != nil {
			p.Number, p.Label = it.Number, delivery.Label(it.Kind, *it.Number)
		}
		var all, kept map[string]json.RawMessage
		_ = json.Unmarshal(it.Details, &all)
		kept = map[string]json.RawMessage{}
		for _, k := range partyDetails {
			if raw, ok := all[k]; ok {
				kept[k] = raw
			}
		}
		p.Details, _ = json.Marshal(kept)
		raiser, responder := slices.Contains(mine, "raiser"), slices.Contains(mine, "responder")
		for _, m := range it.Messages {
			if messageVisible(m, authors[m.ID], v, raiser || responder, hostEmails) {
				p.Messages = append(p.Messages, m)
			}
		}
		// Whose move it is, from the viewer's side. The host's "You" is the
		// host; the viewer's move is theirs.
		open := owed(it)
		p.Waiting = (responder && open) || (raiser && delivery.Open(it.Kind, it.Status) && !open && it.With != "" && it.With != "You" && it.With != "Principal")
		switch {
		case p.Waiting:
			p.With = "You"
		case it.With == "You":
			p.With = hostName
		default:
			p.With = it.With
		}
		out = append(out, p)
	}
	return out, tx.Commit(ctx)
}

// messageVisible is the sight rule for one response.
//
//	project:  everything.
//	register: everything except what was addressed only within the host.
//	party:    what it wrote, what was addressed or copied to it, and the
//	          formal responses on an item it raised or must answer.
func messageVisible(m delivery.Message, authorOrg string, v viewer, party bool, hostEmails map[string]bool) bool {
	switch v.level {
	case LevelProject:
		return true
	case LevelRegister:
		named := append(append([]string{}, m.To...), m.Cc...)
		if len(named) == 0 {
			return true
		}
		for _, a := range named {
			if !hostEmails[a] {
				return true
			}
		}
		return false
	}
	if v.org != "" && authorOrg == v.org {
		return true
	}
	for _, a := range append(append([]string{}, m.To...), m.Cc...) {
		if slices.Contains(v.emails, a) {
			return true
		}
	}
	return m.Formal && party
}

func hostAddresses(ctx context.Context, tx pgx.Tx, org string) (map[string]bool, error) {
	rows, err := tx.Query(ctx, `SELECT lower(email) FROM users WHERE org_id=$1::uuid`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out[e] = true
	}
	return out, rows.Err()
}

func messageAuthors(ctx context.Context, tx pgx.Tx, org, project string) (map[string]string, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, author_org_id::text FROM item_messages WHERE org_id=$1::uuid AND project_id=$2::uuid`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, author string
		if err := rows.Scan(&id, &author); err != nil {
			return nil, err
		}
		out[id] = author
	}
	return out, rows.Err()
}

// partyEmails are the addresses an organisation has proved on a host's
// project: the ones its claimed rows carry.
func (s *Store) partyEmails(ctx context.Context, g Grant) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT email FROM item_addressees WHERE org_id=$1::uuid AND project_id=$2::uuid AND party_org_id=$3::uuid`, g.HostOrg, g.Project, g.Grantee)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PartyItems are the items a granted organisation may read, waiting on it
// first.
func (s *Store) PartyItems(ctx context.Context, g Grant, today string) ([]PartyItem, error) {
	emails, err := s.partyEmails(ctx, g)
	if err != nil {
		return nil, err
	}
	items, err := s.partyItems(ctx, g.HostOrg, g.Project, g.HostName, viewer{org: g.Grantee, emails: emails, level: g.Level}, today)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(items, func(a, b PartyItem) int {
		if a.Waiting != b.Waiting {
			if a.Waiting {
				return -1
			}
			return 1
		}
		return strings.Compare(b.LastActivity, a.LastActivity)
	})
	return items, nil
}

// PartyItemOf is one item a granted organisation may read, or ErrNotFound.
func (s *Store) PartyItemOf(ctx context.Context, g Grant, item, today string) (PartyItem, error) {
	items, err := s.PartyItems(ctx, g, today)
	if err != nil {
		return PartyItem{}, err
	}
	for _, it := range items {
		if it.ID == item {
			return it, nil
		}
	}
	return PartyItem{}, ErrNotFound
}

// PartyLinkItem is the one item an emailed link opens, as its address may
// read it, with the project's and the host's names.
func (s *Store) PartyLinkItem(ctx context.Context, l PartyLink, today string) (PartyItem, string, string, error) {
	var host, project string
	if err := s.pool.QueryRow(ctx, `SELECT o.name, p.name FROM projects p JOIN orgs o ON o.id=p.org_id WHERE p.org_id=$1::uuid AND p.id=$2::uuid`, l.OrgID, l.ProjectID).Scan(&host, &project); err != nil {
		return PartyItem{}, "", "", ErrPartyGone
	}
	items, err := s.partyItems(ctx, l.OrgID, l.ProjectID, host, viewer{emails: []string{l.Email}, level: LevelParty}, today)
	if err != nil {
		return PartyItem{}, "", "", err
	}
	for _, it := range items {
		if it.ID == l.ItemID {
			return it, host, project, nil
		}
	}
	return PartyItem{}, "", "", ErrPartyGone
}

// PartyRaiseInput is an item a party lodges. Only its own words and
// figures: Go sets the direction, who raised it and the day it was
// received, which is the day it was lodged.
type PartyRaiseInput struct {
	Kind        string  `json:"kind"`
	Title       string  `json:"title"`
	Words       string  `json:"words"`
	DelayFrom   *string `json:"delay_from"`
	DelayTo     *string `json:"delay_to"`
	DaysClaimed *int    `json:"days_claimed"`
	// Claimed is a variation claim's amount in dollars, as typed.
	ClaimedCents *int64 `json:"-"`
	Ref          string `json:"ref"`
}

// partyKinds are what a signed-in party may raise (owner decision 10).
var partyKinds = []string{"rfi", delivery.KindLetter, delivery.KindDelayNotice, delivery.KindEOTClaim, delivery.KindVariationClaim}

// PartyRaise lodges an item from a party on the host's project. It is
// received today, numbered in its kind's run, and frozen: the party is its
// raiser and the host owes the response.
func (s *Store) PartyRaise(ctx context.Context, g Grant, author Author, email string, in PartyRaiseInput, today string) (delivery.Item, error) {
	if !slices.Contains(partyKinds, in.Kind) {
		return delivery.Item{}, fmt.Errorf("%w: that kind of item cannot be lodged here", ErrInvalidDelivery)
	}
	if strings.TrimSpace(email) == "" {
		return delivery.Item{}, ErrNotFound
	}
	d := map[string]any{"raised_by": author.Name, "ref": in.Ref}
	switch in.Kind {
	case "rfi":
		d["question"], d["raised_on"] = in.Words, today
	case delivery.KindLetter:
		d["body"], d["received_on"] = in.Words, today
	case delivery.KindDelayNotice:
		d["cause"], d["received_on"], d["delay_from"] = in.Words, today, in.DelayFrom
	case delivery.KindEOTClaim:
		d["cause"], d["received_on"], d["delay_from"], d["delay_to"], d["days_claimed"] = in.Words, today, in.DelayFrom, in.DelayTo, in.DaysClaimed
	case delivery.KindVariationClaim:
		d["description"], d["received_on"], d["days_claimed"], d["claimed_cents"] = in.Words, today, in.DaysClaimed, in.ClaimedCents
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return delivery.Item{}, err
	}
	content := delivery.Content{Kind: in.Kind, Title: strings.TrimSpace(in.Title), Status: "open", Details: raw}
	item, err := s.CreateDelivery(ctx, g.HostOrg, g.Project, g.Actor, DeliveryInput{Content: content})
	if err != nil {
		return item, err
	}
	// The raiser row is what lets the party see its own item and freezes
	// its words. It is written right after the item; an item with no raiser
	// row is simply one the party cannot see, so a failure here leaks nothing.
	_, err = s.pool.Exec(ctx, `INSERT INTO item_addressees(org_id,project_id,item_id,email,role,party_org_id,created_by) VALUES($1::uuid,$2::uuid,$3::uuid,$4,'raiser',$5::uuid,$6::uuid)`,
		g.HostOrg, g.Project, item.ID, strings.ToLower(email), g.Grantee, g.Actor)
	return item, err
}

// PartyRespond writes a party's response on an item it may see. A result
// is taken only from the item's responder. A reply from the raiser on a
// settled item reopens it.
func (s *Store) PartyRespond(ctx context.Context, g Grant, author Author, item string, in ItemResponse, today string) (delivery.Item, error) {
	it, err := s.PartyItemOf(ctx, g, item, today)
	if err != nil {
		return delivery.Item{}, err
	}
	formal := len(strings.TrimSpace(string(in.Result))) > 0 && strings.TrimSpace(string(in.Result)) != "null"
	if formal && !slices.Contains(it.Roles, "responder") {
		return delivery.Item{}, fmt.Errorf("%w: only the item's responder gives its result", ErrInvalidDelivery)
	}
	if len(in.DocumentIDs) > 0 || in.From != "" {
		return delivery.Item{}, fmt.Errorf("%w: a reply here carries words only", ErrInvalidDelivery)
	}
	author.Party, author.OrgID = true, g.Grantee
	out, err := s.Respond(ctx, g.HostOrg, g.Project, item, author, in)
	if err != nil {
		return out, err
	}
	if out.Status == "closed" && slices.Contains(it.Roles, "raiser") {
		status := "open"
		switch {
		case out.Kind == delivery.KindEOTClaim && delivery.EOT(out.Content).Result.Decided(),
			out.Kind == delivery.KindVariationClaim && delivery.VariationClaim(out.Content).Result.Decided():
			status = "assessed"
		case out.Kind == "rfi" && delivery.RFI(out.Content).Answer != "", out.Kind == delivery.KindLetter && delivery.Letter(out.Content).Answer != "":
			status = "answered"
		}
		return s.PatchDelivery(ctx, g.HostOrg, g.Project, item, g.Actor, DeliveryPatch{Patch: delivery.Patch{Version: out.Version, Status: &status}})
	}
	return out, nil
}

// PartyWithdraw withdraws an item its raiser lodged: how a mistake in a
// frozen item is fixed.
func (s *Store) PartyWithdraw(ctx context.Context, g Grant, item string, version int64, today string) (delivery.Item, error) {
	it, err := s.PartyItemOf(ctx, g, item, today)
	if err != nil {
		return delivery.Item{}, err
	}
	if !slices.Contains(it.Roles, "raiser") {
		return delivery.Item{}, fmt.Errorf("%w: only whoever lodged an item withdraws it", ErrInvalidDelivery)
	}
	status := "withdrawn"
	return s.PatchDelivery(ctx, g.HostOrg, g.Project, item, g.Actor, DeliveryPatch{Patch: delivery.Patch{Version: version, Status: &status}})
}

// AddMessageAddressees makes sure everyone a response names is addressed
// on the item (as "to"), so an outside address it names can be sent its
// link. It returns the outside addresses among them.
func (s *Store) AddMessageAddressees(ctx context.Context, org, project, item, actor string, emails []string) ([]string, error) {
	emails, err := cleanAddresses(emails)
	if err != nil || len(emails) == 0 {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return nil, err
	}
	var outside []string
	for _, email := range emails {
		if _, err := tx.Exec(ctx, `INSERT INTO item_addressees(org_id,project_id,item_id,email,role,created_by)
 SELECT $1::uuid,$2::uuid,$3::uuid,$4,'to',$5::uuid WHERE NOT EXISTS(SELECT 1 FROM item_addressees WHERE org_id=$1::uuid AND item_id=$3::uuid AND email=$4)`, org, project, item, email, actor); err != nil {
			return nil, err
		}
		member, err := hostMember(ctx, tx, org, email)
		if err != nil {
			return nil, err
		}
		if !member {
			outside = append(outside, email)
			if err := claimKnown(ctx, tx, org, project, email, actor); err != nil {
				return nil, err
			}
		}
	}
	return outside, tx.Commit(ctx)
}

// OrgName is an organisation's name, or "" when it is not found.
func (s *Store) OrgName(ctx context.Context, org string) string {
	var name string
	_ = s.pool.QueryRow(ctx, `SELECT name FROM orgs WHERE id=$1::uuid`, org).Scan(&name)
	return name
}

// CorrespondenceTypes are the correspondence types' words, for a party's
// page as for the host's sheet.
func (s *Store) CorrespondenceTypes() []knowledge.CorrespondenceType {
	if cat := s.workCatalog(); cat != nil {
		return cat.CorrespondenceTypes()
	}
	return nil
}

// PartyNotify is who to tell when a party acts on a project: the host's
// member who named them.
func (s *Store) PartyNotify(ctx context.Context, g Grant) (string, error) {
	var email string
	err := s.pool.QueryRow(ctx, `SELECT email FROM users WHERE org_id=$1::uuid AND id=$2::uuid`, g.HostOrg, g.Actor).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil // the member has left; nobody is mailed
	}
	return email, err
}

// Partner is one organisation named on a project above the party level.
type Partner struct {
	OrgID string `json:"org_id"`
	Name  string `json:"name"`
	Level string `json:"level"`
}

// Partners lists every organisation that holds a grant on the project.
func (s *Store) Partners(ctx context.Context, org, project string) ([]Partner, error) {
	rows, err := s.pool.Query(ctx, `SELECT g.grantee_org_id::text, o.name, g.level FROM project_grants g JOIN orgs o ON o.id=g.grantee_org_id
 WHERE g.org_id=$1::uuid AND g.project_id=$2::uuid ORDER BY o.name, g.grantee_org_id`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Partner{}
	for rows.Next() {
		var p Partner
		if err := rows.Scan(&p.OrgID, &p.Name, &p.Level); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetPartner names the organisation of a confirmed account as a partner on
// the project, at the register or the whole-project level, or puts it back
// to an ordinary party. The organisation is found by a member's address; an
// address with no confirmed account elsewhere is refused, because a level
// above party is never granted to an address nobody has proved.
func (s *Store) SetPartner(ctx context.Context, org, project, actor, email, level string) (Partner, error) {
	var p Partner
	if level != LevelParty && level != LevelRegister && level != LevelProject {
		return p, fmt.Errorf("%w: the level is party, register or project", ErrInvalidDelivery)
	}
	list, err := cleanAddresses([]string{email})
	if err != nil || len(list) != 1 {
		return p, fmt.Errorf("%w: give one email address of a person at that organisation", ErrInvalidDelivery)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return p, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return p, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return p, err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE org_id=$1::uuid AND id=$2::uuid)`, org, project).Scan(&exists); err != nil {
		return p, err
	}
	if !exists {
		return p, ErrNotFound
	}
	err = tx.QueryRow(ctx, `SELECT u.org_id::text, o.name FROM users u JOIN orgs o ON o.id=u.org_id WHERE lower(u.email)=$2 AND u.email_verified AND u.org_id<>$1::uuid
 ORDER BY (u.password_hash IS NOT NULL) DESC, u.id LIMIT 1`, org, list[0]).Scan(&p.OrgID, &p.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, fmt.Errorf("%w: nobody at that address has a confirmed SiteWise account yet. Address an item to them first; they sign in from its email", ErrInvalidDelivery)
	}
	if err != nil {
		return p, err
	}
	p.Level = level
	if _, err := tx.Exec(ctx, `INSERT INTO project_grants(org_id,project_id,grantee_org_id,level,created_by) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5::uuid)
 ON CONFLICT (org_id,project_id,grantee_org_id) DO UPDATE SET level=EXCLUDED.level`, org, project, p.OrgID, level, actor); err != nil {
		return p, err
	}
	return p, s.finishDeliveryWrite(ctx, tx, org, project)
}
