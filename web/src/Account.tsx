// Account: plan, usage, upgrade, billing and team. Payment happens on
// Stripe's own pages; this page only links to them (design 2026-11-07-billing).

import { useCallback, useEffect, useState, type FormEvent } from "react";
import { refusalWords, runsApi } from "./runsApi";
import { api, ApiError, type Account as AccountData, type ModelOption, type ModelSwitch, type Plan, type Team } from "./api";
import { LegalLinks } from "./LegalLinks";
import { TraceBand } from "./TracePage";

const aud = (cents: number) =>
  (cents / 100).toLocaleString("en-AU", { style: "currency", currency: "AUD", maximumFractionDigits: 0 });

function size(bytes: number): string {
  const gb = 1 << 30;
  if (bytes >= gb) return `${(bytes / gb).toFixed(bytes % gb === 0 ? 0 : 1)} GB`;
  return `${Math.max(0, Math.round(bytes / (1 << 20)))} MB`;
}

const date = (iso: string) => new Date(iso).toLocaleDateString("en-AU", { day: "numeric", month: "long", year: "numeric" });

function message(err: unknown): string {
  if (err instanceof ApiError && err.message) return err.message;
  return "Something went wrong. Try again.";
}

export function Account({ onSignedOut }: { onSignedOut: () => void }) {
  const [account, setAccount] = useState<AccountData | null>(null);
  const [loadError, setLoadError] = useState("");
  const [returned] = useState(() => new URLSearchParams(location.search).get("checkout") === "done");

  const load = useCallback(() => {
    setLoadError("");
    api.account().then(setAccount, (e: unknown) => {
      if (e instanceof ApiError && e.status === 401) onSignedOut();
      else setLoadError("Could not load your account. Check your connection and retry.");
    });
  }, [onSignedOut]);

  useEffect(load, [load]);

  // After Checkout, Stripe's webhook usually lands within seconds.
  useEffect(() => {
    if (!returned) return;
    history.replaceState(null, "", "/account");
    let tries = 0;
    const id = window.setInterval(() => {
      tries++;
      api.account().then(setAccount, () => undefined);
      if (tries >= 6) window.clearInterval(id);
    }, 2500);
    return () => window.clearInterval(id);
  }, [returned]);

  if (loadError) {
    return (
      <div className="account">
        <TraceBand title="Account" />
        <div className="trace-home-body">
          <p className="error-text" role="alert">{loadError}</p>
          <button className="btn" onClick={load}>Retry</button>
        </div>
      </div>
    );
  }
  if (!account) return <div className="account" aria-busy="true"><TraceBand title="Account" meta="Loading…" /></div>;

  const owner = account.role === "owner";
  return (
    <div className="account">
      <TraceBand
        title="Account"
        meta={`${account.email} · ${owner ? "Account owner" : "Team member"}`}
        actions={account.admin && <a className="btn" href="/admin" onClick={(e) => {
          e.preventDefault();
          window.dispatchEvent(new CustomEvent("sitewise:navigate", { detail: "/admin" }));
        }}>Admin</a>}
      />
      <div className="trace-home-body">
        {returned && <p className="account-note" role="status">Thank you. Your plan updates here as soon as Stripe confirms the payment.</p>}
        {!account.email_verified && <VerifyBanner />}
        <PlanSummary account={account} />
        <Usage account={account} />
        {account.billing_enabled && owner && <Plans account={account} />}
        {!account.billing_enabled && <p className="muted">Billing is not set up on this server, so plan limits do not apply.</p>}
        {owner && account.model.available && <ModelSection initial={account.model} />}
        <TeamSection account={account} />
        <footer className="account-footer">
          <LegalLinks />
        </footer>
      </div>
    </div>
  );
}

// The owner's agreement that tender pages may be sent to the model
// provider. Off until they turn it on; nothing is sent while it is off.
// Where the server calls through OpenRouter the owner also picks the two
// models (docs/decisions.md, 2026-12-04-openrouter-model-picks).
function ModelSection({ initial }: { initial: ModelSwitch }) {
  const [model, setModel] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [options, setOptions] = useState<ModelOption[] | null>(null);
  const [listError, setListError] = useState("");
  const picking = model.choice && model.enabled;

  const loadList = useCallback(() => {
    setListError("");
    api.accountModels().then(r => setOptions(r.models), (e: unknown) => setListError(message(e)));
  }, []);
  useEffect(() => {
    if (picking && !options) loadList();
  }, [picking, options, loadList]);

  async function change(patch: { enabled?: boolean; chat_model?: string; tender_model?: string; work_model?: string }) {
    const before = model;
    setBusy(true);
    setError("");
    // Show the choice at once; the answer confirms it or puts it back.
    setModel({ ...model, ...patch });
    try {
      setModel(await api.setModel(patch));
    } catch (e) {
      setModel(before);
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="account-section" aria-labelledby="model-heading">
      {/* Draft wording for the owner to settle (15 Nov 2026; OpenRouter wording 4 Dec 2026): one switch covers tender reading and chat. */}
      <h2 id="model-heading">Use a model for tender reading and chat</h2>
      {model.choice ? (
        <p className="muted">
          SiteWise can send the pages of a tender you file to a model, so it can list the prices for you to check.
          The same switch turns on chat. When it is on, what you type in chat, your project's records and passages of its filed documents are sent
          through OpenRouter to the maker of each model you choose below. SiteWise asks OpenRouter to use only providers that do not keep that text to train on.
          Nothing is sent while this is off: tenders are read as they are now, and chat stays off.
        </p>
      ) : (
        <p className="muted">
          SiteWise can send the pages of a tender you file to Claude, a model made by Anthropic, so it can list the prices for you to check.
          The same switch turns on chat. When it is on, what you type in chat, your project's records and passages of its filed documents are sent to the model provider.
          Nothing is sent while this is off: tenders are read as they are now, and chat stays off.
        </p>
      )}
      <label className="account-switch">
        <input type="checkbox" role="switch" checked={model.enabled} disabled={busy} onChange={e => void change({ enabled: e.target.checked })} />
        <span>Use a model for tender reading and chat</span>
      </label>
      {model.enabled && model.enabled_at && <p className="muted small">On since {date(model.enabled_at)}</p>}
      {picking && (
        <div className="account-models">
          <ModelPick
            id="chat-model" label="Chat" value={model.chat_model} fallback={model.default_chat_model ?? ""}
            options={options} disabled={busy} onPick={id => void change({ chat_model: id })}
          />
          <ModelPick
            id="tender-model" label="Tender reading" value={model.tender_model} fallback={model.default_tender_model ?? ""}
            options={options?.filter(o => o.images) ?? null} disabled={busy} onPick={id => void change({ tender_model: id })}
            note="Only models that read page images are listed. Tender reading was measured on Claude Haiku; with another model the prices are still yours to check, and how well it reads them has not been measured."
          />
          {model.work_cap_usd !== undefined && model.work_cap_usd > 0 && <ModelPick
            id="work-model" label="Background work" value={model.work_model ?? ""} fallback={model.default_work_model ?? ""}
            options={options} disabled={busy} onPick={id => void change({ work_model: id })}
            note="The model that tailors RFPs and prepares responses when you ask, or when work ahead is on for a project."
          />}
          {listError && (
            <p className="error-text" role="alert">
              {listError} <button className="link-button" onClick={loadList}>Retry</button>
            </p>
          )}
        </div>
      )}
      {model.enabled && <WorkSection model={model} fixed={!model.choice} />}
      {error && <p className="error-text" role="alert">{error}</p>}
    </section>
  );
}

const dollars = (n: number) => `US$${n.toLocaleString("en-AU", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;

// Background work (docs/plans/2026-12-08-work-runs.md, section 8): the
// model it uses when the server leaves no pick, this month's spend against
// the cap, and the owner's standing notes, which every run reads after its
// playbook. Shown only where the server runs background work.
function WorkSection({ model, fixed }: { model: ModelSwitch; fixed: boolean }) {
  const [notes, setNotes] = useState<string | null>(null);
  const [saved, setSaved] = useState("");
  const [state, setState] = useState<"" | "saving" | "saved">("");
  const [error, setError] = useState("");
  const on = model.work_cap_usd !== undefined && model.work_cap_usd > 0;
  useEffect(() => {
    if (!on) return;
    runsApi.notes().then(n => { setNotes(n); setSaved(n); }, (e: unknown) => setError(message(e)));
  }, [on]);
  if (!on) return null;
  async function save() {
    if (notes === null) return;
    setState("saving"); setError("");
    try { const n = await runsApi.setNotes(notes); setNotes(n); setSaved(n); setState("saved"); }
    catch (e) { setState(""); setError(refusalWords(e) || message(e)); }
  }
  return (
    <div className="account-work">
      <h3 id="work-heading">Background work</h3>
      {fixed && model.default_work_model && <p className="muted small">Model: <span className="mono">{model.default_work_model}</span>, set by this server.</p>}
      <p className="account-work-spend">
        Work this month: <span className="mono">{dollars(model.work_spend_usd ?? 0)}</span> of <span className="mono">{dollars(model.work_cap_usd ?? 0)}</span> (an estimate from token counts)
      </p>
      <p className="muted small">When the estimate reaches the limit, background work stops until next month. Chat and tender reading are not counted. Background work sends the model what chat does: your project's records and its filed documents and messages.</p>
      <label htmlFor="work-notes">Standing notes</label>
      <textarea id="work-notes" className="input account-work-notes" rows={5} maxLength={4000} value={notes ?? ""} disabled={notes === null || state === "saving"}
        placeholder="How your organisation works: who signs letters, how you name things, what you always ask a consultant for."
        onChange={e => { setNotes(e.target.value); setState(""); }} />
      <p className="muted small">SiteWise reads these before every piece of work it does for you. <span className="mono">{(notes ?? "").length.toLocaleString("en-AU")}</span> of 4,000 characters.</p>
      <p>
        <button type="button" className="btn btn-small" disabled={notes === null || notes === saved || state === "saving"} onClick={() => void save()}>{state === "saving" ? "Saving…" : "Save notes"}</button>
        {state === "saved" && notes === saved && <span className="muted small" role="status"> Saved.</span>}
      </p>
      {error && <p className="error-text" role="alert">{error}</p>}
    </div>
  );
}

const usd = (perMillion: number) =>
  perMillion === 0 ? "free" : `US$${perMillion.toLocaleString("en-AU", { minimumFractionDigits: 2, maximumFractionDigits: perMillion < 0.1 ? 4 : 2 })}`;

const tokens = (n: number) => (n >= 1_000_000 ? `${+(n / 1_000_000).toFixed(1)}M` : `${Math.round(n / 1000)}k`);

// One pick: a list grouped by maker, and the chosen model's price beneath.
// The first entry is the server's default, saved as "".
function ModelPick({ id, label, value, fallback, options, disabled, onPick, note }: {
  id: string; label: string; value: string; fallback: string; options: ModelOption[] | null;
  disabled: boolean; onPick: (id: string) => void; note?: string;
}) {
  const byId = new Map((options ?? []).map(o => [o.id, o]));
  const makers = new Map<string, ModelOption[]>();
  for (const o of options ?? []) makers.set(o.maker, [...(makers.get(o.maker) ?? []), o]);
  // "Anthropic: Claude Haiku 5.5" reads as the group "Anthropic" and the entry "Claude Haiku 5.5".
  const split = (o: ModelOption) => {
    const at = o.name.indexOf(": ");
    return at > 0 ? [o.name.slice(0, at), o.name.slice(at + 2)] : [o.maker, o.name];
  };
  const current = byId.get(value || fallback);
  const fallbackModel = byId.get(fallback);
  const fallbackName = fallbackModel ? split(fallbackModel)[1] : fallback;
  return (
    <div className="account-model-pick">
      <label htmlFor={id}>{label}</label>
      <select id={id} className="input" value={value} disabled={disabled || !options} onChange={e => onPick(e.target.value)}>
        <option value="">Default{fallbackName ? ` (${fallbackName})` : ""}</option>
        {/* Until the list arrives, or if the pick has left it, the pick still shows. */}
        {value && !byId.has(value) && <option value={value}>{value}</option>}
        {[...makers.values()].map(group => (
          <optgroup key={group[0].maker} label={split(group[0])[0]}>
            {group.map(o => <option key={o.id} value={o.id}>{split(o)[1]}</option>)}
          </optgroup>
        ))}
      </select>
      <p className="muted small account-model-facts">
        {current
          ? <><span className="mono">{usd(current.in_per_m)}</span> in, <span className="mono">{usd(current.out_per_m)}</span> out per million tokens · reads up to <span className="mono">{tokens(current.context)}</span> tokens · OpenRouter's prices</>
          : options && value ? "OpenRouter no longer lists this model, so SiteWise's default is used." : "\u00a0"}
      </p>
      {note && <p className="muted small">{note}</p>}
    </div>
  );
}

function VerifyBanner() {
  const [state, setState] = useState<"idle" | "busy" | "sent">("idle");
  const [error, setError] = useState("");
  async function resend() {
    setState("busy");
    setError("");
    try {
      await api.resendVerify();
      setState("sent");
    } catch (e) {
      setError(message(e));
      setState("idle");
    }
  }
  return (
    <section className="account-banner" role="status">
      <p>Confirm your email address to upload documents. We sent a link when you signed up.</p>
      {state === "sent" ? (
        <p className="muted">A new link is on its way. It works once, within 24 hours.</p>
      ) : (
        <button className="btn" disabled={state === "busy"} onClick={() => void resend()}>
          {state === "busy" ? "Sending…" : "Send a new link"}
        </button>
      )}
      {error && <p className="error-text" role="alert">{error}</p>}
    </section>
  );
}

function PlanSummary({ account }: { account: AccountData }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const owner = account.role === "owner";
  async function manage() {
    setBusy(true);
    setError("");
    try {
      const { url } = await api.billingPortal();
      location.assign(url);
    } catch (e) {
      setError(message(e));
      setBusy(false);
    }
  }
  const lapsed = account.subscribed_plan !== "free" && account.plan.id === "free" && account.status !== "";
  let status = "";
  if (account.status === "past_due") status = "Your last payment did not go through. Update your card in Manage billing to keep your plan.";
  else if (account.cancel_at_period_end && account.paid_until) status = `Cancelled. Your plan stays active until ${date(account.paid_until)}, then moves to Free.`;
  else if (account.paid_until && account.plan.id !== "free") status = `Renews on ${date(account.paid_until)}, billed ${account.interval === "year" ? "yearly" : "monthly"}.`;
  else if (account.plan_set_until) status = `Set by SiteWise until ${date(account.plan_set_until)}.`;
  else if (lapsed) status = "Your subscription has ended. Your projects and documents are all still here; choose a plan to add more.";
  return (
    <section className="account-section" aria-labelledby="plan-heading">
      <h2 id="plan-heading">Plan</h2>
      {/* With billing off nothing is enforced, so naming a plan would mislead. */}
      <p className="account-plan">{account.billing_enabled ? account.plan.name : "No limits"}</p>
      {status && <p className="muted">{status}</p>}
      {owner && account.billing_enabled && account.has_customer && (
        <button className="btn" disabled={busy} onClick={() => void manage()}>
          {busy ? "Opening…" : "Manage billing"}
        </button>
      )}
      {owner && account.has_customer && <p className="muted small">Change plan, update your card, download tax invoices or cancel on Stripe's secure page.</p>}
      {error && <p className="error-text" role="alert">{error}</p>}
    </section>
  );
}

// One figure of the usage row: the count, its cap, and a hairline that
// fills as the cap nears. With no cap it is the count alone.
function Figure({ label, used, cap, format, note }: { label: string; used: number; cap: number; format: (n: number) => string; note?: string }) {
  const capped = cap > 0;
  const fraction = capped ? Math.min(1, used / cap) : 0;
  const state = !capped ? "" : fraction >= 1 ? "full" : fraction >= 0.8 ? "near" : "";
  return (
    <div className={state ? `account-figure ${state}` : "account-figure"}>
      <dt>{label}</dt>
      <dd>
        <span className="account-figure-value mono">{format(used)}</span>
        {capped && <span className="account-figure-cap"> of {format(cap)}</span>}
        {capped && (
          <span className="account-figure-track" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={cap} aria-valuenow={Math.min(used, cap)} aria-valuetext={`${format(used)} of ${format(cap)}`}>
            <span style={{ width: `${Math.round(fraction * 100)}%` }} />
          </span>
        )}
        <span className="account-figure-note">
          {state === "full" ? "Limit reached" : state === "near" ? `${Math.round(fraction * 100)}% used` : note ?? "\u00a0"}
        </span>
      </dd>
    </div>
  );
}

function Usage({ account }: { account: AccountData }) {
  const { usage } = account;
  // A cap of 0 shows the count alone; with billing off no cap applies.
  const plan = account.billing_enabled ? account.plan : { documents_per_month: 0, storage_bytes: 0, projects: 0, users: 0 };
  const n = (v: number) => v.toLocaleString("en-AU");
  return (
    <section className="account-section" aria-labelledby="usage-heading">
      <h2 id="usage-heading">Usage</h2>
      <dl className="account-figures">
        <Figure label="Documents read" used={usage.documents_this_month} cap={plan.documents_per_month} format={n} note="this month" />
        <Figure label="Storage" used={usage.storage_bytes} cap={plan.storage_bytes} format={size} />
        <Figure label="Active projects" used={usage.projects} cap={plan.projects} format={n} />
        <Figure label="Users" used={usage.seats} cap={plan.users} format={n} />
      </dl>
      <p className="muted small">The document count resets on the first of each month (Sydney time). Dropping the same file again does not count.</p>
    </section>
  );
}

function Plans({ account }: { account: AccountData }) {
  const [period, setPeriod] = useState<"month" | "year">("month");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const subscribed = account.plan.id !== "free" && account.has_customer && account.status !== "";
  async function choose(plan: Plan) {
    if (plan.id === "free") return;
    setBusy(plan.id);
    setError("");
    try {
      const { url } = await api.checkout(plan.id, period);
      location.assign(url);
    } catch (e) {
      setError(message(e));
      setBusy("");
    }
  }
  return (
    <section className="account-section" aria-labelledby="plans-heading">
      <div className="account-plans-head">
        <h2 id="plans-heading">Plans</h2>
        <div className="account-toggle" role="group" aria-label="Billing period">
          <button className={period === "month" ? "btn btn-primary" : "btn"} aria-pressed={period === "month"} onClick={() => setPeriod("month")}>Monthly</button>
          <button className={period === "year" ? "btn btn-primary" : "btn"} aria-pressed={period === "year"} onClick={() => setPeriod("year")}>Yearly, 2 months free</button>
        </div>
      </div>
      <div className="account-plans">
        {account.plans.map((p) => {
          const current = p.id === account.plan.id;
          const price = period === "year" ? p.annual_cents : p.monthly_cents;
          return (
            <article key={p.id} className={current ? "account-plan-card current" : "account-plan-card"}>
              <h3>{p.name}</h3>
              <p className="account-price">
                {p.monthly_cents === 0 ? "Free" : <>{aud(price)}<span className="muted"> / {period === "year" ? "year" : "month"} + GST</span></>}
              </p>
              <ul>
                <li>{p.projects === 0 ? "Unlimited projects" : `${p.projects} active project${p.projects === 1 ? "" : "s"}`}</li>
                <li>{p.documents_per_month.toLocaleString("en-AU")} documents read a month</li>
                <li>{size(p.storage_bytes)} storage</li>
                <li>{p.users === 1 ? "1 user" : `Up to ${p.users} users`}</li>
              </ul>
              {current ? (
                <span className="muted">Current plan</span>
              ) : p.id === "free" ? (
                subscribed ? <span className="muted">Cancel in Manage billing</span> : null
              ) : subscribed ? (
                <span className="muted">Change in Manage billing</span>
              ) : (
                <button className="btn btn-primary" disabled={busy !== ""} onClick={() => void choose(p)}>
                  {busy === p.id ? "Opening Stripe…" : `Choose ${p.name}`}
                </button>
              )}
            </article>
          );
        })}
      </div>
      {error && <p className="error-text" role="alert">{error}</p>}
      <p className="muted small">
        Prices are in Australian dollars and exclude GST, which is added at checkout. Payment is handled by Stripe; SiteWise never sees your card number.
        See <a href="/legal/refunds.html">cancellations and refunds</a>.
      </p>
    </section>
  );
}

function TeamSection({ account }: { account: AccountData }) {
  const [team, setTeam] = useState<Team | null>(null);
  const [email, setEmail] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const owner = account.role === "owner";
  const load = useCallback(() => {
    api.team().then(setTeam, (e: unknown) => setError(message(e)));
  }, []);
  useEffect(load, [load]);
  if (!team) return null;
  if (team.seats <= 1 && team.members.length <= 1 && team.invites.length === 0) {
    return (
      <section className="account-section" aria-labelledby="team-heading">
        <h2 id="team-heading">Team</h2>
        <p className="muted">The Team plan lets up to five colleagues work in the same projects.</p>
      </section>
    );
  }
  async function invite(e: FormEvent) {
    e.preventDefault();
    if (!email.includes("@")) {
      setError("Enter your colleague's email address.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api.inviteMember(email.trim());
      setEmail("");
      load();
    } catch (err) {
      setError(message(err));
    }
    setBusy(false);
  }
  async function act(run: () => Promise<void>) {
    setError("");
    try {
      await run();
      load();
    } catch (err) {
      setError(message(err));
    }
  }
  return (
    <section className="account-section" aria-labelledby="team-heading">
      <h2 id="team-heading">Team</h2>
      {account.billing_enabled && <p className="muted">{team.members.length + team.invites.length} of {team.seats} seats used, counting open invites.</p>}
      <ul className="account-team">
        {team.members.map((m) => (
          <li key={m.user_id}>
            <span>{m.email}</span>
            <span className="muted">{m.role === "owner" ? "Owner" : "Member"}</span>
            {owner && m.role !== "owner" && (
              <button className="link-button" onClick={() => {
                if (confirm(`Remove ${m.email}? They will be signed out and lose access. Their work stays in your projects.`)) void act(() => api.removeMember(m.user_id));
              }}>Remove</button>
            )}
          </li>
        ))}
        {team.invites.map((i) => (
          <li key={i.id}>
            <span>{i.email}</span>
            <span className="muted">Invited, link expires {date(i.expires_at)}</span>
            {owner && <button className="link-button" onClick={() => void act(() => api.revokeInvite(i.id))}>Cancel invite</button>}
          </li>
        ))}
      </ul>
      {owner && (
        <form className="account-invite" onSubmit={invite} noValidate>
          <label htmlFor="invite-email">Invite a colleague</label>
          <input id="invite-email" className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} spellCheck={false} placeholder="name@company.com.au" />
          <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Sending…" : "Send invite"}</button>
        </form>
      )}
      {error && <p className="error-text" role="alert">{error}</p>}
    </section>
  );
}
