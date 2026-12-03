package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sitewise/internal/billing"
	"sitewise/internal/files"
	"sitewise/internal/httpapi"
	"sitewise/internal/intake"
	"sitewise/internal/store"
)

// adminHandler is the billing handler with one administrator named, as
// SITEWISE_ADMIN_EMAILS names one on a server.
func adminHandler(t *testing.T, st *store.Store, logs *bytes.Buffer, mail *mailbox, admin string) http.Handler {
	t.Helper()
	blobs, err := files.Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return httpapi.Handler(httpapi.Deps{
		Store: st, Blobs: blobs, Uploader: intake.NewUploader(blobs, st), Filer: noFiler{},
		PublicOrigin: origin, Log: log.New(logs, "", 0), MaxBodyBytes: 4096,
		ResetMail: mail, Billing: testBilling(&fakeStripe{}), Admins: httpapi.AdminEmails(" " + strings.ToUpper(admin) + ", not-an-address"),
	})
}

// confirmOwner confirms an org's owner address without a mailed link.
// verifyDirect uses one fixed token, so it works once per test.
func confirmOwner(t *testing.T, st *store.Store, org string) {
	t.Helper()
	people, err := st.AdminPeople(context.Background(), org)
	if err != nil || len(people) == 0 {
		t.Fatalf("people %v", err)
	}
	if err := st.AdminMarkVerified(context.Background(), store.AdminAct{Admin: "setup@example.com", Reason: "test setup"}, org, people[0].UserID); err != nil {
		t.Fatal(err)
	}
}

func send(t *testing.T, h http.Handler, method, path string, cookie *http.Cookie, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, request(t, method, path, cookie, &buf))
	return rec
}

type adminDetail struct {
	Account struct {
		Plan        billing.Plan
		SetByAdmin  bool       `json:"set_by_admin"`
		SuspendedAt *time.Time `json:"suspended_at"`
	}
	People []struct {
		UserID   string `json:"user_id"`
		Email    string
		Verified bool `json:"email_verified"`
	}
	History []struct{ Action, Reason, Admin string }
}

func detail(t *testing.T, h http.Handler, cookie *http.Cookie, org string) adminDetail {
	t.Helper()
	rec := getWith(t, h, "/admin/accounts/"+org, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin detail %d %s", rec.Code, rec.Body)
	}
	var d adminDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// The page does not exist for anyone the server does not name: signed out,
// another customer, or the named address before it is confirmed.
func TestAdminIsHiddenFromEveryoneElse(t *testing.T) {
	st, logs := openStore(t)
	adminEmail, otherEmail := uniqueEmail(t, st), uniqueEmail(t, st)
	h := adminHandler(t, st, logs, newMailbox(), adminEmail)
	admin, adminOrg := signUp(t, h, st, adminEmail)
	other, otherOrg := signUp(t, h, st, otherEmail)
	confirmOwner(t, st, otherOrg)

	reason := map[string]string{"reason": "test"}
	for name, cookie := range map[string]*http.Cookie{"signed out": nil, "another customer": other, "unconfirmed admin address": admin} {
		if got := getWith(t, h, "/admin/accounts", cookie); got.Code != http.StatusNotFound {
			t.Fatalf("%s: list %d", name, got.Code)
		}
		if got := getWith(t, h, "/admin/accounts/"+adminOrg, cookie); got.Code != http.StatusNotFound {
			t.Fatalf("%s: detail %d", name, got.Code)
		}
		if got := postJSON(t, h, "/admin/accounts/"+adminOrg+"/suspend", cookie, reason); got.Code != http.StatusNotFound {
			t.Fatalf("%s: suspend %d", name, got.Code)
		}
	}
	if a, _ := st.AccountByEmail(context.Background(), adminEmail); a.Suspended {
		t.Fatal("a stranger suspended an account")
	}
	if rec := getWith(t, h, "/account", other); strings.Contains(rec.Body.String(), `"admin"`) {
		t.Fatalf("a customer is told about admin: %s", rec.Body)
	}

	confirmOwner(t, st, adminOrg)
	rec := getWith(t, h, "/admin/accounts", admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), otherEmail) {
		t.Fatalf("admin list %d %s", rec.Code, rec.Body)
	}
	if rec := getWith(t, h, "/account", admin); !strings.Contains(rec.Body.String(), `"admin":true`) {
		t.Fatalf("the administrator's account lacks the link: %s", rec.Body)
	}
	// A server that names nobody has no admin page at all.
	none := billingHandler(t, st, logs, newMailbox(), testBilling(&fakeStripe{}))
	if got := getWith(t, none, "/admin/accounts", admin); got.Code != http.StatusNotFound {
		t.Fatalf("no administrators named: %d", got.Code)
	}
	// Ids that are not ids, and accounts that are not there, are 404.
	for _, org := range []string{"nope", "00000000-0000-4000-8000-000000000000"} {
		if got := getWith(t, h, "/admin/accounts/"+org, admin); got.Code != http.StatusNotFound {
			t.Fatalf("org %q: %d", org, got.Code)
		}
	}
}

func TestAdminSuspendPlanAndHistory(t *testing.T) {
	st, logs := openStore(t)
	adminEmail, otherEmail := uniqueEmail(t, st), uniqueEmail(t, st)
	h := adminHandler(t, st, logs, newMailbox(), adminEmail)
	admin, adminOrg := signUp(t, h, st, adminEmail)
	confirmOwner(t, st, adminOrg)
	other, otherOrg := signUp(t, h, st, otherEmail)
	base := "/admin/accounts/" + otherOrg

	// A reason is required, and the administrator cannot lock themself out.
	if got := postJSON(t, h, base+"/suspend", admin, map[string]string{"reason": " "}); got.Code != http.StatusBadRequest {
		t.Fatalf("no reason %d", got.Code)
	}
	if got := postJSON(t, h, "/admin/accounts/"+adminOrg+"/suspend", admin, map[string]string{"reason": "oops"}); got.Code != http.StatusConflict {
		t.Fatalf("own account %d", got.Code)
	}
	// A request from another site's page is refused.
	req := request(t, http.MethodPost, base+"/suspend", admin, strings.NewReader(`{"reason":"x"}`))
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin %d", rec.Code)
	}

	if got := postJSON(t, h, base+"/suspend", admin, map[string]string{"reason": "chargeback"}); got.Code != http.StatusNoContent {
		t.Fatalf("suspend %d %s", got.Code, got.Body)
	}
	if got := getWith(t, h, "/account", other); got.Code != http.StatusUnauthorized {
		t.Fatalf("suspended session still works: %d", got.Code)
	}
	if got := postJSON(t, h, "/signin", nil, creds(otherEmail, "correct horse")); got.Code != http.StatusForbidden || !strings.Contains(got.Body.String(), "suspended") {
		t.Fatalf("suspended sign-in %d %s", got.Code, got.Body)
	}
	if got := postJSON(t, h, "/signin", nil, creds(otherEmail, "wrong password")); got.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong password learns of the suspension: %d", got.Code)
	}
	if d := detail(t, h, admin, otherOrg); d.Account.SuspendedAt == nil {
		t.Fatal("not shown as suspended")
	}
	if got := postJSON(t, h, base+"/reactivate", admin, map[string]string{"reason": "resolved"}); got.Code != http.StatusNoContent {
		t.Fatalf("reactivate %d", got.Code)
	}
	back := postJSON(t, h, "/signin", nil, creds(otherEmail, "correct horse"))
	if back.Code != http.StatusNoContent {
		t.Fatalf("sign-in after reactivate %d", back.Code)
	}
	other = sessionCookie(t, back)

	// A plan set without payment applies now and Stripe's plan stays beneath it.
	until := time.Now().Add(48 * time.Hour).Format("2006-01-02")
	for _, bad := range []map[string]string{
		{"plan": "gold", "until": until, "reason": "r"},
		{"plan": "team", "until": "2020-01-01", "reason": "r"},
		{"plan": "team", "until": "", "reason": "r"},
	} {
		if got := send(t, h, http.MethodPut, base+"/plan", admin, bad); got.Code != http.StatusBadRequest {
			t.Fatalf("bad plan %v: %d", bad, got.Code)
		}
	}
	if got := send(t, h, http.MethodPut, base+"/plan", admin, map[string]string{"plan": "team", "until": until, "reason": "pilot"}); got.Code != http.StatusNoContent {
		t.Fatalf("set plan %d %s", got.Code, got.Body)
	}
	if a := getAccount(t, h, other); a.Plan.ID != billing.Team {
		t.Fatalf("plan after set %+v", a.Plan)
	}
	if b, _ := st.OrgBilling(context.Background(), otherOrg); b.Plan != billing.Free || b.Override != billing.Team {
		t.Fatalf("stripe's plan was touched: %+v", b)
	}
	if got := send(t, h, http.MethodPut, base+"/plan", admin, map[string]string{"plan": "", "reason": "pilot over"}); got.Code != http.StatusNoContent {
		t.Fatalf("clear plan %d", got.Code)
	}
	if a := getAccount(t, h, other); a.Plan.ID != billing.Free {
		t.Fatalf("plan after clear %+v", a.Plan)
	}

	d := detail(t, h, admin, otherOrg)
	want := []string{"Plan set by admin cleared", "Plan set without payment", "Account reactivated", "Account suspended"}
	if len(d.History) != len(want) {
		t.Fatalf("history %+v", d.History)
	}
	for i, action := range want {
		if d.History[i].Action != action || d.History[i].Admin != adminEmail || d.History[i].Reason == "" {
			t.Fatalf("history[%d] %+v, want %s", i, d.History[i], action)
		}
	}
}

func TestAdminHelpsAPersonSignIn(t *testing.T) {
	st, logs := openStore(t)
	mail := newMailbox()
	adminEmail, otherEmail, takenEmail := uniqueEmail(t, st), uniqueEmail(t, st), uniqueEmail(t, st)
	h := adminHandler(t, st, logs, mail, adminEmail)
	admin, adminOrg := signUp(t, h, st, adminEmail)
	confirmOwner(t, st, adminOrg)
	signUp(t, h, st, takenEmail)
	other, otherOrg := signUp(t, h, st, otherEmail)
	d := detail(t, h, admin, otherOrg)
	if len(d.People) != 1 || d.People[0].Verified {
		t.Fatalf("people %+v", d.People)
	}
	user := "/admin/accounts/" + otherOrg + "/users/" + d.People[0].UserID
	reason := map[string]string{"reason": "asked by phone"}

	// The reset link goes to the person; the answer carries no token.
	rec := postJSON(t, h, user+"/reset", admin, reason)
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("reset %d %q", rec.Code, rec.Body)
	}
	tok := mail.token(t, otherEmail, "reset")
	if got := postJSON(t, h, "/password/reset", nil, map[string]string{"token": tok, "password": "a new password"}); got.Code != http.StatusNoContent {
		t.Fatalf("use reset link %d %s", got.Code, got.Body)
	}
	other = sessionCookie(t, postJSON(t, h, "/signin", nil, creds(otherEmail, "a new password")))

	if got := postJSON(t, h, user+"/signout", admin, reason); got.Code != http.StatusNoContent {
		t.Fatalf("sign out %d", got.Code)
	}
	if got := getWith(t, h, "/account", other); got.Code != http.StatusUnauthorized {
		t.Fatalf("signed out everywhere, yet %d", got.Code)
	}
	if got := postJSON(t, h, user+"/verified", admin, reason); got.Code != http.StatusNoContent {
		t.Fatalf("mark confirmed %d", got.Code)
	}
	if d := detail(t, h, admin, otherOrg); !d.People[0].Verified {
		t.Fatal("not confirmed")
	}
	if got := postJSON(t, h, user+"/verify-mail", admin, reason); got.Code != http.StatusConflict {
		t.Fatalf("confirmation to a confirmed address %d", got.Code)
	}

	// An address someone else signs in with is refused; so is making an
	// administrator from this page.
	if got := send(t, h, http.MethodPut, user+"/email", admin, map[string]string{"email": takenEmail, "reason": "typo"}); got.Code != http.StatusConflict {
		t.Fatalf("taken email %d", got.Code)
	}
	if got := send(t, h, http.MethodPut, user+"/email", admin, map[string]string{"email": adminEmail, "reason": "typo"}); got.Code != http.StatusConflict {
		t.Fatalf("admin's address %d", got.Code)
	}
	newEmail := uniqueEmail(t, st)
	if got := send(t, h, http.MethodPut, user+"/email", admin, map[string]string{"email": newEmail, "reason": "typo at sign-up"}); got.Code != http.StatusNoContent {
		t.Fatalf("change email %d %s", got.Code, got.Body)
	}
	if got := postJSON(t, h, "/signin", nil, creds(otherEmail, "a new password")); got.Code != http.StatusUnauthorized {
		t.Fatalf("old address still signs in: %d", got.Code)
	}
	if got := postJSON(t, h, "/signin", nil, creds(newEmail, "a new password")); got.Code != http.StatusNoContent {
		t.Fatalf("new address sign-in %d", got.Code)
	}
	if d := detail(t, h, admin, otherOrg); d.People[0].Email != newEmail || d.People[0].Verified || d.History[0].Action != "Email changed" {
		t.Fatalf("after change %+v %+v", d.People, d.History[0])
	}
	if got := postJSON(t, h, "/email/verify", nil, map[string]string{"token": mail.token(t, newEmail, "verify")}); got.Code != http.StatusNoContent {
		t.Fatalf("confirm new address %d", got.Code)
	}
}
