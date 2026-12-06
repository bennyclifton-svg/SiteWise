// Package oidc signs a person in with Google or Microsoft: the OpenID
// Connect authorization code flow with PKCE, done with the standard library
// (docs/plans/2026-12-06-sign-in-with-google-microsoft.md).
//
// The ID token is taken straight from the provider's token endpoint over
// TLS, so its signature is not checked: OpenID Connect Core 1.0 §3.1.3.7
// step 6 lets TLS server validation stand in for it in this flow. Every
// other claim that says who the person is and that the token is ours is
// checked here.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Provider names. They are also the path segment of each route.
const (
	Google    = "google"
	Microsoft = "microsoft"
)

// Microsoft's tenant for personal accounts (Outlook, Hotmail, Live), whose
// addresses Microsoft itself confirmed when the account was made.
const microsoftPersonalTenant = "9188040d-6c67-4c5b-b112-36a304b66dad"

// Errors a caller tells apart. Each maps to one plain sentence for the person.
var (
	// ErrNoEmail means the provider gave no confirmed email address.
	ErrNoEmail = errors.New("no confirmed email")
	// ErrToken means the token was not a good one for this app.
	ErrToken = errors.New("token rejected")
)

// Provider is one sign-in provider as this app is registered with it.
type Provider struct {
	Name         string
	ClientID     string
	clientSecret string
	authURL      string
	tokenURL     string
	client       *http.Client
}

// New returns the provider with its fixed endpoints. Only tests replace them
// (SetEndpoints), so a setting can never point sign-in at another host.
func New(name, clientID, clientSecret string) (*Provider, error) {
	p := &Provider{Name: name, ClientID: strings.TrimSpace(clientID), clientSecret: strings.TrimSpace(clientSecret), client: &http.Client{
		Timeout: 10 * time.Second,
		// The token endpoint answers itself; a redirect would carry the
		// code and secret somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	switch name {
	case Google:
		p.authURL, p.tokenURL = "https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token"
	case Microsoft:
		// "common" admits work and school accounts from any company and
		// personal Microsoft accounts.
		p.authURL, p.tokenURL = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize", "https://login.microsoftonline.com/common/oauth2/v2.0/token"
	default:
		return nil, fmt.Errorf("unknown sign-in provider %q", name)
	}
	if p.ClientID == "" || p.clientSecret == "" {
		return nil, fmt.Errorf("%s sign-in needs a client id and secret", name)
	}
	return p, nil
}

// SetEndpoints points the provider at a stand-in. Tests only.
func (p *Provider) SetEndpoints(authURL, tokenURL string, client *http.Client) {
	p.authURL, p.tokenURL = authURL, tokenURL
	if client != nil {
		p.client = client
	}
}

// Flow is what one sign-in attempt keeps between start and callback.
type Flow struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
}

// NewFlow makes a fresh state, nonce and PKCE verifier.
func NewFlow() (Flow, error) {
	var f Flow
	for _, dst := range []*string{&f.State, &f.Nonce, &f.Verifier} {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return Flow{}, err
		}
		*dst = base64.RawURLEncoding.EncodeToString(b)
	}
	return f, nil
}

// AuthURL is where the browser goes to sign in. The account chooser is
// always shown, so nobody lands in SiteWise as whichever account their
// browser happened to be signed in to.
func (p *Provider) AuthURL(f Flow, redirect string) string {
	sum := sha256.Sum256([]byte(f.Verifier))
	q := url.Values{
		"client_id":             {p.ClientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {"openid email profile"},
		"state":                 {f.State},
		"nonce":                 {f.Nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"prompt":                {"select_account"},
	}
	return p.authURL + "?" + q.Encode()
}

// Identity is who the provider says signed in.
type Identity struct {
	Provider string
	// Subject is the provider's own stable id for the person in this app.
	Subject string
	// Email is confirmed by the provider and lower-cased.
	Email string
	Name  string
}

// Exchange trades the code for the ID token and checks it.
func (p *Provider) Exchange(ctx context.Context, code string, f Flow, redirect string, now time.Time) (Identity, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"client_id":     {p.ClientID},
		"client_secret": {p.clientSecret},
		"code_verifier": {f.Verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Identity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return Identity{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return Identity{}, err
	}
	if resp.StatusCode != http.StatusOK {
		// A spent or forged code is the person's problem, not an outage.
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
			return Identity{}, fmt.Errorf("%w: token endpoint %d", ErrToken, resp.StatusCode)
		}
		return Identity{}, fmt.Errorf("%s token endpoint answered %d", p.Name, resp.StatusCode)
	}
	var tok struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.IDToken == "" {
		return Identity{}, fmt.Errorf("%w: no id_token", ErrToken)
	}
	c, err := decodeClaims(tok.IDToken)
	if err != nil {
		return Identity{}, err
	}
	return p.check(c, f.Nonce, now)
}

// claims are the ID token fields SiteWise reads.
type claims struct {
	Iss   string   `json:"iss"`
	Aud   audience `json:"aud"`
	Sub   string   `json:"sub"`
	Exp   int64    `json:"exp"`
	Iat   int64    `json:"iat"`
	Nonce string   `json:"nonce"`
	Email string   `json:"email"`
	// Google sends a boolean; some providers send the string "true".
	EmailVerified json.RawMessage `json:"email_verified"`
	Name          string          `json:"name"`
	// Tid is Microsoft's tenant: the company, or the personal-account tenant.
	Tid string `json:"tid"`
	// Edov is Microsoft's optional claim xms_edov: the company has verified
	// that it owns the email's domain.
	Edov json.RawMessage `json:"xms_edov"`
}

// audience is one string or a list of them.
type audience []string

func (a *audience) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*a = audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

func decodeClaims(jwt string) (claims, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return claims{}, fmt.Errorf("%w: not a JWT", ErrToken)
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return claims{}, fmt.Errorf("%w: payload: %v", ErrToken, err)
	}
	var c claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return claims{}, fmt.Errorf("%w: claims: %v", ErrToken, err)
	}
	return c, nil
}

// clockSkew allows for a provider's clock a little ahead of or behind ours.
const clockSkew = 5 * time.Minute

func (p *Provider) check(c claims, nonce string, now time.Time) (Identity, error) {
	if !p.issuerOK(c) {
		return Identity{}, fmt.Errorf("%w: issuer %q", ErrToken, c.Iss)
	}
	ours := false
	for _, a := range c.Aud {
		ours = ours || a == p.ClientID
	}
	if !ours {
		return Identity{}, fmt.Errorf("%w: audience", ErrToken)
	}
	if c.Exp == 0 || now.After(time.Unix(c.Exp, 0).Add(clockSkew)) {
		return Identity{}, fmt.Errorf("%w: expired", ErrToken)
	}
	if c.Iat != 0 && time.Unix(c.Iat, 0).After(now.Add(clockSkew)) {
		return Identity{}, fmt.Errorf("%w: issued in the future", ErrToken)
	}
	if c.Nonce == "" || c.Nonce != nonce {
		return Identity{}, fmt.Errorf("%w: nonce", ErrToken)
	}
	if c.Sub == "" {
		return Identity{}, fmt.Errorf("%w: no subject", ErrToken)
	}
	email := strings.ToLower(strings.TrimSpace(c.Email))
	if email == "" || !strings.Contains(email, "@") || !p.emailConfirmed(c) {
		return Identity{}, ErrNoEmail
	}
	return Identity{Provider: p.Name, Subject: c.Sub, Email: email, Name: strings.TrimSpace(c.Name)}, nil
}

func (p *Provider) issuerOK(c claims) bool {
	switch p.Name {
	case Google:
		return c.Iss == "https://accounts.google.com" || c.Iss == "accounts.google.com"
	case Microsoft:
		// "common" answers from the person's own tenant; the issuer must
		// name the same tenant the token does.
		return c.Tid != "" && c.Iss == "https://login.microsoftonline.com/"+c.Tid+"/v2.0"
	}
	return false
}

// emailConfirmed: Google says so itself. For Microsoft, a personal
// account's address was confirmed by Microsoft when it was made; a work or
// school account's address is only as good as the company's claim to its
// domain, so it needs xms_edov (the domain owner verified), which the app
// registration asks for as an optional ID token claim. Without it, anyone's
// company directory could name anyone's address ("nOAuth").
func (p *Provider) emailConfirmed(c claims) bool {
	switch p.Name {
	case Google:
		return truthy(c.EmailVerified)
	case Microsoft:
		return c.Tid == microsoftPersonalTenant || truthy(c.Edov)
	}
	return false
}

// truthy reads a claim sent as true, "true" or 1.
func truthy(raw json.RawMessage) bool {
	v := strings.ToLower(strings.Trim(strings.TrimSpace(string(raw)), `"`))
	return v == "true" || v == "1"
}
