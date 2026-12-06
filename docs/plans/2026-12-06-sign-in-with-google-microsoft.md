# Sign in with Google or Microsoft

Owner, 6 December 2026: "make this as easy as possible for the user … sign in
with Google and also sign in with Microsoft … make the whole process
delightful, seamless, and as simple as possible." Apple, LinkedIn and
Facebook were considered and left out (owner agreed): SiteWise is a website
for building firms, Apple's private relay addresses break mail to parties,
and nobody signs in to work software with LinkedIn or Facebook.

**Lane C** (login). No new dependency: Go's standard library does the
OpenID Connect code flow.

## User outcome

On the sign-in and sign-up pages, above the email form, two buttons:
**Continue with Google** and **Continue with Microsoft**. One click, the
provider's own account chooser, and the person is in SiteWise where they
were going. Someone new sees one screen, "Welcome to SiteWise", with the
address the provider confirmed and the terms tick, then **Create my
account**. Email and password stay as they are.

Why it serves the product: time-to-decision starts at sign-up; no password
to make or forget.

## How it works

1. **Start** (`GET /api/auth/{google|microsoft}/start?next=/path`): a fresh
   state, nonce and PKCE verifier go in a ten-minute HttpOnly cookie
   (`sw_oauth`, SameSite=Lax, path `/api/auth/`); the browser goes to the
   provider with `prompt=select_account`, scopes `openid email profile`.
2. **Callback** (`GET /api/auth/{provider}/callback`): the state must match
   the cookie, which is cleared. The code is exchanged at the provider's
   token endpoint (one HTTPS call, 10 s timeout, PKCE and the client
   secret). The ID token comes straight from the token endpoint over TLS,
   so its signature is not checked; TLS stands in for it, as OpenID Connect
   Core 1.0 §3.1.3.7 step 6 allows. The token request follows no
   redirect. Checked: issuer, audience, expiry, nonce, and a confirmed
   email. Google: `email_verified`. Microsoft: a personal account's address
   is Microsoft's own; a work account's counts only when the optional claim
   `xms_edov` says the company owns the address's domain, because a
   company's administrator can type any address on a user (nOAuth).
3. **Who it is**, in one transaction under an advisory lock on the email
   (`store.ProviderSignIn`):
   - the provider identity is already linked (`user_logins`, migration
     105): that user;
   - a link whose membership is gone (the person was removed from that
     team) is deleted, and the person is found by email like anyone else;
   - else the account that signs in with that email: linked now. If that
     account has a password but never confirmed its address, someone else
     may have made it with the owner's address. While it holds nothing but
     its maker (one member, no project, no open invite) the provider's
     confirmation takes it over: the password is removed, every session
     ended and every reset link spent. If it holds more, it is refused
     ("never confirmed": sign in with its password, or ask SiteWise), so a
     stranger's team is never handed over. "Forgot password?" sends a link
     to someone who signs in with Google or Microsoft too, so they can add
     a password;
   - the email's account is already linked to a *different* identity of the
     same provider: refused ("That email is already used with another
     Google account");
   - a suspended organisation: refused, as password sign-in refuses it;
   - nobody: a new person.
4. **A new person**: the confirmed identity waits in memory for 15 minutes
   behind a single-use HttpOnly cookie (`sw_welcome`); the page shows
   "Welcome to SiteWise" (`GET /api/auth/welcome`), and **Create my
   account** (`POST /api/auth/welcome`, terms required) makes the org, the
   owner (email confirmed, no password), the link and the session in one
   transaction (`store.CreateProviderAccount`). Nothing is written before
   the person agrees. A restart drops a waiting welcome; the person clicks
   the button again. "Not you?" (`DELETE /api/auth/welcome`) forgets it
   at once.
5. **Errors** come back to `/signin#auth=<code>`; the page shows one plain
   sentence per code (cancelled, the company must approve SiteWise, no
   confirmed email, the link expired, the provider did not answer,
   suspended, another account, an unconfirmed account in use, too many
   attempts). No provider text is ever shown.

Password sign-up for an email that already signs in with Google or
Microsoft is refused as "already exists", so one address is one account;
so are a team invite to it and accepting an invite sent before it linked.
Removing someone from a team deletes their links.

A button shows only when its client id and secret are set
(`SITEWISE_GOOGLE_CLIENT_ID`/`_SECRET`, `SITEWISE_MICROSOFT_CLIENT_ID`/
`_SECRET`); unset, its routes answer 404. The redirect address is
`SITEWISE_PUBLIC_ORIGIN` + `/api/auth/{provider}/callback`, registered with
each provider for `https://sitewise.au` and `http://localhost:8080`.

None of it calls Jev or the LLM; chat has no operation for it.

## Budget

`account_auth` (p50 ≤ 500 ms, p90 ≤ 1 s) for start, the welcome read and
Create my account. The callback is its own row, `account_oauth_callback`
(p50 ≤ 1 s, p90 ≤ 2 s): it includes one token exchange with Google or
Microsoft, which SiteWise does not control.

## Out of scope

Accepting a team invite or an outside party's link with Google or
Microsoft (both keep their emailed link and password); linking or unlinking
a provider from the Account page; Apple; passkeys; Microsoft's verified
publisher badge (owner's Partner Center step, after this is live).

## Edge cases

Cancelled at the provider; the company's administrator must approve
SiteWise (Microsoft `consent_required` or AADSTS65001/90094); a stale or
missing state cookie (back button, two tabs, cookies blocked); a reused
code; a provider down or slow; a token for another app, expired, wrong
issuer or wrong nonce; no email or an unconfirmed one; a `next` that
points off-site or round to the API or the sign-in pages, decoded and with
dot segments resolved (only a same-site page is kept); a suspended org; two
callbacks for one new email at once (the advisory lock makes one account);
more than 60 steps from one address in 15 minutes (back to the sign-in
page with "too many attempts").
