package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"sitewise/internal/billing"
)

// SiteWise's own administration (docs/plans/2026-12-03-admin-page.md).
// These are the only store reads that cross organisations for a signed-in
// person, and only the /admin routes call them. They read accounts and
// counts, never a project's contents. Every write records itself in
// admin_actions in the same transaction.

// AdminAct is who is acting and why; it is written with every change.
type AdminAct struct {
	Admin  string
	Reason string
}

// AdminAccount is one organisation as the admin table shows it.
type AdminAccount struct {
	OrgID      string    `json:"org_id"`
	Name       string    `json:"name"`
	OwnerEmail string    `json:"owner_email"`
	CreatedAt  time.Time `json:"created_at"`
	// Plan is the plan whose limits apply now; SetByAdmin says it is one the
	// administrator set, until SetUntil.
	Plan              billing.Plan `json:"plan"`
	SetByAdmin        bool         `json:"set_by_admin"`
	SetUntil          *time.Time   `json:"set_until"`
	SubscribedPlan    string       `json:"subscribed_plan"`
	Status            string       `json:"status"`
	PaidUntil         *time.Time   `json:"paid_until"`
	CancelAtPeriodEnd bool         `json:"cancel_at_period_end"`
	SuspendedAt       *time.Time   `json:"suspended_at"`
	Unconfirmed       bool         `json:"unconfirmed"`
	Users             int          `json:"users"`
	Projects          int          `json:"projects"`
	Documents         int          `json:"documents_this_month"`
	LastSignIn        *time.Time   `json:"last_sign_in"`
}

const adminAccountColumns = `
	o.id::text, o.name, o.created_at, o.plan, o.billing_status, o.paid_until, o.cancel_at_period_end,
	CASE WHEN o.plan_override_until > $2 THEN o.plan_override ELSE '' END,
	CASE WHEN o.plan_override <> '' AND o.plan_override_until > $2 THEN o.plan_override_until END,
	o.suspended_at,
	coalesce((SELECT u.email FROM memberships m JOIN users u ON u.org_id = m.org_id AND u.id = m.user_id
	          WHERE m.org_id = o.id AND m.role = 'owner' ORDER BY m.created_at LIMIT 1), ''),
	coalesce((SELECT bool_or(NOT u.email_verified) FROM memberships m JOIN users u ON u.org_id = m.org_id AND u.id = m.user_id
	          WHERE m.org_id = o.id), false),
	(SELECT count(*) FROM memberships WHERE org_id = o.id),
	(SELECT count(*) FROM projects WHERE org_id = o.id),
	coalesce((SELECT documents FROM org_usage WHERE org_id = o.id AND month = $1), 0),
	(SELECT max(last_sign_in_at) FROM users WHERE org_id = o.id)`

func scanAdminAccount(r pgx.Row) (AdminAccount, error) {
	var a AdminAccount
	var override string
	err := r.Scan(&a.OrgID, &a.Name, &a.CreatedAt, &a.SubscribedPlan, &a.Status, &a.PaidUntil, &a.CancelAtPeriodEnd,
		&override, &a.SetUntil, &a.SuspendedAt, &a.OwnerEmail, &a.Unconfirmed, &a.Users, &a.Projects, &a.Documents, &a.LastSignIn)
	a.SetByAdmin = override != ""
	a.Plan = OrgBilling{Plan: a.SubscribedPlan, Status: a.Status, Override: override}.Effective()
	return a, err
}

// adminAccountsCap bounds one read of the table; the page says when it is hit.
const adminAccountsCap = 2000

// AdminAccounts lists every organisation, newest first.
func (s *Store) AdminAccounts(ctx context.Context, now time.Time) ([]AdminAccount, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+adminAccountColumns+` FROM orgs o ORDER BY o.created_at DESC, o.id LIMIT $3`,
		billing.MonthStart(now), now, adminAccountsCap)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminAccount, error) { return scanAdminAccount(r) })
}

// AdminAccount reads one organisation's row.
func (s *Store) AdminAccount(ctx context.Context, orgID string, now time.Time) (AdminAccount, error) {
	a, err := scanAdminAccount(s.pool.QueryRow(ctx, `SELECT `+adminAccountColumns+` FROM orgs o WHERE o.id = $3 LIMIT 1`,
		billing.MonthStart(now), now, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminAccount{}, ErrNotFound
	}
	return a, err
}

// AdminPerson is one user of an organisation.
type AdminPerson struct {
	UserID      string     `json:"user_id"`
	Email       string     `json:"email"`
	Role        string     `json:"role"`
	Verified    bool       `json:"email_verified"`
	HasPassword bool       `json:"has_password"`
	LastSignIn  *time.Time `json:"last_sign_in"`
	CreatedAt   time.Time  `json:"created_at"`
}

// AdminPeople lists an organisation's users, the owner first.
func (s *Store) AdminPeople(ctx context.Context, orgID string) ([]AdminPerson, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id::text, u.email, coalesce(m.role, ''), u.email_verified, u.password_hash IS NOT NULL, u.last_sign_in_at, u.created_at
		FROM users u LEFT JOIN memberships m ON m.org_id = u.org_id AND m.user_id = u.id
		WHERE u.org_id = $1 ORDER BY (m.role = 'owner') DESC NULLS LAST, u.created_at, u.email`, orgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminPerson, error) {
		var p AdminPerson
		return p, r.Scan(&p.UserID, &p.Email, &p.Role, &p.Verified, &p.HasPassword, &p.LastSignIn, &p.CreatedAt)
	})
}

// AdminPerson reads one user of an organisation.
func (s *Store) AdminPerson(ctx context.Context, orgID, userID string) (AdminPerson, error) {
	var p AdminPerson
	err := s.pool.QueryRow(ctx, `
		SELECT u.id::text, u.email, coalesce(m.role, ''), u.email_verified, u.password_hash IS NOT NULL, u.last_sign_in_at, u.created_at
		FROM users u LEFT JOIN memberships m ON m.org_id = u.org_id AND m.user_id = u.id
		WHERE u.org_id = $1 AND u.id = $2`, orgID, userID).
		Scan(&p.UserID, &p.Email, &p.Role, &p.Verified, &p.HasPassword, &p.LastSignIn, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminPerson{}, ErrNotFound
	}
	return p, err
}

// AdminAction is one line of the admin history.
type AdminAction struct {
	At        time.Time `json:"at"`
	Admin     string    `json:"admin"`
	UserEmail string    `json:"user_email"`
	Action    string    `json:"action"`
	Detail    string    `json:"detail"`
	Reason    string    `json:"reason"`
}

// AdminHistory is the last hundred admin actions on an organisation.
func (s *Store) AdminHistory(ctx context.Context, orgID string) ([]AdminAction, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT at, admin_email, user_email, action, detail, reason FROM admin_actions
		WHERE org_id = $1 ORDER BY at DESC, id LIMIT 100`, orgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminAction, error) {
		var a AdminAction
		return a, r.Scan(&a.At, &a.Admin, &a.UserEmail, &a.Action, &a.Detail, &a.Reason)
	})
}

func adminLog(ctx context.Context, tx pgx.Tx, act AdminAct, orgID, userEmail, action, detail string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO admin_actions (id, admin_email, org_id, user_email, action, detail, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, newID(), act.Admin, orgID, userEmail, action, detail, act.Reason)
	return err
}

// adminTx runs one admin change and its history line together.
func (s *Store) adminTx(ctx context.Context, run func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// AdminRecord writes a history line for an action that changes no row here,
// such as mailing a reset link.
func (s *Store) AdminRecord(ctx context.Context, act AdminAct, orgID, userEmail, action, detail string) error {
	return s.adminTx(ctx, func(tx pgx.Tx) error { return adminLog(ctx, tx, act, orgID, userEmail, action, detail) })
}

// AdminSuspend suspends or restores an organisation. Suspending ends every
// session; nothing else is touched.
func (s *Store) AdminSuspend(ctx context.Context, act AdminAct, orgID string, suspend bool) error {
	return s.adminTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE orgs SET suspended_at = CASE WHEN $2 THEN coalesce(suspended_at, now()) END WHERE id = $1`, orgID, suspend)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		action := "Account reactivated"
		if suspend {
			action = "Account suspended"
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE org_id = $1`, orgID); err != nil {
				return err
			}
		}
		return adminLog(ctx, tx, act, orgID, "", action, "")
	})
}

// AdminSetPlan sets a plan without payment until a date, or clears it with
// an empty plan. Stripe's own plan and status stay as they are beneath it.
func (s *Store) AdminSetPlan(ctx context.Context, act AdminAct, orgID, plan string, until *time.Time) error {
	if plan == "" {
		until = nil
	} else if (plan != billing.Free && !billing.Paid(plan)) || until == nil {
		return errors.New("unknown plan or no end date")
	}
	return s.adminTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE orgs SET plan_override = $2, plan_override_until = $3 WHERE id = $1`, orgID, plan, until)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		if plan == "" {
			return adminLog(ctx, tx, act, orgID, "", "Plan set by admin cleared", "")
		}
		return adminLog(ctx, tx, act, orgID, "", "Plan set without payment", billing.Lookup(plan).Name+" until "+until.Format("2 January 2006"))
	})
}

// adminUserEmail locks one user and returns their email.
func adminUserEmail(ctx context.Context, tx pgx.Tx, orgID, userID string) (string, error) {
	var email string
	err := tx.QueryRow(ctx, `SELECT email FROM users WHERE org_id = $1 AND id = $2 FOR UPDATE`, orgID, userID).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return email, err
}

// AdminMarkVerified confirms a user's email on the administrator's word.
func (s *Store) AdminMarkVerified(ctx context.Context, act AdminAct, orgID, userID string) error {
	return s.adminTx(ctx, func(tx pgx.Tx) error {
		email, err := adminUserEmail(ctx, tx, orgID, userID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET email_verified = true WHERE org_id = $1 AND id = $2`, orgID, userID); err != nil {
			return err
		}
		return adminLog(ctx, tx, act, orgID, email, "Email marked confirmed", "")
	})
}

// AdminSignOut ends every session of one user.
func (s *Store) AdminSignOut(ctx context.Context, act AdminAct, orgID, userID string) error {
	return s.adminTx(ctx, func(tx pgx.Tx) error {
		email, err := adminUserEmail(ctx, tx, orgID, userID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE org_id = $1 AND user_id = $2`, orgID, userID); err != nil {
			return err
		}
		return adminLog(ctx, tx, act, orgID, email, "Signed out everywhere", "")
	})
}

// AdminChangeEmail moves a user to a new, normalised address. The new
// address starts unconfirmed, every session ends and every emailed link
// still outstanding is spent, so the old address opens nothing. It returns
// the old address.
func (s *Store) AdminChangeEmail(ctx context.Context, act AdminAct, orgID, userID, email string, now time.Time) (string, error) {
	var old string
	err := s.adminTx(ctx, func(tx pgx.Tx) error {
		var err error
		if old, err = adminUserEmail(ctx, tx, orgID, userID); err != nil {
			return err
		}
		// One person signs in to one org, and an org lists an address once.
		var taken bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM users
			  WHERE lower(email) = $1 AND (password_hash IS NOT NULL OR org_id = $2) AND NOT (org_id = $2 AND id = $3))`,
			email, orgID, userID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return ErrEmailTaken
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET email = $3, email_verified = false WHERE org_id = $1 AND id = $2`, orgID, userID, email); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM sessions WHERE org_id = $1 AND user_id = $2 AND $3::timestamptz IS NOT NULL`,
			`UPDATE password_resets SET used_at = $3 WHERE org_id = $1 AND user_id = $2 AND used_at IS NULL`,
			`UPDATE email_verifications SET used_at = $3 WHERE org_id = $1 AND user_id = $2 AND used_at IS NULL`,
		} {
			if _, err := tx.Exec(ctx, q, orgID, userID, now); err != nil {
				return err
			}
		}
		return adminLog(ctx, tx, act, orgID, email, "Email changed", "from "+old)
	})
	return old, err
}
