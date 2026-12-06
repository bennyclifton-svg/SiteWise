package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Sign in with Google or Microsoft
// (docs/plans/2026-12-06-sign-in-with-google-microsoft.md).

var (
	// ErrNoAccount means nobody signs in with that identity or email yet.
	ErrNoAccount = errors.New("no account")
	// ErrLoginTaken means the email's account is already linked to another
	// identity of the same provider.
	ErrLoginTaken = errors.New("account linked to another identity")
	// ErrOrgSuspended means SiteWise's administrator suspended the org.
	ErrOrgSuspended = errors.New("organisation suspended")
	// ErrUnconfirmedAccount means the email's account has a password, never
	// confirmed its address, and holds more than its maker alone: someone
	// else may have made it, so the provider does not open it.
	ErrUnconfirmedAccount = errors.New("unconfirmed account in use")
)

// Login is a person as a provider confirmed them.
type Login struct {
	Provider string
	Subject  string
	// Email is confirmed by the provider and lower-cased.
	Email string
}

// ProviderSignIn signs in the user a provider identity belongs to: the
// linked one, or else the account that signs in with the confirmed email,
// which is linked now. It returns ErrNoAccount for a new person and writes
// nothing then.
func (s *Store) ProviderSignIn(ctx context.Context, l Login, now time.Time) (Session, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	session, err := providerSignIn(ctx, tx, l, now)
	if err != nil {
		return Session{}, err
	}
	return session, tx.Commit(ctx)
}

// CreateProviderAccount makes a new org with one owner who signs in with the
// provider: email confirmed, no password, the terms version accepted now. If
// an account for the identity or email appeared meanwhile, it signs that one
// in instead, so two clicks never make two accounts.
func (s *Store) CreateProviderAccount(ctx context.Context, l Login, terms string, now time.Time) (Session, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	session, err := providerSignIn(ctx, tx, l, now)
	if err == nil {
		return session, tx.Commit(ctx)
	}
	if !errors.Is(err, ErrNoAccount) {
		return Session{}, err
	}
	orgID, userID := newID(), newID()
	if _, err := tx.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ($1, $2)`, orgID, l.Email); err != nil {
		return Session{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO users (org_id, id, email, email_verified, terms_accepted_at, terms_version)
		VALUES ($1, $2, $3, true, $4, $5)`, orgID, userID, l.Email, now, terms); err != nil {
		return Session{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, 'owner')`, orgID, userID); err != nil {
		return Session{}, err
	}
	if err := linkLogin(ctx, tx, l, orgID, userID, now); err != nil {
		return Session{}, err
	}
	session, err = openSession(ctx, tx, orgID, userID)
	if err != nil {
		return Session{}, err
	}
	return session, tx.Commit(ctx)
}

func providerSignIn(ctx context.Context, tx pgx.Tx, l Login, now time.Time) (Session, error) {
	if l.Provider == "" || l.Subject == "" || l.Email == "" {
		return Session{}, ErrInvalidInput
	}
	// One account per address: two callbacks at once must not make or link two.
	if err := lockLoginEmail(ctx, tx, l.Email); err != nil {
		return Session{}, err
	}
	var orgID, userID string
	var member bool
	err := tx.QueryRow(ctx, `
		UPDATE user_logins l SET last_used_at = $3 WHERE provider = $1 AND subject = $2
		RETURNING org_id::text, user_id::text,
		  EXISTS (SELECT 1 FROM memberships m WHERE m.org_id = l.org_id AND m.user_id = l.user_id)`,
		l.Provider, l.Subject, now).Scan(&orgID, &userID, &member)
	if err == nil && !member {
		// The person was removed from that team: the link goes with the
		// membership, and they are found by email like anyone else.
		if _, err := tx.Exec(ctx, `DELETE FROM user_logins WHERE provider = $1 AND subject = $2`, l.Provider, l.Subject); err != nil {
			return Session{}, err
		}
		err = pgx.ErrNoRows
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		orgID, userID, err = linkByEmail(ctx, tx, l, now)
		if err != nil {
			return Session{}, err
		}
	case err != nil:
		return Session{}, err
	}
	var suspended bool
	if err := tx.QueryRow(ctx, `SELECT suspended_at IS NOT NULL FROM orgs WHERE id = $1`, orgID).Scan(&suspended); err != nil {
		return Session{}, err
	}
	if suspended {
		return Session{}, ErrOrgSuspended
	}
	return openSession(ctx, tx, orgID, userID)
}

// linkByEmail finds the account that signs in with the email and links the
// identity to it. The account that signs in with a password comes first (it
// is the one sign-in name for the address), then one already linked to a
// provider, then a confirmed one, then the oldest.
func linkByEmail(ctx context.Context, tx pgx.Tx, l Login, now time.Time) (string, string, error) {
	var orgID, userID string
	var verified, hasPassword, sameProvider bool
	err := tx.QueryRow(ctx, `
		SELECT u.org_id::text, u.id::text, u.email_verified, u.password_hash IS NOT NULL,
		       EXISTS (SELECT 1 FROM user_logins x WHERE x.org_id = u.org_id AND x.user_id = u.id AND x.provider = $2)
		FROM users u JOIN memberships m ON m.org_id = u.org_id AND m.user_id = u.id
		WHERE lower(u.email) = $1
		ORDER BY u.password_hash IS NOT NULL DESC,
		         EXISTS (SELECT 1 FROM user_logins x WHERE x.org_id = u.org_id AND x.user_id = u.id) DESC,
		         u.email_verified DESC, u.created_at, u.id
		LIMIT 1`, l.Email, l.Provider).Scan(&orgID, &userID, &verified, &hasPassword, &sameProvider)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNoAccount
	}
	if err != nil {
		return "", "", err
	}
	// The address's account already signs in with another Google (or
	// Microsoft) identity: a reassigned work address must not take it over.
	if sameProvider {
		return "", "", ErrLoginTaken
	}
	if !verified && hasPassword {
		// A password account that never confirmed its address may be a
		// stranger's, made with the owner's address before they came. It is
		// taken over only while it holds nothing the stranger could still
		// reach: its maker alone, no project, no open invite.
		var bare bool
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM memberships WHERE org_id = $1) = 1
			   AND NOT EXISTS (SELECT 1 FROM projects WHERE org_id = $1)
			   AND NOT EXISTS (SELECT 1 FROM invites WHERE org_id = $1 AND consumed_at IS NULL AND expires_at > $2)`,
			orgID, now).Scan(&bare); err != nil {
			return "", "", err
		}
		if !bare {
			return "", "", ErrUnconfirmedAccount
		}
	}
	if !verified {
		// The provider has just confirmed the address. The stranger's
		// password goes, with every session and reset link it could have
		// opened.
		if _, err := tx.Exec(ctx, `UPDATE users SET email_verified = true, password_hash = NULL WHERE org_id = $1 AND id = $2`, orgID, userID); err != nil {
			return "", "", err
		}
		if hasPassword {
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE org_id = $1 AND user_id = $2`, orgID, userID); err != nil {
				return "", "", err
			}
			if _, err := tx.Exec(ctx, `UPDATE password_resets SET used_at = $3 WHERE org_id = $1 AND user_id = $2 AND used_at IS NULL`, orgID, userID, now); err != nil {
				return "", "", err
			}
		}
	}
	return orgID, userID, linkLogin(ctx, tx, l, orgID, userID, now)
}

func linkLogin(ctx context.Context, tx pgx.Tx, l Login, orgID, userID string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO user_logins (provider, subject, org_id, user_id, email, created_at, last_used_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)`, l.Provider, l.Subject, orgID, userID, l.Email, now)
	return err
}

func openSession(ctx context.Context, tx pgx.Tx, orgID, userID string) (Session, error) {
	id := newID()
	if _, err := tx.Exec(ctx, `INSERT INTO sessions (org_id, id, user_id) VALUES ($1, $2, $3)`, orgID, id, userID); err != nil {
		return Session{}, err
	}
	return Session{ID: id, OrgID: orgID, UserID: userID}, nil
}

// lockLoginEmail serialises everything that makes or links a sign-in for one
// address: provider sign-in and password sign-up take the same lock.
func lockLoginEmail(ctx context.Context, tx pgx.Tx, email string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('login-email/' || $1, 0))`, email)
	return err
}

// AccountForReset finds who a reset link for the email goes to: the account
// that signs in with a password, or else a confirmed one that signs in with
// Google or Microsoft, so that person can add a password.
func (s *Store) AccountForReset(ctx context.Context, email string) (Account, error) {
	var a Account
	err := s.pool.QueryRow(ctx, `
		SELECT u.org_id::text, u.id::text, u.email, coalesce(u.password_hash, ''::bytea), o.suspended_at IS NOT NULL
		FROM users u JOIN orgs o ON o.id = u.org_id
		JOIN memberships m ON m.org_id = u.org_id AND m.user_id = u.id
		WHERE lower(u.email) = $1
		  AND (u.password_hash IS NOT NULL
		       OR (u.email_verified AND EXISTS (SELECT 1 FROM user_logins l WHERE l.org_id = u.org_id AND l.user_id = u.id)))
		ORDER BY u.password_hash IS NOT NULL DESC, u.created_at, u.id
		LIMIT 1`, email).Scan(&a.OrgID, &a.UserID, &a.Email, &a.PasswordHash, &a.Suspended)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	return a, err
}

// signsInWithProvider reports whether an account with the email already
// signs in with Google or Microsoft.
func signsInWithProvider(ctx context.Context, tx pgx.Tx, email string) (bool, error) {
	var linked bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM user_logins l JOIN users u ON u.org_id = l.org_id AND u.id = l.user_id
		               WHERE lower(u.email) = $1)`, email).Scan(&linked)
	return linked, err
}
