package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"sitewise/internal/httpapi"
	"sitewise/internal/oidc"
	"sitewise/internal/store"
)

// standInProvider is Google or Microsoft as the sign-in routes see them: the
// browser is never sent to it, and its token endpoint answers with the
// claims the test sets.
type standInProvider struct {
	mu     sync.Mutex
	claims map[string]any
	status int
}

func (s *standInProvider) set(status int, c map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status, s.claims = status, c
}

func (s *standInProvider) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status != http.StatusOK {
		w.WriteHeader(s.status)
		return
	}
	raw, _ := json.Marshal(s.claims)
	enc := base64.RawURLEncoding.EncodeToString
	_ = json.NewEncoder(w).Encode(map[string]string{"id_token": enc([]byte(`{"alg":"RS256"}`)) + "." + enc(raw) + ".sig"})
}

type signInApp struct {
	*app
	google, microsoft *standInProvider
}

func newSignInApp(t *testing.T) *signInApp {
	t.Helper()
	g, m := &standInProvider{}, &standInProvider{}
	providers := map[string]*oidc.Provider{}
	for name, stand := range map[string]*standInProvider{oidc.Google: g, oidc.Microsoft: m} {
		srv := httptest.NewServer(stand)
		t.Cleanup(srv.Close)
		p, err := oidc.New(name, name+"-client", "secret")
		if err != nil {
			t.Fatal(err)
		}
		p.SetEndpoints("https://"+name+".test/authorize", srv.URL, srv.Client())
		providers[name] = p
	}
	a := newApp(t, func(o *httpapi.Options) { o.SignIn = providers })
	return &signInApp{app: a, google: g, microsoft: m}
}

// browser follows no redirect, so each step's Location can be read.
func (a *signInApp) browser(t *testing.T) *member {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &member{app: a.app, client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func location(t *testing.T, m *member, path string) string {
	t.Helper()
	resp := m.do(t, http.MethodGet, path, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("GET %s = %d, want 302", path, resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

// signInWith runs one attempt: start, the provider's answer, the callback.
// It returns where the callback sent the browser.
func (a *signInApp) signInWith(t *testing.T, m *member, provider, next string, claims func(nonce string) map[string]any) string {
	t.Helper()
	to, err := url.Parse(location(t, m, "/api/auth/"+provider+"/start?next="+url.QueryEscape(next)))
	if err != nil {
		t.Fatal(err)
	}
	q := to.Query()
	if to.Host != provider+".test" || q.Get("redirect_uri") != a.url+"/api/auth/"+provider+"/callback" {
		t.Fatalf("sent to %s", to)
	}
	stand := a.google
	if provider == oidc.Microsoft {
		stand = a.microsoft
	}
	stand.set(http.StatusOK, claims(q.Get("nonce")))
	return location(t, m, "/api/auth/"+provider+"/callback?code=the-code&state="+url.QueryEscape(q.Get("state")))
}

func googlePerson(email, sub string) func(string) map[string]any {
	return func(nonce string) map[string]any {
		return map[string]any{"iss": "https://accounts.google.com", "aud": "google-client", "sub": sub,
			"exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce, "email": email, "email_verified": true, "name": "Benny Clifton"}
	}
}

func microsoftPerson(email, sub string) func(string) map[string]any {
	return func(nonce string) map[string]any {
		tid := "72f988bf-86f1-41af-91ab-2d7cd011db47"
		return map[string]any{"iss": "https://login.microsoftonline.com/" + tid + "/v2.0", "tid": tid, "aud": "microsoft-client",
			"sub": sub, "exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce, "email": email, "name": "Pat Manager", "xms_edov": true}
	}
}

// cleanupLogin removes the account an identity signs in to, if the test made one.
func (a *signInApp) cleanupLogin(t *testing.T, provider, sub, email string) {
	t.Cleanup(func() {
		ctx := context.Background()
		if s, err := a.store.ProviderSignIn(ctx, store.Login{Provider: provider, Subject: sub, Email: email}, time.Now()); err == nil {
			_ = a.store.DeleteOrg(ctx, s.OrgID)
		}
	})
}

func TestNewPersonSignsUpWithGoogleInOneScreen(t *testing.T) {
	a := newSignInApp(t)
	email, sub := "new-"+newUUID(t)+"@gmail.test", "g-"+newUUID(t)
	a.cleanupLogin(t, oidc.Google, sub, email)
	b := a.browser(t)

	var listed struct{ Providers []string }
	b.getJSON(t, "/api/auth/providers", &listed)
	if !sort.StringsAreSorted(listed.Providers) || strings.Join(listed.Providers, ",") != "google,microsoft" {
		t.Fatalf("providers %v", listed.Providers)
	}

	if got := a.signInWith(t, b, oidc.Google, "/projects/abc", googlePerson(strings.ToUpper(email), sub)); got != "/signup#welcome" {
		t.Fatalf("a new person went to %q", got)
	}
	// Nothing is made before they agree.
	if got := b.status(t, http.MethodGet, "/api/session", nil); got != http.StatusUnauthorized {
		t.Fatalf("signed in before agreeing: %d", got)
	}
	var who struct{ Email, Name, Provider string }
	b.getJSON(t, "/api/auth/welcome", &who)
	if who.Email != email || who.Name != "Benny Clifton" || who.Provider != oidc.Google {
		t.Fatalf("welcome %+v", who)
	}
	b.call(t, http.MethodPost, "/api/auth/welcome", body(map[string]bool{"accept_terms": false}), http.StatusBadRequest, nil)
	var done struct{ Next string }
	b.call(t, http.MethodPost, "/api/auth/welcome", body(map[string]bool{"accept_terms": true}), http.StatusOK, &done)
	if done.Next != "/projects/abc" {
		t.Fatalf("next %q", done.Next)
	}
	if got := b.status(t, http.MethodGet, "/api/session", nil); got != http.StatusNoContent && got != http.StatusOK {
		t.Fatalf("not signed in after Create my account: %d", got)
	}
	// The welcome is spent.
	if got := b.status(t, http.MethodGet, "/api/auth/welcome", nil); got != http.StatusNotFound {
		t.Fatalf("welcome after use = %d", got)
	}
	// A password sign-up for the same address is refused.
	if got := a.browser(t).status(t, http.MethodPost, "/api/signup", body(map[string]any{"email": email, "password": "correct horse battery staple", "accept_terms": true})); got != http.StatusConflict {
		t.Fatalf("password sign-up = %d", got)
	}

	// Next time: straight in, to where they were going, by either provider.
	if got := a.signInWith(t, a.browser(t), oidc.Microsoft, "/account", microsoftPerson(email, "m-"+newUUID(t))); got != "/account" {
		t.Fatalf("returning person went to %q", got)
	}
}

func TestProviderSignInLandsAnExistingPasswordAccount(t *testing.T) {
	a := newSignInApp(t)
	email, sub := "pw-"+newUUID(t)+"@builder.test", "g-"+newUUID(t)
	a.cleanupLogin(t, oidc.Google, sub, email)
	a.browser(t).call(t, http.MethodPost, "/api/signup", body(map[string]any{"email": email, "password": "correct horse battery staple", "accept_terms": true}), http.StatusNoContent, nil)
	b := a.browser(t)
	if got := a.signInWith(t, b, oidc.Google, "", googlePerson(email, sub)); got != "/" {
		t.Fatalf("went to %q", got)
	}
	if got := b.status(t, http.MethodGet, "/api/session", nil); got != http.StatusNoContent && got != http.StatusOK {
		t.Fatalf("session = %d", got)
	}
}

func TestProviderSignInFailuresComeBackAsCodes(t *testing.T) {
	a := newSignInApp(t)
	b := a.browser(t)

	// Cancelled at Google, and a company that must approve SiteWise first.
	location(t, b, "/api/auth/google/start")
	if got := location(t, b, "/api/auth/google/callback?error=access_denied&state=x"); got != "/signin#auth=cancelled&with=google" {
		t.Fatalf("cancel went to %q", got)
	}
	location(t, b, "/api/auth/microsoft/start")
	if got := location(t, b, "/api/auth/microsoft/callback?error=access_denied&error_description=AADSTS90094%3A+admin+approval&state=x"); got != "/signin#auth=approval&with=microsoft" {
		t.Fatalf("approval went to %q", got)
	}

	// A callback with no attempt behind it (another browser, a replay, a
	// forged link) signs nobody in, and the provider is never asked.
	a.google.set(http.StatusOK, googlePerson("x@y.test", "g-x")("whatever"))
	if got := location(t, a.browser(t), "/api/auth/google/callback?code=c&state=s"); got != "/signin#auth=expired&with=google" {
		t.Fatalf("no cookie went to %q", got)
	}
	// The attempt's state must match, and it is spent by the first callback.
	to, _ := url.Parse(location(t, b, "/api/auth/google/start"))
	if got := location(t, b, "/api/auth/google/callback?code=c&state=wrong"); got != "/signin#auth=expired&with=google" {
		t.Fatalf("wrong state went to %q", got)
	}
	if got := location(t, b, "/api/auth/google/callback?code=c&state="+url.QueryEscape(to.Query().Get("state"))); got != "/signin#auth=expired&with=google" {
		t.Fatalf("a spent attempt went to %q", got)
	}

	// An address Google has not confirmed.
	if got := a.signInWith(t, b, oidc.Google, "", func(nonce string) map[string]any {
		c := googlePerson("unconfirmed@y.test", "g-u")(nonce)
		c["email_verified"] = false
		return c
	}); got != "/signin#auth=noemail&with=google" {
		t.Fatalf("unconfirmed went to %q", got)
	}
	// A token from the provider for someone else's app.
	if got := a.signInWith(t, b, oidc.Google, "", func(nonce string) map[string]any {
		c := googlePerson("x@y.test", "g-x")(nonce)
		c["aud"] = "another-app"
		return c
	}); got != "/signin#auth=expired&with=google" {
		t.Fatalf("another app's token went to %q", got)
	}
	// Google down.
	to, _ = url.Parse(location(t, b, "/api/auth/google/start"))
	a.google.set(http.StatusBadGateway, nil)
	if got := location(t, b, "/api/auth/google/callback?code=c&state="+url.QueryEscape(to.Query().Get("state"))); got != "/signin#auth=unavailable&with=google" {
		t.Fatalf("outage went to %q", got)
	}
	// An off-site return address is never followed.
	email, sub := "next-"+newUUID(t)+"@gmail.test", "g-"+newUUID(t)
	a.cleanupLogin(t, oidc.Google, sub, email)
	if got := a.signInWith(t, b, oidc.Google, "//evil.test/x", googlePerson(email, sub)); got != "/signup#welcome" {
		t.Fatalf("went to %q", got)
	}
	var done struct{ Next string }
	b.call(t, http.MethodPost, "/api/auth/welcome", body(map[string]bool{"accept_terms": true}), http.StatusOK, &done)
	if done.Next != "/" {
		t.Fatalf("next %q", done.Next)
	}
}

func TestProviderSignInIsOffWithoutKeys(t *testing.T) {
	a := newApp(t)
	b := a.visitor(t)
	var listed struct{ Providers []string }
	b.getJSON(t, "/api/auth/providers", &listed)
	if len(listed.Providers) != 0 {
		t.Fatalf("providers %v", listed.Providers)
	}
	for _, path := range []string{"/api/auth/google/start", "/api/auth/microsoft/callback?code=c&state=s", "/api/auth/apple/start"} {
		if got := b.status(t, http.MethodGet, path, nil); got != http.StatusNotFound {
			t.Fatalf("%s = %d", path, got)
		}
	}
}

func TestWelcomeNeedsTheSiteOwnOrigin(t *testing.T) {
	a := newSignInApp(t)
	b := a.browser(t)
	email, sub := "origin-"+newUUID(t)+"@gmail.test", "g-"+newUUID(t)
	a.cleanupLogin(t, oidc.Google, sub, email)
	a.signInWith(t, b, oidc.Google, "", googlePerson(email, sub))
	req, _ := http.NewRequest(http.MethodPost, a.url+"/api/auth/welcome", strings.NewReader(`{"accept_terms":true}`))
	req.Header.Set("Origin", "https://evil.test")
	resp, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site Create my account = %d", resp.StatusCode)
	}
}

// "Not you?" forgets the waiting welcome at once: the next person at a
// shared computer cannot finish it.
func TestNotYouForgetsTheWelcome(t *testing.T) {
	a := newSignInApp(t)
	b := a.browser(t)
	email, sub := "notyou-"+newUUID(t)+"@gmail.test", "g-"+newUUID(t)
	a.cleanupLogin(t, oidc.Google, sub, email)
	a.signInWith(t, b, oidc.Google, "", googlePerson(email, sub))
	b.call(t, http.MethodDelete, "/api/auth/welcome", nil, http.StatusNoContent, nil)
	if got := b.status(t, http.MethodPost, "/api/auth/welcome", body(map[string]bool{"accept_terms": true})); got != http.StatusNotFound {
		t.Fatalf("Create my account after Not you = %d", got)
	}
	if _, err := a.store.ProviderSignIn(context.Background(), store.Login{Provider: oidc.Google, Subject: sub, Email: email}, time.Now()); err == nil {
		t.Fatal("an account was made")
	}
}

// The return address is judged as the browser will read it: an encoded or
// dotted way round to the API, another site or the sign-in page goes home.
func TestProviderSignInReturnsOnlyToThisSitesPages(t *testing.T) {
	a := newSignInApp(t)
	email, sub := "next-"+newUUID(t)+"@builder.test", "g-"+newUUID(t)
	a.cleanupLogin(t, oidc.Google, sub, email)
	a.browser(t).call(t, http.MethodPost, "/api/signup", body(map[string]any{"email": email, "password": "correct horse battery staple", "accept_terms": true}), http.StatusNoContent, nil)
	for next, want := range map[string]string{
		"/projects/abc?tab=costs":  "/projects/abc?tab=costs",
		"/projects/../api/session": "/",
		"/%2e%2e/api/session":      "/",
		"/x/%2e%2e/signin":         "/",
		"//evil.test/":             "/",
		`/\evil.test/`:             "/",
		"https://evil.test/":       "/",
		"/signup":                  "/",
		"/api":                     "/",
	} {
		if got := a.signInWith(t, a.browser(t), oidc.Google, next, googlePerson(email, sub)); got != want {
			t.Errorf("next %q went to %q, want %q", next, got, want)
		}
	}
}

// TestProviderSignInBudget holds account_oauth_callback: the callback's own
// work (the cookie, the checks, the sign-in transaction) against a stand-in
// provider that answers at once, so what is timed is SiteWise's share.
func TestProviderSignInBudget(t *testing.T) {
	a := newSignInApp(t)
	email, sub := "budget-"+newUUID(t)+"@gmail.test", "g-"+newUUID(t)
	a.cleanupLogin(t, oidc.Google, sub, email)
	first := a.browser(t)
	a.signInWith(t, first, oidc.Google, "", googlePerson(email, sub))
	first.call(t, http.MethodPost, "/api/auth/welcome", body(map[string]bool{"accept_terms": true}), http.StatusOK, nil)

	var took []time.Duration
	for range 20 {
		b := a.browser(t)
		to, _ := url.Parse(location(t, b, "/api/auth/google/start"))
		a.google.set(http.StatusOK, googlePerson(email, sub)(to.Query().Get("nonce")))
		start := time.Now()
		got := location(t, b, "/api/auth/google/callback?code=c&state="+url.QueryEscape(to.Query().Get("state")))
		took = append(took, time.Since(start))
		if got != "/" {
			t.Fatalf("went to %q", got)
		}
	}
	sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })
	p50, p90 := took[len(took)/2], took[len(took)*9/10]
	if p50 > time.Second || p90 > 2*time.Second {
		t.Fatalf("account_oauth_callback p50 %v p90 %v, budget 1 s / 2 s", p50, p90)
	}
	t.Logf("account_oauth_callback (SiteWise's share) p50 %v p90 %v", p50, p90)
}
