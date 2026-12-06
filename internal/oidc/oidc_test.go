package oidc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func jwt(t *testing.T, c map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"RS256"}`)) + "." + enc(raw) + ".sig"
}

// standIn answers the token endpoint with the given claims and records the
// form it was sent.
func standIn(t *testing.T, p *Provider, status int, c map[string]any) *url.Values {
	t.Helper()
	got := &url.Values{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		*got = r.PostForm
		w.WriteHeader(status)
		if c != nil {
			_ = json.NewEncoder(w).Encode(map[string]string{"id_token": jwt(t, c)})
		}
	}))
	t.Cleanup(srv.Close)
	p.SetEndpoints("https://provider.test/auth", srv.URL, srv.Client())
	return got
}

func googleClaims(f Flow) map[string]any {
	return map[string]any{
		"iss": "https://accounts.google.com", "aud": "google-client", "sub": "g-123",
		"exp": now.Add(time.Hour).Unix(), "iat": now.Unix(), "nonce": f.Nonce,
		"email": "Benny@Example.com", "email_verified": true, "name": "Benny Clifton",
	}
}

func microsoftClaims(f Flow) map[string]any {
	tid := "72f988bf-86f1-41af-91ab-2d7cd011db47"
	return map[string]any{
		"iss": "https://login.microsoftonline.com/" + tid + "/v2.0", "tid": tid,
		"aud": "ms-client", "sub": "m-456", "exp": now.Add(time.Hour).Unix(),
		"nonce": f.Nonce, "email": "pm@builder.com.au", "name": "Pat Manager", "xms_edov": true,
	}
}

func provider(t *testing.T, name, id string) *Provider {
	t.Helper()
	p, err := New(name, id, "secret")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGoogleSignIn(t *testing.T) {
	p := provider(t, Google, "google-client")
	f, err := NewFlow()
	if err != nil {
		t.Fatal(err)
	}
	sent := standIn(t, p, http.StatusOK, googleClaims(f))
	id, err := p.Exchange(context.Background(), "the-code", f, "https://sitewise.au/api/auth/google/callback", now)
	if err != nil {
		t.Fatal(err)
	}
	if id != (Identity{Provider: Google, Subject: "g-123", Email: "benny@example.com", Name: "Benny Clifton"}) {
		t.Fatalf("identity = %+v", id)
	}
	// PKCE and the app's own secret go to the token endpoint, never the browser.
	if sent.Get("code_verifier") != f.Verifier || sent.Get("client_secret") != "secret" || sent.Get("code") != "the-code" {
		t.Fatalf("token request = %v", *sent)
	}
}

func TestMicrosoftSignIn(t *testing.T) {
	p := provider(t, Microsoft, "ms-client")
	f, _ := NewFlow()
	standIn(t, p, http.StatusOK, microsoftClaims(f))
	id, err := p.Exchange(context.Background(), "c", f, "r", now)
	if err != nil {
		t.Fatal(err)
	}
	if id.Email != "pm@builder.com.au" || id.Subject != "m-456" || id.Provider != Microsoft {
		t.Fatalf("identity = %+v", id)
	}
}

func TestAuthURLCarriesTheChallengeNotTheVerifier(t *testing.T) {
	p := provider(t, Google, "google-client")
	f, _ := NewFlow()
	u, err := url.Parse(p.AuthURL(f, "https://sitewise.au/api/auth/google/callback"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "accounts.google.com" || q.Get("state") != f.State || q.Get("nonce") != f.Nonce ||
		q.Get("code_challenge_method") != "S256" || q.Get("prompt") != "select_account" || q.Get("scope") != "openid email profile" {
		t.Fatalf("auth url = %s", u)
	}
	if strings.Contains(u.String(), f.Verifier) || strings.Contains(u.String(), "secret") {
		t.Fatal("the verifier or the secret is in the browser's address")
	}
}

func TestBadTokensAreRefused(t *testing.T) {
	cases := map[string]func(map[string]any){
		"another app":          func(c map[string]any) { c["aud"] = "someone-else" },
		"another issuer":       func(c map[string]any) { c["iss"] = "https://evil.test" },
		"expired":              func(c map[string]any) { c["exp"] = now.Add(-time.Hour).Unix() },
		"issued in the future": func(c map[string]any) { c["iat"] = now.Add(time.Hour).Unix() },
		"replayed nonce":       func(c map[string]any) { c["nonce"] = "an-old-one" },
		"no subject":           func(c map[string]any) { c["sub"] = "" },
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			p := provider(t, Google, "google-client")
			f, _ := NewFlow()
			c := googleClaims(f)
			spoil(c)
			standIn(t, p, http.StatusOK, c)
			if _, err := p.Exchange(context.Background(), "c", f, "r", now); !errors.Is(err, ErrToken) {
				t.Fatalf("err = %v, want ErrToken", err)
			}
		})
	}
}

func TestAnUnconfirmedEmailIsNotAnIdentity(t *testing.T) {
	for name, spoil := range map[string]func(map[string]any){
		"google unverified":   func(c map[string]any) { c["email_verified"] = false },
		"google no flag":      func(c map[string]any) { delete(c, "email_verified") },
		"no email":            func(c map[string]any) { delete(c, "email") },
		"not an address":      func(c map[string]any) { c["email"] = "benny" },
		"string true is fine": nil,
	} {
		t.Run(name, func(t *testing.T) {
			p := provider(t, Google, "google-client")
			f, _ := NewFlow()
			c := googleClaims(f)
			if spoil == nil {
				c["email_verified"] = "true"
				standIn(t, p, http.StatusOK, c)
				if _, err := p.Exchange(context.Background(), "c", f, "r", now); err != nil {
					t.Fatal(err)
				}
				return
			}
			spoil(c)
			standIn(t, p, http.StatusOK, c)
			if _, err := p.Exchange(context.Background(), "c", f, "r", now); !errors.Is(err, ErrNoEmail) {
				t.Fatalf("err = %v, want ErrNoEmail", err)
			}
		})
	}
}

// A work account's address counts only when the company owns its domain
// (xms_edov); a personal account's address is Microsoft's own.
func TestMicrosoftWorkEmailNeedsTheDomainOwner(t *testing.T) {
	cases := map[string]struct {
		spoil func(map[string]any)
		want  error
	}{
		"work, domain verified":     {func(map[string]any) {}, nil},
		"work, verified as 1":       {func(c map[string]any) { c["xms_edov"] = 1 }, nil},
		"work, no flag":             {func(c map[string]any) { delete(c, "xms_edov") }, ErrNoEmail},
		"work, domain not verified": {func(c map[string]any) { c["xms_edov"] = false }, ErrNoEmail},
		"personal, no flag needed": {func(c map[string]any) {
			delete(c, "xms_edov")
			c["tid"] = "9188040d-6c67-4c5b-b112-36a304b66dad"
			c["iss"] = "https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0"
		}, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := provider(t, Microsoft, "ms-client")
			f, _ := NewFlow()
			c := microsoftClaims(f)
			tc.spoil(c)
			standIn(t, p, http.StatusOK, c)
			if _, err := p.Exchange(context.Background(), "c", f, "r", now); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestTheTokenEndpointIsNotFollowedElsewhere(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the token request followed a redirect")
	}))
	t.Cleanup(elsewhere.Close)
	redirecting := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusTemporaryRedirect))
	t.Cleanup(redirecting.Close)
	p := provider(t, Google, "google-client")
	p.SetEndpoints("https://provider.test/auth", redirecting.URL, nil)
	f, _ := NewFlow()
	if _, err := p.Exchange(context.Background(), "c", f, "r", now); err == nil {
		t.Fatal("a redirect was taken as an answer")
	}
}

func TestMicrosoftIssuerMustNameTheTokensTenant(t *testing.T) {
	p := provider(t, Microsoft, "ms-client")
	f, _ := NewFlow()
	c := microsoftClaims(f)
	c["iss"] = "https://login.microsoftonline.com/another-tenant/v2.0"
	standIn(t, p, http.StatusOK, c)
	if _, err := p.Exchange(context.Background(), "c", f, "r", now); !errors.Is(err, ErrToken) {
		t.Fatalf("err = %v", err)
	}
}

func TestASpentCodeIsTheTokensFaultAnOutageIsNot(t *testing.T) {
	p := provider(t, Google, "google-client")
	f, _ := NewFlow()
	standIn(t, p, http.StatusBadRequest, nil)
	if _, err := p.Exchange(context.Background(), "c", f, "r", now); !errors.Is(err, ErrToken) {
		t.Fatalf("400: err = %v", err)
	}
	standIn(t, p, http.StatusBadGateway, nil)
	if _, err := p.Exchange(context.Background(), "c", f, "r", now); err == nil || errors.Is(err, ErrToken) {
		t.Fatalf("502: err = %v", err)
	}
}

func TestNewNeedsKnownProviderAndBothKeys(t *testing.T) {
	if _, err := New("apple", "a", "b"); err == nil {
		t.Fatal("an unknown provider was accepted")
	}
	if _, err := New(Google, "id", " "); err == nil {
		t.Fatal("a blank secret was accepted")
	}
}
