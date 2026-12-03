package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"sitewise/internal/auth"
	"sitewise/internal/billing"
	"sitewise/internal/store"
)

// SiteWise's own administration (docs/plans/2026-12-03-admin-page.md).
//
// These are the only member-session routes that read across organisations.
// The gate is adminSession: a signed-in member whose confirmed address the
// server itself names (SITEWISE_ADMIN_EMAILS). Nothing in the database can
// make an administrator, and to anyone else every route answers 404, as if
// it were not there. The routes show accounts and counts, never a project's
// contents. A password is never read, shown or set here: the person is
// mailed the ordinary reset link. Every write needs a reason and is written
// to admin_actions with the change. None of this calls Jev or the model.

var adminRoutes = map[string]func(http.ResponseWriter, *http.Request, Deps){
	"GET /admin/accounts":                                 adminAccounts,
	"GET /admin/accounts/{org}":                           adminAccount,
	"POST /admin/accounts/{org}/suspend":                  adminSuspend,
	"POST /admin/accounts/{org}/reactivate":               adminSuspend,
	"PUT /admin/accounts/{org}/plan":                      adminSetPlan,
	"POST /admin/accounts/{org}/users/{user}/reset":       adminSendReset,
	"POST /admin/accounts/{org}/users/{user}/verify-mail": adminSendVerify,
	"POST /admin/accounts/{org}/users/{user}/verified":    adminMarkVerified,
	"POST /admin/accounts/{org}/users/{user}/signout":     adminSignOut,
	"PUT /admin/accounts/{org}/users/{user}/email":        adminChangeEmail,
}

func init() {
	// The reads share the account page's budget and the writes the team's:
	// each is a handful of indexed statements, and mail goes after the answer.
	for pattern := range adminRoutes {
		routePaths[pattern] = pathTeam
		if strings.HasPrefix(pattern, "GET ") {
			routePaths[pattern] = pathBillingRead
		}
	}
}

// AdminEmails reads SITEWISE_ADMIN_EMAILS: addresses separated by commas.
// One that is not an address is dropped, never guessed at.
func AdminEmails(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if email, err := auth.NormalEmail(part); err == nil && !slices.Contains(out, email) {
			out = append(out, email)
		}
	}
	return out
}

// isAdmin reports whether a signed-in person is an administrator. The
// address must be confirmed: until then anyone could have typed it at sign-up.
func isAdmin(deps Deps, p store.Profile) bool {
	return p.Verified && slices.Contains(deps.Admins, strings.ToLower(p.Email))
}

// adminSession admits an administrator and answers 404 to everyone else,
// signed in or not.
func adminSession(w http.ResponseWriter, r *http.Request, deps Deps) (store.AdminAct, store.Session, bool) {
	if len(deps.Admins) == 0 {
		http.NotFound(w, r)
		return store.AdminAct{}, store.Session{}, false
	}
	cookie, err := r.Cookie(auth.SessionCookie)
	if err != nil || cookie.Value == "" {
		http.NotFound(w, r)
		return store.AdminAct{}, store.Session{}, false
	}
	ctx := r.Context()
	session, expires, err := deps.Store.LookupSession(ctx, cookie.Value)
	if err != nil || !expires.After(time.Now()) {
		http.NotFound(w, r)
		return store.AdminAct{}, store.Session{}, false
	}
	if member, err := deps.Store.Member(ctx, session.OrgID, session.UserID); err != nil || !member {
		http.NotFound(w, r)
		return store.AdminAct{}, store.Session{}, false
	}
	profile, err := deps.Store.Profile(ctx, session.OrgID, session.UserID)
	if err != nil || !isAdmin(deps, profile) {
		http.NotFound(w, r)
		return store.AdminAct{}, store.Session{}, false
	}
	return store.AdminAct{Admin: strings.ToLower(profile.Email)}, session, true
}

var adminID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// adminWrite admits a write: the page's own origin, an administrator, ids
// that are ids, and a reason. It decodes the body into dest, whose Reason
// the caller passes back through reason.
func adminWrite(w http.ResponseWriter, r *http.Request, deps Deps, dest any, reason *string) (store.AdminAct, store.Session, bool) {
	// The gate comes first, so a stranger learns nothing from the origin check.
	act, session, ok := adminSession(w, r, deps)
	if !ok {
		return act, session, false
	}
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return act, session, false
	}
	if !adminID.MatchString(r.PathValue("org")) || (r.PathValue("user") != "" && !adminID.MatchString(r.PathValue("user"))) {
		http.NotFound(w, r)
		return act, session, false
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, dest); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return act, session, false
	}
	act.Reason = strings.TrimSpace(*reason)
	if act.Reason == "" || len(act.Reason) > 500 {
		http.Error(w, "Give a reason, up to 500 characters. It is kept in the admin history.", http.StatusBadRequest)
		return act, session, false
	}
	return act, session, true
}

func adminFailed(w http.ResponseWriter, r *http.Request, deps Deps, what string, err error) {
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	readFailed(w, deps, "admin "+what, err)
}

type adminTotals struct {
	Accounts int `json:"accounts"`
	NewWeek  int `json:"new_this_week"`
	// Paying counts organisations Stripe is charging, by plan; a plan the
	// administrator set earns nothing and is not counted.
	Paying map[string]int `json:"paying"`
	// MonthlyCents is those plans at their monthly price, ex GST. It is the
	// price list times the count, not what Stripe collected.
	MonthlyCents int64 `json:"monthly_cents"`
	Attention    int   `json:"attention"`
}

func adminAccounts(w http.ResponseWriter, r *http.Request, deps Deps) {
	if _, _, ok := adminSession(w, r, deps); !ok {
		return
	}
	now := deps.Billing.now()
	accounts, err := deps.Store.AdminAccounts(r.Context(), now)
	if err != nil {
		readFailed(w, deps, "admin accounts", err)
		return
	}
	totals := adminTotals{Accounts: len(accounts), Paying: map[string]int{}}
	for _, a := range accounts {
		if now.Sub(a.CreatedAt) < 7*24*time.Hour {
			totals.NewWeek++
		}
		if paid := billing.Effective(a.SubscribedPlan, a.Status); billing.Paid(paid) && a.Status != "" {
			totals.Paying[paid]++
			totals.MonthlyCents += billing.Lookup(paid).MonthlyCents
		}
		if a.Status == "past_due" || a.Unconfirmed {
			totals.Attention++
		}
	}
	if accounts == nil {
		accounts = []store.AdminAccount{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": accounts, "totals": totals, "plans": billing.Plans(), "billing_enabled": deps.Billing != nil})
}

func adminAccount(w http.ResponseWriter, r *http.Request, deps Deps) {
	if _, _, ok := adminSession(w, r, deps); !ok {
		return
	}
	org := r.PathValue("org")
	if !adminID.MatchString(org) {
		http.NotFound(w, r)
		return
	}
	ctx, now := r.Context(), deps.Billing.now()
	account, err := deps.Store.AdminAccount(ctx, org, now)
	if err != nil {
		adminFailed(w, r, deps, "account", err)
		return
	}
	b, err := deps.Store.OrgBilling(ctx, org)
	if err != nil {
		adminFailed(w, r, deps, "account", err)
		return
	}
	usage, err := deps.Store.Usage(ctx, org, now)
	if err != nil {
		adminFailed(w, r, deps, "account", err)
		return
	}
	people, err := deps.Store.AdminPeople(ctx, org)
	if err != nil {
		adminFailed(w, r, deps, "account", err)
		return
	}
	_, invites, err := deps.Store.Team(ctx, org, now)
	if err != nil {
		adminFailed(w, r, deps, "account", err)
		return
	}
	history, err := deps.Store.AdminHistory(ctx, org)
	if err != nil {
		adminFailed(w, r, deps, "account", err)
		return
	}
	model, err := modelView(ctx, deps, org)
	if err != nil {
		adminFailed(w, r, deps, "account", err)
		return
	}
	if invites == nil {
		invites = []store.TeamInvite{}
	}
	if history == nil {
		history = []store.AdminAction{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"account": account, "interval": b.Interval, "stripe_customer": b.CustomerID,
		"usage": usage, "people": people, "invites": invites, "history": history, "model": model,
		"mail": deps.AccountMail != nil && deps.ResetMail != nil,
	})
}

type adminReason struct {
	Reason string `json:"reason"`
}

func adminSuspend(w http.ResponseWriter, r *http.Request, deps Deps) {
	var body adminReason
	act, session, ok := adminWrite(w, r, deps, &body, &body.Reason)
	if !ok {
		return
	}
	suspend := strings.HasSuffix(r.URL.Path, "/suspend")
	if suspend && r.PathValue("org") == session.OrgID {
		http.Error(w, "This is your own account. Suspending it would lock you out of this page.", http.StatusConflict)
		return
	}
	if err := deps.Store.AdminSuspend(r.Context(), act, r.PathValue("org"), suspend); err != nil {
		adminFailed(w, r, deps, "suspend", err)
		return
	}
	deps.Log.Printf("admin %s: org=%s suspend=%t", act.Admin, r.PathValue("org"), suspend)
	w.WriteHeader(http.StatusNoContent)
}

// adminPlanMaxDays bounds a plan set without payment, so a favour cannot
// quietly become permanent; it can be set again.
const adminPlanMaxDays = 366

func adminSetPlan(w http.ResponseWriter, r *http.Request, deps Deps) {
	var body struct {
		Plan string `json:"plan"`
		// Until is the last day it applies, as YYYY-MM-DD; it ends at the end
		// of that day in UTC.
		Until  string `json:"until"`
		Reason string `json:"reason"`
	}
	act, _, ok := adminWrite(w, r, deps, &body, &body.Reason)
	if !ok {
		return
	}
	var until *time.Time
	if body.Plan != "" {
		day, err := time.Parse("2006-01-02", body.Until)
		end := day.Add(24 * time.Hour)
		now := deps.Billing.now()
		if (body.Plan != billing.Free && !billing.Paid(body.Plan)) || err != nil || !end.After(now) || end.After(now.Add(adminPlanMaxDays*24*time.Hour)) {
			http.Error(w, "Choose Free, Starter or Team and an end date within the next year.", http.StatusBadRequest)
			return
		}
		until = &end
	}
	if err := deps.Store.AdminSetPlan(r.Context(), act, r.PathValue("org"), body.Plan, until); err != nil {
		adminFailed(w, r, deps, "plan", err)
		return
	}
	deps.Log.Printf("admin %s: org=%s plan=%q until=%s", act.Admin, r.PathValue("org"), body.Plan, body.Until)
	w.WriteHeader(http.StatusNoContent)
}

// adminPerson admits a write on one user and reads them.
func adminPerson(w http.ResponseWriter, r *http.Request, deps Deps, dest any, reason *string) (store.AdminAct, store.AdminPerson, bool) {
	act, _, ok := adminWrite(w, r, deps, dest, reason)
	if !ok {
		return act, store.AdminPerson{}, false
	}
	person, err := deps.Store.AdminPerson(r.Context(), r.PathValue("org"), r.PathValue("user"))
	if err != nil {
		adminFailed(w, r, deps, "person", err)
		return act, store.AdminPerson{}, false
	}
	return act, person, true
}

const msgAdminNoMail = "Email is not set up on this server."

// adminSendReset mails the person the ordinary single-use reset link. The
// administrator never sees the link or a password.
func adminSendReset(w http.ResponseWriter, r *http.Request, deps Deps) {
	var body adminReason
	act, person, ok := adminPerson(w, r, deps, &body, &body.Reason)
	if !ok {
		return
	}
	if deps.ResetMail == nil {
		http.Error(w, msgAdminNoMail, http.StatusServiceUnavailable)
		return
	}
	org := r.PathValue("org")
	if err := deps.Store.AdminRecord(r.Context(), act, org, person.Email, "Password reset link sent", ""); err != nil {
		adminFailed(w, r, deps, "reset", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		sendResetTo(ctx, deps, store.Account{OrgID: org, UserID: person.UserID, Email: person.Email})
	}()
}

func adminSendVerify(w http.ResponseWriter, r *http.Request, deps Deps) {
	var body adminReason
	act, person, ok := adminPerson(w, r, deps, &body, &body.Reason)
	if !ok {
		return
	}
	if person.Verified {
		http.Error(w, "That address is already confirmed.", http.StatusConflict)
		return
	}
	if deps.AccountMail == nil {
		http.Error(w, msgAdminNoMail, http.StatusServiceUnavailable)
		return
	}
	org := r.PathValue("org")
	if err := deps.Store.AdminRecord(r.Context(), act, org, person.Email, "Confirmation email sent", ""); err != nil {
		adminFailed(w, r, deps, "verify mail", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	go sendVerify(deps, org, person.UserID, person.Email)
}

func adminMarkVerified(w http.ResponseWriter, r *http.Request, deps Deps) {
	var body adminReason
	act, _, ok := adminWrite(w, r, deps, &body, &body.Reason)
	if !ok {
		return
	}
	if err := deps.Store.AdminMarkVerified(r.Context(), act, r.PathValue("org"), r.PathValue("user")); err != nil {
		adminFailed(w, r, deps, "mark verified", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func adminSignOut(w http.ResponseWriter, r *http.Request, deps Deps) {
	var body adminReason
	act, _, ok := adminWrite(w, r, deps, &body, &body.Reason)
	if !ok {
		return
	}
	if err := deps.Store.AdminSignOut(r.Context(), act, r.PathValue("org"), r.PathValue("user")); err != nil {
		adminFailed(w, r, deps, "sign out", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminChangeEmail moves a person to a new address and mails that address a
// confirmation link. An administrator's own address is changed in the
// server's setting, not here, so this page cannot make or unmake one.
func adminChangeEmail(w http.ResponseWriter, r *http.Request, deps Deps) {
	var body struct {
		Email  string `json:"email"`
		Reason string `json:"reason"`
	}
	act, person, ok := adminPerson(w, r, deps, &body, &body.Reason)
	if !ok {
		return
	}
	email, err := auth.NormalEmail(body.Email)
	if err != nil {
		http.Error(w, "Enter a valid email address.", http.StatusBadRequest)
		return
	}
	if slices.Contains(deps.Admins, email) || slices.Contains(deps.Admins, strings.ToLower(person.Email)) {
		http.Error(w, "An administrator's address is set on the server, not on this page.", http.StatusConflict)
		return
	}
	org := r.PathValue("org")
	_, err = deps.Store.AdminChangeEmail(r.Context(), act, org, person.UserID, email, time.Now())
	if errors.Is(err, store.ErrEmailTaken) {
		http.Error(w, "That email already has a SiteWise account.", http.StatusConflict)
		return
	}
	if err != nil {
		adminFailed(w, r, deps, "change email", err)
		return
	}
	deps.Log.Printf("admin %s: org=%s user=%s email changed", act.Admin, org, person.UserID)
	w.WriteHeader(http.StatusNoContent)
	go sendVerify(deps, org, person.UserID, email)
}
