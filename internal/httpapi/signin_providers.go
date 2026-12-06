package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"sitewise/internal/auth"
	"sitewise/internal/oidc"
	"sitewise/internal/store"
)

// Sign in with Google or Microsoft
// (docs/plans/2026-12-06-sign-in-with-google-microsoft.md). The browser
// goes to the provider and back; the server checks what comes back, and a
// new person agrees to the terms on one welcome screen before anything is
// written. None of these routes call Jev or the LLM.
var signInRoutes = map[string]func(http.ResponseWriter, *http.Request, Deps){
	"GET /auth/providers":           getSignInProviders,
	"GET /auth/{provider}/start":    startProviderSignIn,
	"GET /auth/{provider}/callback": finishProviderSignIn,
	"GET /auth/welcome":             getWelcome,
	"POST /auth/welcome":            postWelcome,
	"DELETE /auth/welcome":          dropWelcome,
}

const pathOAuthCallback = "account_oauth_callback"

func init() {
	for pattern := range signInRoutes {
		routePaths[pattern] = pathAccountAuth
	}
	// The callback waits on the provider's token endpoint: its own row.
	routePaths["GET /auth/{provider}/callback"] = pathOAuthCallback
}

const (
	flowCookie    = "sw_oauth"
	welcomeCookie = "sw_welcome"
	// flowLife is how long the provider's page may take: choosing an
	// account, typing a password, a second factor.
	flowLife    = 10 * time.Minute
	welcomeLife = 15 * time.Minute
	// limitOAuthPerIP counts every step of every attempt (start, callback,
	// the welcome read and Create my account), so it is wider than the
	// password routes' limit.
	limitOAuthPerIP = 60
)

func providerFor(w http.ResponseWriter, r *http.Request, deps Deps) *oidc.Provider {
	p := deps.SignIn[r.PathValue("provider")]
	if p == nil {
		http.NotFound(w, r)
	}
	return p
}

func callbackURL(deps Deps, provider string) string {
	return deps.PublicOrigin + "/api/auth/" + provider + "/callback"
}

func oauthAllowed(w http.ResponseWriter, r *http.Request, deps Deps) bool {
	if !deps.limits.allow("oauth-ip:"+clientIP(r), limitOAuthPerIP, limitWindow) {
		tooMany(w)
		return false
	}
	return true
}

// oauthPageAllowed is oauthAllowed for the two steps the browser lands on as
// a page: past the limit it goes back to the sign-in page with a code, never
// to a bare error.
func oauthPageAllowed(w http.ResponseWriter, r *http.Request, deps Deps, provider string) bool {
	if !deps.limits.allow("oauth-ip:"+clientIP(r), limitOAuthPerIP, limitWindow) {
		signInFailed(w, r, provider, "busy")
		return false
	}
	return true
}

// getSignInProviders lists the buttons the sign-in page shows, in a fixed order.
func getSignInProviders(w http.ResponseWriter, _ *http.Request, deps Deps) {
	names := make([]string, 0, len(deps.SignIn))
	for name := range deps.SignIn {
		names = append(names, name)
	}
	sort.Strings(names)
	writeJSON(w, http.StatusOK, map[string]any{"providers": names})
}

// flowState is the sign-in attempt the browser carries to the provider and
// back, in an HttpOnly cookie no other site can set.
type flowState struct {
	Provider string `json:"p"`
	oidc.Flow
	Next string `json:"x"`
}

func startProviderSignIn(w http.ResponseWriter, r *http.Request, deps Deps) {
	p := providerFor(w, r, deps)
	if p == nil || !oauthPageAllowed(w, r, deps, p.Name) {
		return
	}
	flow, err := oidc.NewFlow()
	if err != nil {
		http.Error(w, "sign in failed", http.StatusInternalServerError)
		return
	}
	raw, _ := json.Marshal(flowState{Provider: p.Name, Flow: flow, Next: safeNext(r.URL.Query().Get("next"))})
	setAuthCookie(w, deps, flowCookie, base64.RawURLEncoding.EncodeToString(raw), flowLife)
	http.Redirect(w, r, p.AuthURL(flow, callbackURL(deps, p.Name)), http.StatusFound)
}

func finishProviderSignIn(w http.ResponseWriter, r *http.Request, deps Deps) {
	p := providerFor(w, r, deps)
	if p == nil || !oauthPageAllowed(w, r, deps, p.Name) {
		return
	}
	// The attempt is spent whatever happens next.
	flow, haveFlow := readFlow(r)
	setAuthCookie(w, deps, flowCookie, "", -1)
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		signInFailed(w, r, p.Name, providerErrorCode(e, q.Get("error_description")))
		return
	}
	if !haveFlow || flow.Provider != p.Name || subtle.ConstantTimeCompare([]byte(flow.State), []byte(q.Get("state"))) != 1 {
		signInFailed(w, r, p.Name, "expired")
		return
	}
	code := q.Get("code")
	if code == "" || len(code) > 4096 {
		signInFailed(w, r, p.Name, "failed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	id, err := p.Exchange(ctx, code, flow.Flow, callbackURL(deps, p.Name), time.Now())
	switch {
	case errors.Is(err, oidc.ErrNoEmail):
		signInFailed(w, r, p.Name, "noemail")
		return
	case errors.Is(err, oidc.ErrToken):
		deps.Log.Printf("sign in with %s: %v", p.Name, err)
		signInFailed(w, r, p.Name, "expired")
		return
	case err != nil:
		deps.Log.Printf("sign in with %s: %v", p.Name, err)
		signInFailed(w, r, p.Name, "unavailable")
		return
	}
	login := store.Login{Provider: id.Provider, Subject: id.Subject, Email: id.Email}
	session, err := deps.Store.ProviderSignIn(ctx, login, time.Now())
	switch {
	case err == nil:
		setSessionCookie(w, deps, session.ID)
		http.Redirect(w, r, flow.Next, http.StatusFound)
	case errors.Is(err, store.ErrNoAccount):
		token, err := deps.welcomes.put(welcome{Login: login, Name: id.Name, Next: flow.Next}, time.Now())
		if err != nil {
			signInFailed(w, r, p.Name, "failed")
			return
		}
		setAuthCookie(w, deps, welcomeCookie, token, welcomeLife)
		http.Redirect(w, r, "/signup#welcome", http.StatusFound)
	default:
		if code := storeErrorCode(err); code != "failed" {
			signInFailed(w, r, p.Name, code)
			return
		}
		deps.Log.Printf("sign in with %s: %v", p.Name, err)
		signInFailed(w, r, p.Name, "failed")
	}
}

// providerErrorCode turns what the provider sent back into one of the
// sign-in page's own codes; the provider's words are never shown.
func providerErrorCode(e, description string) string {
	// AADSTS65001: consent not given; 90094 and 90095: an administrator
	// must approve the app for the company.
	if e == "consent_required" || strings.Contains(description, "AADSTS90094") || strings.Contains(description, "AADSTS90095") || strings.Contains(description, "AADSTS65001") {
		return "approval"
	}
	if e == "access_denied" || e == "interaction_required" || e == "login_required" {
		return "cancelled"
	}
	return "failed"
}

func storeErrorCode(err error) string {
	switch {
	case errors.Is(err, store.ErrOrgSuspended):
		return "suspended"
	case errors.Is(err, store.ErrLoginTaken):
		return "taken"
	case errors.Is(err, store.ErrUnconfirmedAccount):
		return "unconfirmed"
	}
	return "failed"
}

// signInFailed sends the browser back to the sign-in page with a code, which
// the page turns into one plain sentence.
func signInFailed(w http.ResponseWriter, r *http.Request, provider, code string) {
	http.Redirect(w, r, "/signin#auth="+code+"&with="+provider, http.StatusFound)
}

func readFlow(r *http.Request) (flowState, bool) {
	c, err := r.Cookie(flowCookie)
	if err != nil || c.Value == "" || len(c.Value) > 2048 {
		return flowState{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return flowState{}, false
	}
	var f flowState
	if json.Unmarshal(raw, &f) != nil || f.State == "" || f.Nonce == "" || f.Verifier == "" {
		return flowState{}, false
	}
	f.Next = safeNext(f.Next)
	return f, true
}

// safeNext keeps a return address only when it is a page of this site; the
// sign-in pages themselves go home. The path is judged as the browser will
// read it: decoded, with any dot segments resolved.
func safeNext(next string) string {
	if len(next) > 512 || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	clean := path.Clean(u.Path)
	if clean == "/api" || strings.HasPrefix(clean, "/api/") || clean == "/signin" || clean == "/signup" ||
		strings.HasPrefix(clean, "//") || strings.ContainsAny(u.Path, "\\\r\n\t") {
		return "/"
	}
	return next
}

// setAuthCookie sets or (with a negative life) clears one of the two sign-in
// cookies. They ride only to /api/auth/, and Lax lets them come back on the
// provider's top-level redirect.
func setAuthCookie(w http.ResponseWriter, deps Deps, name, value string, life time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: "/api/auth/", HttpOnly: true, Secure: deps.SecureCookie, SameSite: http.SameSiteLaxMode}
	if life < 0 {
		c.MaxAge = -1
	} else {
		c.MaxAge = int(life / time.Second)
	}
	http.SetCookie(w, c)
}

// getWelcome shows a new person who the provider says they are, before they
// agree to anything.
func getWelcome(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !oauthAllowed(w, r, deps) {
		return
	}
	pending, ok := deps.welcomes.get(welcomeToken(r), time.Now())
	if !ok {
		http.Error(w, msgWelcomeGone, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"email": pending.Login.Email, "name": pending.Name, "provider": pending.Login.Provider})
}

const msgWelcomeGone = "That sign-in has expired. Choose Continue with Google or Continue with Microsoft again."

// postWelcome is the new person's Create my account: the org, the owner, the
// link and the session in one transaction.
func postWelcome(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	if !oauthAllowed(w, r, deps) {
		return
	}
	var body struct {
		AcceptTerms bool `json:"accept_terms"`
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !body.AcceptTerms {
		http.Error(w, msgAcceptTerms, http.StatusBadRequest)
		return
	}
	token := welcomeToken(r)
	pending, ok := deps.welcomes.get(token, time.Now())
	if !ok {
		http.Error(w, msgWelcomeGone, http.StatusNotFound)
		return
	}
	session, err := deps.Store.CreateProviderAccount(r.Context(), pending.Login, TermsVersion, time.Now())
	if err != nil {
		switch storeErrorCode(err) {
		case "suspended":
			http.Error(w, "This account is suspended. Contact SiteWise to restore it.", http.StatusForbidden)
		case "taken":
			http.Error(w, "That email address already signs in with a different account. Sign in with that one, or with your email and password.", http.StatusConflict)
		case "unconfirmed":
			http.Error(w, msgUnconfirmed, http.StatusConflict)
		default:
			deps.Log.Printf("welcome: %v", err)
			http.Error(w, "sign up failed", http.StatusInternalServerError)
		}
		return
	}
	deps.welcomes.drop(token)
	setAuthCookie(w, deps, welcomeCookie, "", -1)
	setSessionCookie(w, deps, session.ID)
	writeJSON(w, http.StatusOK, map[string]string{"next": pending.Next})
}

const msgUnconfirmed = "This email address already has a SiteWise account that was never confirmed. Sign in with its password, or contact SiteWise and we'll sort it out."

// dropWelcome is "Not you?": the waiting welcome goes at once, so the next
// person at a shared computer cannot finish it.
func dropWelcome(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	if token := welcomeToken(r); token != "" {
		deps.welcomes.drop(token)
	}
	setAuthCookie(w, deps, welcomeCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func welcomeToken(r *http.Request) string {
	c, err := r.Cookie(welcomeCookie)
	if err != nil || len(c.Value) > 128 {
		return ""
	}
	return c.Value
}

// welcome is a new person the provider confirmed, waiting for them to agree
// to the terms. It is kept in memory: one process serves every request, and
// a restart only means clicking the button again.
type welcome struct {
	Login   store.Login
	Name    string
	Next    string
	expires time.Time
}

type welcomes struct {
	mu      sync.Mutex
	pending map[string]welcome
}

// welcomesCap bounds the map: a flood of sign-ins can neither grow it without
// bound nor make one request scan all of it.
const welcomesCap = 10_000

func newWelcomes() *welcomes { return &welcomes{pending: map[string]welcome{}} }

// put keeps a welcome behind a fresh token; only its hash is a key, so the
// map never holds a usable token.
func (ws *welcomes) put(wl welcome, now time.Time) (string, error) {
	raw, hash, err := auth.NewToken()
	if err != nil {
		return "", err
	}
	wl.expires = now.Add(welcomeLife)
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if len(ws.pending) >= welcomesCap {
		dropped := 0
		for k, v := range ws.pending {
			if dropped >= 1_000 {
				break
			}
			if now.After(v.expires) || len(ws.pending) >= welcomesCap {
				delete(ws.pending, k)
				dropped++
			}
		}
	}
	ws.pending[hex.EncodeToString(hash)] = wl
	return raw, nil
}

func (ws *welcomes) get(token string, now time.Time) (welcome, bool) {
	if token == "" {
		return welcome{}, false
	}
	key := welcomeKey(token)
	ws.mu.Lock()
	defer ws.mu.Unlock()
	wl, ok := ws.pending[key]
	if !ok || now.After(wl.expires) {
		delete(ws.pending, key)
		return welcome{}, false
	}
	return wl, true
}

func (ws *welcomes) drop(token string) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	delete(ws.pending, welcomeKey(token))
}

func welcomeKey(token string) string {
	return hex.EncodeToString(auth.HashToken(strings.TrimSpace(token)))
}
