// Admin: SiteWise's own page over every account. It shows accounts and
// counts, never a project's contents. Every change asks for a reason, which
// the server keeps in the account's admin history
// (docs/plans/2026-12-03-admin-page.md).

import { useCallback, useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react";
import { ApiError } from "./api";
import { adminApi, type AdminAccount, type AdminDetail, type AdminList, type AdminPerson, type PersonAction } from "./adminApi";
import { TraceBand } from "./TracePage";

const day = (iso: string | null) => (iso ? new Date(iso).toLocaleDateString("en-AU", { day: "numeric", month: "short", year: "numeric" }) : "never");
const moment = (iso: string) => new Date(iso).toLocaleString("en-AU", { day: "numeric", month: "short", year: "numeric", hour: "numeric", minute: "2-digit" });
const aud = (cents: number) => (cents / 100).toLocaleString("en-AU", { style: "currency", currency: "AUD", maximumFractionDigits: 0 });
const n = (v: number) => v.toLocaleString("en-AU");
const of = (used: number, cap: number) => (cap === 0 ? n(used) : `${n(used)} / ${n(cap)}`);

function size(bytes: number): string {
  const gb = 1 << 30;
  if (bytes >= gb) return `${(bytes / gb).toFixed(1)} GB`;
  return `${Math.max(0, Math.round(bytes / (1 << 20)))} MB`;
}

function message(err: unknown): string {
  if (err instanceof ApiError && err.message) return err.message;
  return "Something went wrong. Try again.";
}

type Tone = "ok" | "warn" | "bad" | "grey";

/** One word on where an account stands, worst first. */
function standing(a: AdminAccount): { tone: Tone; text: string; key: string } {
  if (a.suspended_at) return { tone: "bad", text: "Suspended", key: "suspended" };
  if (a.status === "past_due") return { tone: "bad", text: "Payment failed", key: "failed" };
  if (a.unconfirmed) return { tone: "warn", text: "Email unconfirmed", key: "unconfirmed" };
  if (a.cancel_at_period_end && a.paid_until) return { tone: "grey", text: `Cancels ${day(a.paid_until)}`, key: "active" };
  return { tone: "ok", text: "Active", key: "active" };
}

const paying = (a: AdminAccount) => a.status !== "" && a.plan.id !== "free" && !a.set_by_admin;

const filters: { id: string; label: string; keep: (a: AdminAccount) => boolean }[] = [
  { id: "all", label: "All accounts", keep: () => true },
  { id: "paying", label: "Paying", keep: paying },
  { id: "failed", label: "Payment failed", keep: (a) => a.status === "past_due" },
  { id: "unconfirmed", label: "Email unconfirmed", keep: (a) => a.unconfirmed },
  { id: "suspended", label: "Suspended", keep: (a) => !!a.suspended_at },
  { id: "set", label: "Plan set by admin", keep: (a) => a.set_by_admin },
];

function Chip({ tone, children }: { tone: Tone; children: ReactNode }) {
  return <span className="admin-chip" data-tone={tone}>{children}</span>;
}

function csv(accounts: AdminAccount[]): string {
  const cell = (v: string | number) => `"${String(v).replace(/"/g, '""')}"`;
  const rows = accounts.map((a) => [a.name, a.owner_email, a.plan.name, a.set_by_admin ? "set by admin" : "", standing(a).text, a.users, a.projects, a.documents_this_month, a.created_at, a.last_sign_in ?? ""]);
  return [["Organisation", "Owner", "Plan", "Plan note", "Status", "Users", "Projects", "Documents this month", "Signed up", "Last sign-in"], ...rows].map((r) => r.map(cell).join(",")).join("\r\n");
}

function download(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/csv" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  URL.revokeObjectURL(url);
}

export default function Admin({ onSignedOut, onAccount }: { onSignedOut: () => void; onAccount: () => void }) {
  const [list, setList] = useState<AdminList | null>(null);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("all");
  const [open, setOpen] = useState("");

  const load = useCallback(() => {
    setError("");
    adminApi.list().then(setList, (e: unknown) => {
      if (e instanceof ApiError && e.status === 401) onSignedOut();
      // The server answers 404 to anyone who is not an administrator.
      else if (e instanceof ApiError && e.status === 404) setError("There is no page here.");
      else setError("Could not load accounts. Check your connection and retry.");
    });
  }, [onSignedOut]);
  useEffect(load, [load]);

  const shown = useMemo(() => {
    if (!list) return [];
    const q = query.trim().toLowerCase();
    const keep = filters.find((f) => f.id === filter)?.keep ?? (() => true);
    return list.accounts.filter((a) => keep(a) && (!q || a.name.toLowerCase().includes(q) || a.owner_email.toLowerCase().includes(q)));
  }, [list, query, filter]);

  if (error) {
    return (
      <div className="admin">
        <TraceBand title="Admin" />
        <div className="trace-home-body">
          <p className="error-text" role="alert">{error}</p>
          <button className="btn" onClick={load}>Retry</button>
        </div>
      </div>
    );
  }
  if (!list) return <div className="admin" aria-busy="true"><TraceBand title="Admin" meta="Loading…" /></div>;

  const t = list.totals;
  return (
    <div className="admin">
      <TraceBand title="Admin" meta="SiteWise administrator" actions={<button className="btn" onClick={onAccount}>Back to my account</button>} />
      <div className="trace-home-body">
        <section className="admin-totals" aria-label="Totals">
          <div><span className="muted">Accounts</span><b>{n(t.accounts)}</b><span className="muted small">{n(t.new_this_week)} new in the last 7 days</span></div>
          <div><span className="muted">Paying</span><b>{n((t.paying.starter ?? 0) + (t.paying.team ?? 0))}</b><span className="muted small">{n(t.paying.starter ?? 0)} Starter · {n(t.paying.team ?? 0)} Team</span></div>
          <div><span className="muted">Monthly revenue, ex GST</span><b>{aud(t.monthly_cents)}</b><span className="muted small">plan prices at the monthly rate, not Stripe's figure</span></div>
          <div><span className="muted">Needs attention</span><b>{n(t.attention)}</b><span className="muted small">payment failed or email unconfirmed</span></div>
        </section>

        <section className="admin-panel" aria-label="Accounts">
          <div className="admin-tools">
            <label htmlFor="admin-find">Find</label>
            <input id="admin-find" className="input" type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="email or organisation" spellCheck={false} />
            <label htmlFor="admin-show">Show</label>
            <select id="admin-show" className="input" value={filter} onChange={(e) => setFilter(e.target.value)}>
              {filters.map((f) => <option key={f.id} value={f.id}>{f.label}</option>)}
            </select>
            <button className="btn" onClick={() => download("sitewise-accounts.csv", csv(shown))}>Export CSV</button>
          </div>
          <div className="admin-scroll">
            <table>
              <thead>
                <tr><th>Organisation</th><th>Owner</th><th>Plan</th><th>Status</th><th className="num">Users</th><th className="num">Projects</th><th className="num">Docs this month</th><th>Signed up</th><th>Last sign-in</th></tr>
              </thead>
              <tbody>
                {shown.map((a) => {
                  const s = standing(a);
                  return (
                    <tr key={a.org_id} data-open={open === a.org_id || undefined}>
                      <td><button className="link-button" aria-expanded={open === a.org_id} onClick={() => setOpen(open === a.org_id ? "" : a.org_id)}>{a.name || "(no name)"}</button></td>
                      <td>{a.owner_email}</td>
                      <td>{a.plan.name}{a.set_by_admin && <> <Chip tone="grey">set by admin</Chip></>}</td>
                      <td><Chip tone={s.tone}>{s.text}</Chip></td>
                      <td className="num">{of(a.users, list.billing_enabled ? a.plan.users : 0)}</td>
                      <td className="num">{of(a.projects, list.billing_enabled ? a.plan.projects : 0)}</td>
                      <td className="num">{of(a.documents_this_month, list.billing_enabled ? a.plan.documents_per_month : 0)}</td>
                      <td>{day(a.created_at)}</td>
                      <td>{day(a.last_sign_in)}</td>
                    </tr>
                  );
                })}
                {shown.length === 0 && <tr><td colSpan={9} className="muted">No account matches.</td></tr>}
              </tbody>
            </table>
          </div>
          <p className="muted small admin-foot">{n(shown.length)} of {n(list.accounts.length)} accounts. This page shows accounts and counts only; it never opens a customer's projects or documents.</p>
        </section>

        {open && <Detail key={open} org={open} plans={list.plans.map((p) => ({ id: p.id, name: p.name }))} capped={list.billing_enabled} onChanged={load} />}
      </div>
    </div>
  );
}

/** What the administrator is about to do, waiting for a reason. */
type Pending =
  | { kind: "suspend" | "reactivate" | "plan" | "clear-plan" }
  | { kind: "person"; action: PersonAction; person: AdminPerson }
  | { kind: "email"; person: AdminPerson };

const personLabels: Record<PersonAction, string> = {
  reset: "Send password reset link",
  "verify-mail": "Resend confirmation email",
  verified: "Mark email confirmed",
  signout: "Sign out everywhere",
};

function describe(p: Pending, name: string): { title: string; body: string } {
  switch (p.kind) {
    case "suspend": return { title: `Suspend ${name}`, body: "Everyone in it is signed out and cannot sign in. Nothing is deleted, and Stripe keeps billing until you cancel there." };
    case "reactivate": return { title: `Reactivate ${name}`, body: "Its people can sign in again. Everything is as they left it." };
    case "plan": return { title: "Set a plan without payment", body: "The plan's limits apply until the end of the date you choose, then the account goes back to the plan it pays for. Stripe is not changed." };
    case "clear-plan": return { title: "Clear the plan set here", body: "The account goes back to the plan it pays for, now." };
    case "email": return { title: `Change email for ${p.person.email}`, body: "They are signed out, the new address starts unconfirmed and is sent a confirmation link. Links sent to the old address stop working." };
    case "person":
      switch (p.action) {
        case "reset": return { title: `Send a password reset link to ${p.person.email}`, body: "They get the ordinary link, good for one hour and one use. You never see it or their password." };
        case "verify-mail": return { title: `Resend the confirmation email to ${p.person.email}`, body: "They get a new link, good for 24 hours." };
        case "verified": return { title: `Mark ${p.person.email} as confirmed`, body: "Do this only when you know the address is theirs: a confirmed address can upload documents." };
        case "signout": return { title: `Sign ${p.person.email} out everywhere`, body: "Every browser they are signed in on is signed out. Their password is unchanged." };
      }
  }
}

function Detail({ org, plans, capped, onChanged }: { org: string; plans: { id: string; name: string }[]; capped: boolean; onChanged: () => void }) {
  const [d, setD] = useState<AdminDetail | null>(null);
  const [error, setError] = useState("");
  const [pending, setPending] = useState<Pending | null>(null);
  const [reason, setReason] = useState("");
  const [plan, setPlan] = useState("team");
  const [until, setUntil] = useState("");
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState("");

  const load = useCallback(() => {
    adminApi.detail(org).then(setD, (e: unknown) => setError(message(e)));
  }, [org]);
  useEffect(load, [load]);

  function ask(p: Pending) {
    setPending(p);
    setReason("");
    setEmail("");
    setError("");
    setDone("");
  }

  async function confirm(e: FormEvent) {
    e.preventDefault();
    if (!pending || !d) return;
    if (!reason.trim()) {
      setError("Give a reason. It is kept in the admin history.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      switch (pending.kind) {
        case "suspend": await adminApi.suspend(org, reason); break;
        case "reactivate": await adminApi.reactivate(org, reason); break;
        case "plan": await adminApi.setPlan(org, plan, until, reason); break;
        case "clear-plan": await adminApi.setPlan(org, "", "", reason); break;
        case "email": await adminApi.changeEmail(org, pending.person.user_id, email.trim(), reason); break;
        case "person": await adminApi.person(org, pending.person.user_id, pending.action, reason); break;
      }
      setDone(`${describe(pending, d.account.name).title}: done.`);
      setPending(null);
      load();
      onChanged();
    } catch (err) {
      setError(message(err));
    }
    setBusy(false);
  }

  if (!d) return <section className="admin-panel admin-detail" aria-busy={!error}>{error ? <p className="error-text" role="alert">{error}</p> : <p className="muted">Loading…</p>}</section>;

  const a = d.account;
  const s = standing(a);
  const cap = (v: number) => (capped ? v : 0);
  return (
    <section className="admin-panel admin-detail" aria-label={a.name}>
      <header>
        <h2>{a.name || "(no name)"}</h2>
        <p className="muted">Signed up {day(a.created_at)} · <Chip tone={s.tone}>{s.text}</Chip></p>
      </header>

      <div className="admin-grid">
        <div>
          <h3>Plan and billing</h3>
          <dl>
            <dt>Plan</dt><dd>{a.plan.name}{d.interval && !a.set_by_admin ? `, billed ${d.interval === "year" ? "yearly" : "monthly"}` : ""}</dd>
            {a.set_by_admin && <><dt>Set by admin</dt><dd>until {day(a.set_until)}; pays for {a.subscribed_plan === "free" ? "nothing" : a.subscribed_plan}</dd></>}
            <dt>Stripe status</dt><dd>{a.status || "no subscription"}</dd>
            {a.paid_until && <><dt>{a.cancel_at_period_end ? "Ends" : "Renews"}</dt><dd>{day(a.paid_until)}</dd></>}
            <dt>Stripe customer</dt>
            <dd>{d.stripe_customer ? <a href={`https://dashboard.stripe.com/customers/${encodeURIComponent(d.stripe_customer)}`} target="_blank" rel="noreferrer">Open in Stripe</a> : "none yet"}</dd>
            <dt>Model switch</dt><dd>{d.model.enabled ? `On since ${day(d.model.enabled_at)}` : "Off"}</dd>
          </dl>
          <div className="admin-actions">
            <button className="btn" onClick={() => ask({ kind: "plan" })}>Set plan without payment…</button>
            {a.set_by_admin && <button className="btn" onClick={() => ask({ kind: "clear-plan" })}>Clear…</button>}
          </div>
          <p className="muted small">Cards, refunds, invoices and cancelling stay in Stripe.</p>
        </div>

        <div>
          <h3>Usage this month</h3>
          <dl>
            <dt>Documents read</dt><dd className="mono">{of(d.usage.documents_this_month, cap(a.plan.documents_per_month))}</dd>
            <dt>Storage</dt><dd className="mono">{size(d.usage.storage_bytes)}{capped ? ` / ${size(a.plan.storage_bytes)}` : ""}</dd>
            <dt>Projects</dt><dd className="mono">{of(d.usage.projects, cap(a.plan.projects))}</dd>
            <dt>Users and invites</dt><dd className="mono">{of(d.usage.seats, cap(a.plan.users))}</dd>
          </dl>
          <h3>Account</h3>
          <div className="admin-actions">
            {a.suspended_at
              ? <button className="btn" onClick={() => ask({ kind: "reactivate" })}>Reactivate account…</button>
              : <button className="btn btn-danger" onClick={() => ask({ kind: "suspend" })}>Suspend account…</button>}
          </div>
        </div>
      </div>

      <h3>People</h3>
      <div className="admin-scroll">
        <table>
          <thead><tr><th>Email</th><th>Role</th><th>Confirmed</th><th>Last sign-in</th><th>Actions</th></tr></thead>
          <tbody>
            {d.people.map((p) => (
              <tr key={p.user_id}>
                <td>{p.email}</td>
                <td>{p.role === "owner" ? "Owner" : p.role ? "Member" : "No access"}</td>
                <td><Chip tone={p.email_verified ? "ok" : "warn"}>{p.email_verified ? "Confirmed" : "Unconfirmed"}</Chip></td>
                <td>{day(p.last_sign_in)}{!p.has_password && <span className="muted"> · no password yet</span>}</td>
                <td className="admin-row-actions">
                  <button className="link-button" disabled={!d.mail} onClick={() => ask({ kind: "person", action: "reset", person: p })}>Reset link</button>
                  {!p.email_verified && <button className="link-button" disabled={!d.mail} onClick={() => ask({ kind: "person", action: "verify-mail", person: p })}>Resend confirmation</button>}
                  {!p.email_verified && <button className="link-button" onClick={() => ask({ kind: "person", action: "verified", person: p })}>Mark confirmed</button>}
                  <button className="link-button" onClick={() => ask({ kind: "person", action: "signout", person: p })}>Sign out</button>
                  <button className="link-button" onClick={() => ask({ kind: "email", person: p })}>Change email</button>
                </td>
              </tr>
            ))}
            {d.invites.map((i) => (
              <tr key={i.id}><td>{i.email}</td><td className="muted" colSpan={4}>Invited, link expires {day(i.expires_at)}</td></tr>
            ))}
          </tbody>
        </table>
      </div>
      {!d.mail && <p className="muted small">Email is not set up on this server, so links cannot be sent.</p>}

      {pending && (
        <form className="admin-confirm" onSubmit={confirm} noValidate>
          <h3>{describe(pending, a.name).title}</h3>
          <p>{describe(pending, a.name).body}</p>
          {pending.kind === "plan" && (
            <div className="admin-fields">
              <label htmlFor="admin-plan">Plan</label>
              <select id="admin-plan" className="input" value={plan} onChange={(e) => setPlan(e.target.value)}>
                {plans.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select>
              <label htmlFor="admin-until">Last day</label>
              <input id="admin-until" className="input" type="date" value={until} onChange={(e) => setUntil(e.target.value)} required />
            </div>
          )}
          {pending.kind === "email" && (
            <div className="admin-fields">
              <label htmlFor="admin-email">New email</label>
              <input id="admin-email" className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} spellCheck={false} required />
            </div>
          )}
          <div className="admin-fields">
            <label htmlFor="admin-reason">Reason</label>
            <input id="admin-reason" className="input" value={reason} onChange={(e) => setReason(e.target.value)} maxLength={500} placeholder="e.g. asked by phone on 3 December" autoFocus />
          </div>
          <div className="admin-actions">
            <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Working…" : pending.kind === "person" ? personLabels[pending.action] : "Confirm"}</button>
            <button className="btn" type="button" onClick={() => setPending(null)}>Cancel</button>
          </div>
        </form>
      )}
      {error && <p className="error-text" role="alert">{error}</p>}
      {done && <p className="muted" role="status">{done}</p>}

      <h3>Admin history</h3>
      {d.history.length === 0 ? <p className="muted">Nothing has been done to this account from this page.</p> : (
        <div className="admin-scroll">
          <table>
            <thead><tr><th>When</th><th>What</th><th>Reason</th><th>By</th></tr></thead>
            <tbody>
              {d.history.map((h, i) => (
                <tr key={i}>
                  <td>{moment(h.at)}</td>
                  <td>{h.action}{h.user_email && `: ${h.user_email}`}{h.detail && ` (${h.detail})`}</td>
                  <td>{h.reason}</td>
                  <td>{h.admin}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="muted small">Every action on this page is kept here. Nothing in it can be edited or removed.</p>
    </section>
  );
}
