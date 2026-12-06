package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"sitewise/internal/store"
)

func loginEmail() string {
	return fmt.Sprintf("login-%d@example.test", time.Now().UnixNano())
}

func cleanupOrg(t *testing.T, st *store.Store, orgID string) {
	t.Cleanup(func() { _ = st.DeleteOrg(context.Background(), orgID) })
}

func TestProviderSignInMakesNothingForANewPerson(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	l := store.Login{Provider: "google", Subject: "g-" + newID(t), Email: loginEmail()}
	if _, err := st.ProviderSignIn(ctx, l, time.Now()); !errors.Is(err, store.ErrNoAccount) {
		t.Fatalf("err = %v, want ErrNoAccount", err)
	}
	s, err := st.CreateProviderAccount(ctx, l, "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, s.OrgID)
	p, err := st.Profile(ctx, s.OrgID, s.UserID)
	if err != nil || !p.Verified || p.Role != "owner" || p.Email != l.Email {
		t.Fatalf("profile %+v %v", p, err)
	}
	// Next time the identity signs straight in to the same account.
	again, err := st.ProviderSignIn(ctx, l, time.Now())
	if err != nil || again.OrgID != s.OrgID || again.UserID != s.UserID || again.ID == s.ID {
		t.Fatalf("second sign-in %+v %v", again, err)
	}
	// The other provider with the same confirmed address finds the same
	// account rather than making a second.
	ms := store.Login{Provider: "microsoft", Subject: "m-" + newID(t), Email: l.Email}
	if s2, err := st.ProviderSignIn(ctx, ms, time.Now()); err != nil || s2.OrgID != s.OrgID {
		t.Fatalf("microsoft %+v %v", s2, err)
	}
	// A password sign-up for the address is refused: it already has an account.
	if _, err := st.CreateAccount(ctx, l.Email, []byte("hash"), "test"); !errors.Is(err, store.ErrEmailTaken) {
		t.Fatalf("password sign-up err = %v", err)
	}
}

func TestProviderSignInLinksTheConfirmedPasswordAccount(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	email := loginEmail()
	made, err := st.CreateAccount(ctx, email, []byte("hash"), "test")
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, made.OrgID)
	pool := rawPool(t)
	if _, err := pool.Exec(ctx, `UPDATE users SET email_verified = true WHERE org_id = $1`, made.OrgID); err != nil {
		t.Fatal(err)
	}
	s, err := st.ProviderSignIn(ctx, store.Login{Provider: "google", Subject: "g-" + newID(t), Email: email}, time.Now())
	if err != nil || s.OrgID != made.OrgID || s.UserID != made.UserID {
		t.Fatalf("sign-in %+v %v", s, err)
	}
	// The password and the earlier session are untouched.
	if a, err := st.AccountByEmail(ctx, email); err != nil || string(a.PasswordHash) != "hash" {
		t.Fatalf("password account %+v %v", a, err)
	}
	var sessions int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE org_id = $1`, made.OrgID).Scan(&sessions)
	if sessions != 2 {
		t.Fatalf("sessions = %d, want 2", sessions)
	}
	// A different Google identity with the same address is refused: a
	// reassigned work address must not take the account over.
	if _, err := st.ProviderSignIn(ctx, store.Login{Provider: "google", Subject: "g-other-" + newID(t), Email: email}, time.Now()); !errors.Is(err, store.ErrLoginTaken) {
		t.Fatalf("second google identity err = %v", err)
	}
}

// Someone made a password account with the owner's address and never
// confirmed it. When the owner signs in with Google, Google has confirmed
// the address: the stranger's password, session and reset link all go.
func TestProviderSignInTakesAnUnconfirmedAccountFromWhoeverMadeIt(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	email := loginEmail()
	planted, err := st.CreateAccount(ctx, email, []byte("strangers-hash"), "test")
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, planted.OrgID)
	acct, err := st.AccountByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreatePasswordReset(ctx, acct, []byte("reset-token-hash-32-bytes-long!!"), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	s, err := st.ProviderSignIn(ctx, store.Login{Provider: "google", Subject: "g-" + newID(t), Email: email}, time.Now())
	if err != nil || s.OrgID != planted.OrgID {
		t.Fatalf("sign-in %+v %v", s, err)
	}
	if _, err := st.AccountByEmail(ctx, email); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the stranger's password still signs in: %v", err)
	}
	pool := rawPool(t)
	var sessions, openResets int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE org_id = $1`, planted.OrgID).Scan(&sessions)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM password_resets WHERE org_id = $1 AND used_at IS NULL`, planted.OrgID).Scan(&openResets)
	if sessions != 1 || openResets != 0 {
		t.Fatalf("sessions %d (want only the new one), open resets %d", sessions, openResets)
	}
	if p, _ := st.Profile(ctx, s.OrgID, s.UserID); !p.Verified {
		t.Fatal("the address is not confirmed")
	}
}

func TestProviderSignInRefusesASuspendedOrg(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	l := store.Login{Provider: "microsoft", Subject: "m-" + newID(t), Email: loginEmail()}
	s, err := st.CreateProviderAccount(ctx, l, "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, s.OrgID)
	if _, err := rawPool(t).Exec(ctx, `UPDATE orgs SET suspended_at = now() WHERE id = $1`, s.OrgID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ProviderSignIn(ctx, l, time.Now()); !errors.Is(err, store.ErrOrgSuspended) {
		t.Fatalf("err = %v", err)
	}
}

func TestTwoWelcomesAtOnceMakeOneAccount(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	l := store.Login{Provider: "google", Subject: "g-" + newID(t), Email: loginEmail()}
	var wg sync.WaitGroup
	orgs := make([]string, 4)
	errs := make([]error, 4)
	for i := range orgs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := st.CreateProviderAccount(ctx, l, "test", time.Now())
			orgs[i], errs[i] = s.OrgID, err
		}()
	}
	wg.Wait()
	for i := range orgs {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if orgs[i] != orgs[0] {
			t.Fatalf("two accounts: %v", orgs)
		}
	}
	cleanupOrg(t, st, orgs[0])
}

// An unconfirmed password account that already holds work may be the real
// owner's, made before they confirmed: the provider does not take it over.
func TestProviderSignInLeavesAnUnconfirmedAccountInUse(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	email := loginEmail()
	made, err := st.CreateAccount(ctx, email, []byte("hash"), "test")
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, made.OrgID)
	site, project := newID(t), newID(t)
	pool := rawPool(t)
	if _, err := pool.Exec(ctx, `INSERT INTO sites (org_id, id, label) VALUES ($1, $2, 'Site')`, made.OrgID, site); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO projects (org_id, id, site_id, name) VALUES ($1, $2, $3, 'Job')`, made.OrgID, project, site); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ProviderSignIn(ctx, store.Login{Provider: "google", Subject: "g-" + newID(t), Email: email}, time.Now()); !errors.Is(err, store.ErrUnconfirmedAccount) {
		t.Fatalf("err = %v, want ErrUnconfirmedAccount", err)
	}
	// Nothing changed: the password still signs in and nothing is linked.
	if a, err := st.AccountByEmail(ctx, email); err != nil || string(a.PasswordHash) != "hash" {
		t.Fatalf("password account %+v %v", a, err)
	}
	var links int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM user_logins WHERE org_id = $1`, made.OrgID).Scan(&links)
	if links != 0 {
		t.Fatalf("%d links made", links)
	}
}

// Someone taken out of a team keeps no way back in through Google: the link
// goes with the membership.
func TestARemovedMemberIsNotSignedInByAnOldLink(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	l := store.Login{Provider: "google", Subject: "g-" + newID(t), Email: loginEmail()}
	s, err := st.CreateProviderAccount(ctx, l, "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, s.OrgID)
	// The membership goes by a path that left the link (as before this
	// change): the sign-in must still not open the org.
	pool := rawPool(t)
	if _, err := pool.Exec(ctx, `DELETE FROM memberships WHERE org_id = $1 AND user_id = $2`, s.OrgID, s.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ProviderSignIn(ctx, l, time.Now()); !errors.Is(err, store.ErrNoAccount) {
		t.Fatalf("err = %v, want ErrNoAccount", err)
	}
	// Signing up again makes them a new account of their own; the old link
	// does not stand in the way.
	fresh, err := st.CreateProviderAccount(ctx, l, "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, fresh.OrgID)
	if fresh.OrgID == s.OrgID {
		t.Fatal("signed back in to the team they were removed from")
	}
}

func TestAResetLinkReachesSomeoneWhoSignsInWithGoogle(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	l := store.Login{Provider: "google", Subject: "g-" + newID(t), Email: loginEmail()}
	s, err := st.CreateProviderAccount(ctx, l, "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, s.OrgID)
	a, err := st.AccountForReset(ctx, l.Email)
	if err != nil || a.UserID != s.UserID || len(a.PasswordHash) != 0 {
		t.Fatalf("account %+v %v", a, err)
	}
	if _, err := st.AccountForReset(ctx, loginEmail()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an unknown address err = %v", err)
	}
}

// An address that signs in with Google already has an account, so a team
// cannot invite it, and an invite sent before it linked cannot be accepted.
func TestAnInviteCannotTakeAProviderAddress(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	owner, err := st.CreateAccount(ctx, loginEmail(), []byte("hash"), "test")
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, owner.OrgID)
	email := loginEmail()
	now := time.Now()
	token := []byte("invite-token-hash-32-bytes-long!")
	if _, err := st.CreateTeamInvite(ctx, owner.OrgID, email, token, now, now.Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	s, err := st.CreateProviderAccount(ctx, store.Login{Provider: "microsoft", Subject: "m-" + newID(t), Email: email}, "test", now)
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrg(t, st, s.OrgID)
	if _, err := st.AcceptTeamInvite(ctx, token, []byte("hash"), "test", now); !errors.Is(err, store.ErrEmailTaken) {
		t.Fatalf("accept err = %v, want ErrEmailTaken", err)
	}
	// Taken is checked before the invite still pending.
	if _, err := st.CreateTeamInvite(ctx, owner.OrgID, email, []byte("third-token-hash-32-bytes-long!!"), now, now.Add(time.Hour), 10); !errors.Is(err, store.ErrEmailTaken) {
		t.Fatalf("invite err = %v, want ErrEmailTaken", err)
	}
}
