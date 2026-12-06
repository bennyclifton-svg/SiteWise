// Sign in, create an account, reset a forgotten password, or accept a team
// invite. One panel; reset and invite links land here with their token in
// the fragment, which is read once and removed from the address bar. Signing
// in and creating an account also offer Google and Microsoft: one click to
// the provider and back, and a new person agrees to the terms on one welcome
// screen (docs/plans/2026-12-06-sign-in-with-google-microsoft.md). It wears
// the Trace frame every page outside a project wears (web/DESIGN.md): the logo
// bar on the drafting table, one sheet, the title under the perspex. Its
// bar and footer match the pricing and legal pages (public/legal/legal.css).

import { useEffect, useState, type FormEvent } from "react";
import { Pending } from "./Activity";
import { api, ApiError, type SignInProvider } from "./api";
import { LegalLinks } from "./LegalLinks";
import { TraceBand } from "./TracePage";
import { Wordmark } from "./Wordmark";

type Mode = "signin" | "signup" | "forgot" | "sent" | "reset" | "invite" | "welcome";

function takeToken(key: "reset" | "invite"): string {
  const m = location.hash.match(new RegExp(`${key}=([0-9a-fA-F]+)`));
  if (!m) return "";
  history.replaceState(null, "", location.pathname + location.search);
  return m[1];
}

const providerNames: Record<SignInProvider, string> = { google: "Google", microsoft: "Microsoft" };

// The server sends a sign-in that did not finish back as a code; each is one
// plain sentence here, and the provider's own words are never shown.
function providerMessage(code: string, provider: string): string {
  const name = Object.hasOwn(providerNames, provider) ? providerNames[provider as SignInProvider] : "the provider";
  switch (code) {
    case "cancelled": return `Signing in with ${name} didn't finish. Choose an option below to try again.`;
    case "approval": return `Your organisation needs to approve SiteWise before you can use your work ${name} account. Ask your IT administrator to approve it, or sign in another way below for now.`;
    case "noemail": return `${name} didn't share a confirmed email address for that account, so SiteWise can't use it. Try another account or another option below.`;
    case "expired": return "That sign-in took too long or was already used. Please try again.";
    case "unavailable": return `${name} didn't respond. Please try again in a moment.`;
    case "suspended": return "This account is suspended. Contact SiteWise to restore it.";
    case "taken": return `That email address already signs in with a different ${name} account. Use that one, or your email and password.`;
    case "unconfirmed": return "This email address already has a SiteWise account that was never confirmed. Sign in with its password, or contact SiteWise and we'll sort it out.";
    case "busy": return "There have been a lot of sign-in attempts from here. Please wait a few minutes and try again.";
    default: return `Something went wrong signing in with ${name}. Please try again.`;
  }
}

// takeProviderResult reads what the sign-in route left in the fragment
// (#auth=<code>&with=<provider>, or #welcome) once, and clears it.
function takeProviderResult(): { welcome: boolean; message: string } {
  const hash = location.hash.replace(/^#/, "");
  if (hash !== "welcome" && !hash.startsWith("auth=")) return { welcome: false, message: "" };
  history.replaceState(null, "", location.pathname + location.search);
  if (hash === "welcome") return { welcome: true, message: "" };
  const q = new URLSearchParams(hash);
  return { welcome: false, message: providerMessage(q.get("auth") ?? "", q.get("with") ?? "") };
}

// Where to come back to after the provider: the page that asked for a
// sign-in, unless that page is the sign-in page itself.
function returnPath(): string {
  const here = location.pathname + location.search;
  return /^\/(sign(in|up)\/?)?$/.test(location.pathname) ? "/" : here;
}

function firstName(name: string): string {
  return name.trim().split(/\s+/)[0] ?? "";
}

const titles: Record<Mode, string> = {
  signin: "Sign in",
  signup: "Create your account",
  forgot: "Reset your password",
  sent: "Check your email",
  reset: "Choose a new password",
  invite: "Join your team",
  welcome: "Welcome to SiteWise",
};

// One line under the title, where the mode needs one.
const lede: Partial<Record<Mode, string>> = {
  signup: "Start on the Free plan. Your projects are private to your account.",
  welcome: "One last step: agree to the terms and your account is ready.",
  invite: "Choose a password to join the team that invited you. You'll work in their projects.",
  forgot: "Enter the email you signed up with. We'll send a link to choose a new password.",
};

export function SignIn({ initialError, initialMode = "signin", onSignedIn }: { initialError: string; initialMode?: "signin" | "signup"; onSignedIn: () => void }) {
  const [resetToken] = useState(() => takeToken("reset"));
  const [inviteToken] = useState(() => takeToken("invite"));
  const [providerResult] = useState(takeProviderResult);
  const [mode, setMode] = useState<Mode>(resetToken ? "reset" : inviteToken ? "invite" : providerResult.welcome ? "welcome" : initialMode);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [terms, setTerms] = useState(false);
  const [error, setError] = useState(resetToken || inviteToken || providerResult.message ? "" : initialError);
  // A sign-in with Google or Microsoft that did not finish: said above the
  // buttons, where the person will try again.
  const [providerError, setProviderError] = useState(providerResult.message);
  const [busy, setBusy] = useState(false);
  const [showPassword, setShowPassword] = useState(false);
  const [providers, setProviders] = useState<SignInProvider[]>([]);
  const [leaving, setLeaving] = useState<SignInProvider | "">("");
  const [newcomer, setNewcomer] = useState<{ email: string; name: string; provider: SignInProvider } | null>(null);
  const needsTerms = mode === "signup" || mode === "invite" || mode === "welcome";
  const needsEmail = mode !== "reset" && mode !== "invite" && mode !== "welcome";
  const offersProviders = (mode === "signin" || mode === "signup") && providers.length > 0;

  useEffect(() => {
    let live = true;
    api.signInProviders().then(r => { if (live) setProviders(r.providers); }, () => {});
    return () => { live = false; };
  }, []);

  // A new person back from the provider: who it confirmed, before they agree.
  useEffect(() => {
    if (mode !== "welcome" || newcomer) return;
    let live = true;
    api.welcome().then(
      r => { if (live) setNewcomer(r); },
      (e: unknown) => {
        if (!live) return;
        setMode("signin");
        setProviderError(e instanceof ApiError && e.status === 404 && e.message ? e.message : "That sign-in didn't finish. Please try again.");
      },
    );
    return () => { live = false; };
  }, [mode, newcomer]);

  // A browser that comes back to this page from the provider's (the Back
  // button) must not keep showing a button as busy.
  useEffect(() => {
    const reset = () => setLeaving("");
    window.addEventListener("pageshow", reset);
    return () => window.removeEventListener("pageshow", reset);
  }, []);

  function go(next: Mode) {
    setMode(next);
    setError("");
    setProviderError("");
    setPassword("");
    setShowPassword(false);
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    const address = email.trim();
    if (needsEmail && !address.includes("@")) {
      setError("Enter your email address.");
      return;
    }
    if ((mode === "signup" || mode === "reset" || mode === "invite") && password.length < 8) {
      setError("Choose a password of at least 8 characters.");
      return;
    }
    if (needsTerms && !terms) {
      setError("Tick the box to accept the Terms of Service and Privacy Policy.");
      return;
    }
    if (mode === "signin" && !password) {
      setError("Enter your password.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      if (mode === "welcome") {
        const { next } = await api.createFromWelcome(terms);
        // A page deeper than home is a fresh load, so the shell opens it.
        if (next && next !== "/") {
          location.assign(next);
          return;
        }
        history.replaceState(null, "", "/");
        onSignedIn();
        return;
      }
      if (mode === "signin") await api.signInWithPassword(address, password);
      if (mode === "signup") await api.signUp(address, password, terms);
      if (mode === "reset") await api.resetPassword(resetToken, password);
      if (mode === "invite") await api.acceptInvite(inviteToken, password, terms);
      if (mode === "forgot") {
        await api.forgotPassword(address);
        setBusy(false);
        setMode("sent");
        return;
      }
      onSignedIn();
    } catch (err) {
      setBusy(false);
      setError(err instanceof ApiError && err.status === 429
        ? "Too many attempts. Wait 15 minutes and try again."
        : err instanceof Error && err.message ? err.message : "Something went wrong. Try again.");
    }
  }

  const label = { signin: "Sign in", signup: "Create account", forgot: "Send reset link", reset: "Save password", sent: "", invite: "Join team", welcome: "Create my account" }[mode];
  const pending = { signin: "Signing in…", signup: "Creating account…", forgot: "Sending…", reset: "Saving…", sent: "", invite: "Joining…", welcome: "Setting up your account…" }[mode];
  const greeting = mode === "welcome" && newcomer?.name ? `Welcome, ${firstName(newcomer.name)}` : titles[mode];

  return (
    <div className="trace-home entry-page">
      <header className="trace-home-bar">
        <a className="bar-logo-link" href="/" aria-label="SiteWise home">
          <Wordmark height={28} />
        </a>
        <span className="bar-spacer" />
        {/* Only the logo and Sign in up here; the public pages are in the
            footer, quieter, for someone who has just signed out. */}
        <nav className="site-nav" aria-label="Site">
          <a
            className="signin"
            href="/signin"
            aria-current={mode === "signin" ? "page" : undefined}
            onClick={(e) => { e.preventDefault(); go("signin"); }}
          >
            Sign in
          </a>
        </nav>
      </header>
      <main id="main" className="trace-home-sheet entry-sheet">
        <TraceBand title={greeting} meta={lede[mode]} />
        <div className="entry-body">
          {providerError && (
            <p className="entry-provider-error error-text" role="alert">{providerError}</p>
          )}
          {offersProviders && (
            <>
              <div className="provider-buttons">
                {providers.map(p => (
                  <a
                    key={p}
                    className="provider-button"
                    href={`/api/auth/${p}/start?next=${encodeURIComponent(returnPath())}`}
                    aria-busy={leaving === p ? "true" : undefined}
                    aria-disabled={leaving && leaving !== p ? "true" : undefined}
                    onClick={(e) => {
                      if (leaving) { e.preventDefault(); return; }
                      setLeaving(p);
                      setProviderError("");
                    }}
                  >
                    {p === "google" ? <GoogleMark /> : <MicrosoftMark />}
                    <span>{leaving === p ? `Opening ${providerNames[p]}…` : `Continue with ${providerNames[p]}`}</span>
                  </a>
                ))}
              </div>
              <div className="entry-or" role="separator"><span>or use your email</span></div>
            </>
          )}
          {mode === "welcome" && newcomer && (
            <div className="welcome-who">
              {newcomer.provider === "google" ? <GoogleMark /> : <MicrosoftMark />}
              <span>
                <strong>{newcomer.email}</strong>
                <span className="muted">Confirmed by {providerNames[newcomer.provider]}</span>
              </span>
            </div>
          )}
          {mode === "welcome" && !newcomer ? null : mode === "sent" ? (
            <>
              <p>If an account uses {email.trim()}, a reset link is on its way. It works once, within one hour.</p>
              <button type="button" className="btn" onClick={() => go("signin")}>Back to sign in</button>
            </>
          ) : (
            <form className="stack-form" onSubmit={submit} noValidate>
              {needsEmail && (
                <>
                  <label htmlFor="email">Email</label>
                  <input
                    id="email"
                    className="input"
                    type="email"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    autoComplete={mode === "signup" ? "email" : "username"}
                    spellCheck={false}
                    autoFocus
                    aria-invalid={error ? "true" : undefined}
                    aria-describedby={error ? "auth-error" : undefined}
                  />
                </>
              )}
              {mode !== "forgot" && mode !== "welcome" && (
                <>
                  <label htmlFor="password">{mode === "signin" ? "Password" : "New password"}</label>
                  <span className="password-field">
                    <input
                      id="password"
                      className="input"
                      type={showPassword ? "text" : "password"}
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      autoComplete={mode === "signin" ? "current-password" : "new-password"}
                      autoFocus={mode === "reset" || mode === "invite"}
                      maxLength={72}
                      aria-invalid={error ? "true" : undefined}
                      aria-describedby={mode === "signin" ? (error ? "auth-error" : undefined) : "password-hint"}
                    />
                    <button
                      type="button"
                      className="password-eye"
                      aria-label={showPassword ? "Hide password" : "Show password"}
                      title={showPassword ? "Hide password" : "Show password"}
                      aria-controls="password"
                      onClick={() => setShowPassword(v => !v)}
                    >
                      {showPassword ? <EyeOff /> : <Eye />}
                    </button>
                  </span>
                  {mode !== "signin" && <span id="password-hint" className="muted">At least 8 characters.</span>}
                </>
              )}
              {needsTerms && (
                <label className="entry-terms">
                  <input type="checkbox" checked={terms} onChange={(e) => setTerms(e.target.checked)} />
                  <span>
                    I agree to the <a href="/legal/terms.html" target="_blank" rel="noopener">Terms of Service</a> and{" "}
                    <a href="/legal/privacy.html" target="_blank" rel="noopener">Privacy Policy</a>.
                  </span>
                </label>
              )}
              {error && (
                <span id="auth-error" className="error-text" role="alert">
                  {error}
                </span>
              )}
              <button type="submit" className="btn btn-primary" disabled={busy}>
                {busy ? <Pending delayed>{pending}</Pending> : label}
              </button>
              {mode === "signup" && <span className="muted entry-note">We'll email you a link to confirm your address.</span>}
            </form>
          )}
          <div className="entry-switch">
            {mode === "signin" && (
              <>
                <button type="button" className="link-button" onClick={() => go("signup")}>Create an account</button>
                <button type="button" className="link-button" onClick={() => go("forgot")}>Forgot password?</button>
              </>
            )}
            {mode === "signup" && (
              <span>Already have an account? <button type="button" className="link-button" onClick={() => go("signin")}>Sign in</button></span>
            )}
            {(mode === "forgot" || mode === "reset" || mode === "invite") && (
              <button type="button" className="link-button" onClick={() => go("signin")}>Back to sign in</button>
            )}
            {mode === "welcome" && newcomer && (
              <span>Not you? <button type="button" className="link-button" onClick={() => { void api.dropWelcome().catch(() => {}); setNewcomer(null); go("signin"); }}>Use another account</button></span>
            )}
          </div>
        </div>
      </main>
      <footer className="entry-foot">
        <nav className="legal-links entry-site-links" aria-label="Site pages">
          <a href="/welcome">What it builds</a>
          <a href="/how-it-works.html">How it works</a>
          <a href="/legal/pricing.html">Pricing</a>
        </nav>
        <LegalLinks pricing={false} />
      </footer>
    </div>
  );
}

// The providers' own marks, as their sign-in guidelines ask for on the
// button: Google's four-colour G and Microsoft's four squares.
function GoogleMark() {
  return <svg className="provider-mark" width="18" height="18" viewBox="0 0 48 48" aria-hidden="true">
    <path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z" />
    <path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z" />
    <path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z" />
    <path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z" />
  </svg>;
}

function MicrosoftMark() {
  return <svg className="provider-mark" width="18" height="18" viewBox="0 0 21 21" aria-hidden="true">
    <rect x="1" y="1" width="9" height="9" fill="#F25022" />
    <rect x="11" y="1" width="9" height="9" fill="#7FBA00" />
    <rect x="1" y="11" width="9" height="9" fill="#00A4EF" />
    <rect x="11" y="11" width="9" height="9" fill="#FFB900" />
  </svg>;
}

// The eye on the password field: shows what was typed, for someone who is
// not sure they typed it right. Drawn here, at the input's text size.
function Eye() {
  return <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12Z" />
    <circle cx="12" cy="12" r="3" />
  </svg>;
}

function EyeOff() {
  return <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d="M10.6 5.1A10.6 10.6 0 0 1 12 5c6.4 0 10 7 10 7a17.4 17.4 0 0 1-3.2 4.1M6.6 6.6C3.7 8.4 2 12 2 12s3.6 7 10 7a9.6 9.6 0 0 0 5.4-1.6" />
    <path d="M9.9 9.9a3 3 0 0 0 4.2 4.2" />
    <path d="M3 3l18 18" />
  </svg>;
}
