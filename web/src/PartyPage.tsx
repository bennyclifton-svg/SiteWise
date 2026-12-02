// The pages a person from outside the host organisation sees.
//
//   /p#t=…      the emailed link: one item, to read. Reply asks for a
//               sign-in link, which goes only to the address the item was
//               addressed to.
//   /p#s=…      the sign-in link: accept the terms once and continue.
//   /party      the projects this person's organisation is a party to.
//   /party/{project}[/{item}]   their list, what is waiting on them first,
//               and an item's sheet: read, reply, give a result when they
//               are its responder, lodge an item of their own.
//
// No workbench, no chat, no sign-up form. Tokens ride in the fragment,
// which the browser never sends to a server; each is posted once and
// cleared from the address bar. Every date, number and lateness shown is
// the server's.

import { useCallback, useEffect, useState, type ReactNode } from "react";
import { ApiError, request } from "./api";
import { TraceBand } from "./TracePage";
import { Wordmark } from "./Wordmark";
import "./register.css";

interface Result { outcome: string; days_granted?: number | null; approved_cents?: number | null; reasons?: string; assessed_on?: string | null; held?: boolean }
interface Message { id: string; at: string; author: string; side: "host" | "party"; recorded_for?: string; body: string; formal?: boolean; result?: Result | null; superseded?: boolean; to?: string[]; cc?: string[] }
interface Details {
  direction?: string; ref?: string; raised_by?: string; received_on?: string | null; raised_on?: string | null; cause?: string; delay_from?: string | null; delay_to?: string | null;
  days_claimed?: number | null; body?: string; question?: string; description?: string; claimed_cents?: number | null; answer?: string; result?: Result | null;
}
interface Item {
  id: string; kind: string; label: string; title: string; status: string; version: number; due?: string; due_basis?: string; late_days?: number;
  with: string; roles: string[]; details: Details; waiting: boolean; messages: Message[]; last_activity?: string;
}
interface TypeWords { kind: string; label: string; plural: string; period: string; guidance: Record<string, string>; results: { id: string; label: string; words: string }[] }
interface ProjectView { project: { id: string; name: string; host: string; level: string }; items: Item[]; today: string; email: string; types?: TypeWords[] }

const KIND: Record<string, string> = { rfi: "RFI", eot_claim: "EOT claim", variation_claim: "Variation claim", delay_notice: "Notice of delay", instruction: "Instruction", letter: "Letter" };
const RAISE = ["rfi", "letter", "delay_notice", "eot_claim", "variation_claim"];
const GONE = "This link has expired or been used. Ask the person who sent it for a new one, or sign in.";

const longDate = (iso?: string | null) => {
  if (!iso) return "";
  const [y, m, d] = iso.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString("en-AU", { weekday: "long", day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
};
const stamp = (at: string) => {
  const d = new Date(at);
  if (Number.isNaN(d.getTime())) return at;
  return `${d.toLocaleTimeString("en-AU", { hour: "numeric", minute: "2-digit", timeZone: "Australia/Sydney" })}, ${d.toLocaleDateString("en-AU", { weekday: "long", day: "numeric", month: "long", year: "numeric", timeZone: "Australia/Sydney" })}`;
};
const money = (c?: number | null) => c == null ? "" : `${c < 0 ? "-" : ""}$${Math.floor(Math.abs(c) / 100).toLocaleString("en-AU")}.${String(Math.abs(c) % 100).padStart(2, "0")}`;
const statusWords = (s: string) => { const w = s.replaceAll("_", " "); return w.charAt(0).toUpperCase() + w.slice(1); };

function resultWords(kind: string, r: Result | null | undefined, d: Details): string {
  if (!r) return "";
  if (r.outcome === "rejected") return "Rejected";
  if (r.outcome === "more_information") return "More information asked for";
  if (kind === "eot_claim") return `${r.days_granted ?? 0}${d.days_claimed != null ? ` of ${d.days_claimed}` : ""} days granted`;
  if (r.outcome === "approved") return `Approved at ${money(r.approved_cents)}${r.held ? ", waiting for the principal's approval" : ""}`;
  return "Answered";
}

function Shell({ title, meta, children, actions }: { title: string; meta?: ReactNode; children: ReactNode; actions?: ReactNode }) {
  return <div className="trace-home guest-page">
    <header className="trace-home-bar"><Wordmark height={28} /></header>
    <main id="main" className="trace-home-sheet">
      <TraceBand title={title} meta={meta} actions={actions} />
      <div className="trace-home-body">{children}</div>
    </main>
  </div>;
}

/** The item itself: its particulars, its words, its result and its thread. */
function ItemBody({ item }: { item: Item }) {
  const d = item.details;
  const row = (label: string, value?: ReactNode) => value ? <div className="pf-row"><span className="pf-label">{label}</span><span className="pf-value">{value}</span></div> : null;
  const words = d.question || d.body || d.cause || d.description;
  const dueWords = item.due ? `${longDate(item.due)}${item.due_basis === "default" ? " (SiteWise's default period; check your contract)" : item.due_basis === "project" ? " (the project's period)" : ""}` : "";
  return <>
    <section className="guest-section" aria-label="Particulars">
      <h2 className="guest-head">Particulars</h2>
      <div className="pf-grid register-grid">
        {row("Type", KIND[item.kind] ?? item.kind)}
        {row("Status", `${statusWords(item.status)}${item.with ? ` · with ${item.with === "You" ? "you" : item.with}` : ""}`)}
        {row("From", d.direction === "out" ? "" : d.raised_by)}
        {row(d.direction === "out" ? "Lodged" : "Received", longDate(d.received_on ?? d.raised_on))}
        {row("Response due", dueWords && <>{dueWords}{item.late_days ? <span className="register-late"> · {item.late_days} {item.late_days === 1 ? "day" : "days"} late</span> : null}</>)}
        {row("Delay from", longDate(d.delay_from))}
        {row("Delay to", longDate(d.delay_to))}
        {row("Days claimed", d.days_claimed != null ? String(d.days_claimed) : "")}
        {row("Amount claimed", money(d.claimed_cents))}
        {row("Their ref", d.ref)}
      </div>
    </section>
    {words && <section className="guest-section" aria-label="Words"><h2 className="guest-head">{item.kind === "rfi" ? "Question" : KIND[item.kind] ?? "Item"}</h2>
      <blockquote className="register-quote">{words}</blockquote></section>}
    {(d.result || d.answer) && <section className="guest-section" aria-label="Result"><h2 className="guest-head">{d.result ? "Result" : "Answer"}</h2>
      {d.result && <p><span className="register-chip register-result-chip" data-outcome={d.result.outcome}>{resultWords(item.kind, d.result, d)}</span>
        {d.result.assessed_on ? <span className="register-muted"> · {longDate(d.result.assessed_on)}</span> : null}</p>}
      {(d.result?.reasons || d.answer) && <blockquote className="register-quote">{d.result?.reasons || d.answer}</blockquote>}
    </section>}
    <section className="guest-section" aria-label="Responses"><h2 className="guest-head">Responses</h2>
      {item.messages.length === 0 && <p className="guest-note">No responses addressed to you yet.</p>}
      {item.messages.map(m => <article key={m.id} className="register-message" data-side={m.side} data-superseded={m.superseded || undefined}>
        <p className="register-message-head"><strong>{m.recorded_for || m.author}</strong><span className="register-muted"> · {stamp(m.at)}</span>
          {m.formal && <> <span className="register-chip register-result-chip" data-outcome={m.result?.outcome}>{resultWords(item.kind, m.result, d)}</span></>}
          {m.superseded && <span className="register-muted"> · superseded</span>}</p>
        {m.body && <blockquote className="register-quote">{m.body}</blockquote>}
      </article>)}
    </section>
  </>;
}

/** /p#t=…: the emailed link. One item, to read; Reply mails a sign-in link. */
function LinkPage({ token }: { token: string }) {
  const [view, setView] = useState<{ item: Item; host: string; project: string; email: string } | null>(null);
  const [error, setError] = useState("");
  const [asked, setAsked] = useState(false);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let stopped = false;
    (async () => {
      try {
        if (token) await request("POST", "/party/link", { token });
        const v = await request<{ item: Item; host: string; project: string; email: string }>("GET", "/party/link");
        if (!stopped) setView(v);
      } catch (e) { if (!stopped) setError(e instanceof ApiError && e.status !== 401 && e.message ? e.message : GONE); }
    })();
    return () => { stopped = true; };
  }, [token]);
  if (!view) return <Shell title="SiteWise">{error ? <p role="alert">{error}</p> : <p role="status">Opening…</p>}</Shell>;
  const { item } = view;
  return <Shell title={`${item.label} ${item.title}`.trim()} meta={<>{view.project} · from {view.host} · addressed to {view.email}</>}>
    <ItemBody item={item} />
    <section className="guest-section" aria-label="Reply">
      {asked
        ? <p role="status">A sign-in link is on its way to {view.email}. Open it within the hour to reply. This page stays as it is.</p>
        : <><p><button type="button" className="btn btn-primary" disabled={busy} onClick={() => {
          setBusy(true);
          void request("POST", "/party/link/signin", {}).then(() => setAsked(true)).catch(e => setError(e instanceof ApiError && e.message ? e.message : "Not sent. Try again.")).finally(() => setBusy(false));
        }}>Reply</button></p>
          <p className="guest-note">To reply, SiteWise sends a sign-in link to {view.email}. There is no form to fill in, and nothing to pay.</p></>}
      {error && <p role="alert">{error}</p>}
    </section>
  </Shell>;
}

/** /p#s=…: the sign-in link. The terms are accepted here, once. */
function SignInPage({ token }: { token: string }) {
  const [agree, setAgree] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const go = () => {
    setBusy(true); setError("");
    void request<{ project: string; item: string }>("POST", "/party/session", { token, accept_terms: agree })
      .then(v => { window.location.replace(`/party/${v.project}/${v.item}`); })
      .catch(e => { setError(e instanceof ApiError && e.message ? e.message : GONE); setBusy(false); });
  };
  return <Shell title="Sign in to reply">
    <section className="guest-section">
      <p>This signs you in to SiteWise with the address the item was sent to. Your record of what is addressed to you stays yours to read and export.</p>
      <p><label className="register-toggle"><input type="checkbox" checked={agree} onChange={e => setAgree(e.target.checked)} /> I accept the <a href="/terms" target="_blank" rel="noreferrer">Terms of Service</a> and <a href="/privacy" target="_blank" rel="noreferrer">Privacy Policy</a></label></p>
      <p><button type="button" className="btn btn-primary" disabled={busy || !agree} onClick={go}>Continue</button></p>
      {error && <p role="alert">{error}</p>}
    </section>
  </Shell>;
}

/** /party: the projects this organisation is a party to. */
function ProjectsPage() {
  const [projects, setProjects] = useState<{ id: string; name: string; host: string; level: string }[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    request<{ projects: { id: string; name: string; host: string; level: string }[] }>("GET", "/party/projects").then(v => setProjects(v.projects))
      .catch(e => setError(e instanceof ApiError && e.status === 401 ? "signin" : "The projects could not be read. Reload to try again."));
  }, []);
  return <Shell title="Projects you are a party to" meta="Items addressed to you on other organisations' projects">
    {error === "signin" ? <p>You are signed out. <a href="/">Sign in</a>, or open the link in an item's email.</p> : error ? <p role="alert">{error}</p>
      : !projects ? <p role="status">Opening…</p>
        : projects.length === 0 ? <p>Nothing has been addressed to you yet.</p>
          : <ul className="guest-asked">{projects.map(p => <li key={p.id}><a href={`/party/${p.id}`}><strong>{p.name}</strong></a><span className="guest-note"> · hosted by {p.host}{p.level !== "party" ? ` · partner, ${p.level === "project" ? "whole project" : "register"}` : ""}</span></li>)}</ul>}
    <p className="guest-note"><a href="/">Your own SiteWise projects</a></p>
  </Shell>;
}

/** The reply form, and for the item's responder the result. */
function Respond({ project, item, types, onDone }: { project: string; item: Item; types?: TypeWords[]; onDone: (next: Item) => void }) {
  const responder = item.roles.includes("responder");
  const options = responder ? types?.find(t => t.kind === item.kind)?.results ?? [] : [];
  const [body, setBody] = useState("");
  const [outcome, setOutcome] = useState("");
  const [days, setDays] = useState("");
  const [amount, setAmount] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  if (item.status === "withdrawn") return null;
  const send = () => {
    const payload: Record<string, unknown> = { version: item.version, body: body.trim() };
    if (outcome) {
      // An RFI's or a letter's result is its outcome alone; a claim's carries its reasons.
      const result: Record<string, unknown> = item.kind === "eot_claim" || item.kind === "variation_claim" ? { outcome, reasons: body.trim() } : { outcome };
      if (item.kind === "eot_claim" && (outcome === "granted" || outcome === "granted_in_part")) result.days_granted = Number(days);
      if (item.kind === "eot_claim" && outcome === "rejected") result.days_granted = 0;
      payload.result = result;
      if (outcome === "approved") payload.approved = amount.trim();
    }
    setBusy(true); setError("");
    void request<Item>("POST", `/party/projects/${project}/items/${item.id}/messages`, payload)
      .then(next => { setBody(""); setOutcome(""); setDays(""); setAmount(""); onDone(next); })
      .catch(e => setError(e instanceof ApiError && e.message ? e.message : "Not sent. Try again."))
      .finally(() => setBusy(false));
  };
  const needsDays = item.kind === "eot_claim" && (outcome === "granted" || outcome === "granted_in_part");
  const why = !body.trim() && !outcome ? "Write your reply." : needsDays && !(Number.isInteger(Number(days)) && Number(days) >= 1) ? "Give the days granted."
    : outcome === "approved" && !amount.trim() ? "Give the amount approved." : "";
  return <section className="guest-section" aria-label="Reply"><h2 className="guest-head">{responder && options.length ? "Your response" : "Reply"}</h2>
    {responder && options.length > 0 && <fieldset className="register-outcomes"><legend className="guest-note">You are this item's responder. A result decides it; a reply without one is correspondence.</legend>
      <label className="register-toggle"><input type="radio" name="outcome" checked={outcome === ""} onChange={() => setOutcome("")} /> Reply only</label>
      {options.map(o => <label key={o.id} className="register-toggle"><input type="radio" name="outcome" checked={outcome === o.id}
        onChange={() => { setOutcome(o.id); if (!body.trim() || options.some(x => x.words === body)) setBody(o.words); }} /> {o.label}</label>)}
    </fieldset>}
    {needsDays && <label className="register-field">Days granted{item.details.days_claimed != null ? ` (of ${item.details.days_claimed} claimed)` : ""}
      <input type="number" min={1} max={3650} className="input register-days-input" value={days} onChange={e => setDays(e.target.value)} aria-label="Days granted" /></label>}
    {outcome === "approved" && <label className="register-field">Amount approved, in dollars
      <input className="input register-money-input" inputMode="decimal" value={amount} maxLength={20} onChange={e => setAmount(e.target.value)} aria-label="Amount approved" /></label>}
    <textarea className="register-body" aria-label="Reply" value={body} maxLength={8000} rows={4} placeholder={outcome ? "Your reasons" : "Write a reply"} onChange={e => setBody(e.target.value)} />
    <p><button type="button" className="btn btn-primary btn-small" disabled={busy || !!why} title={why || undefined} onClick={send}>{outcome ? "Send result" : "Send reply"}</button>
      <span className="guest-note"> It is recorded with the time it was sent and cannot be edited afterwards.</span></p>
    {error && <p role="alert">{error}</p>}
  </section>;
}

/** Lodging an item: the type, a subject, its words and its few figures. */
function Raise({ project, types, onDone, onCancel }: { project: string; types?: TypeWords[]; onDone: (item: Item) => void; onCancel: () => void }) {
  const [kind, setKind] = useState("rfi");
  const [f, setF] = useState({ title: "", words: "", delay_from: "", delay_to: "", days_claimed: "", claimed: "", ref: "" });
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const type = types?.find(t => t.kind === kind);
  const guide = type?.guidance ?? {};
  const wordsKey = kind === "rfi" ? "question" : kind === "letter" ? "body" : kind === "variation_claim" ? "description" : "cause";
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  const send = () => {
    setBusy(true); setError("");
    const body: Record<string, unknown> = { kind, title: f.title.trim(), words: f.words, ref: f.ref.trim() };
    if (kind === "delay_notice" || kind === "eot_claim") body.delay_from = f.delay_from || null;
    if (kind === "eot_claim") body.delay_to = f.delay_to || null;
    if ((kind === "eot_claim" || kind === "variation_claim") && f.days_claimed !== "") body.days_claimed = Number(f.days_claimed);
    if (kind === "variation_claim") body.claimed = f.claimed.trim();
    void request<Item>("POST", `/party/projects/${project}/items`, body).then(onDone)
      .catch(e => setError(e instanceof ApiError && e.message ? e.message : "Not lodged. Try again.")).finally(() => setBusy(false));
  };
  return <section className="guest-section" aria-label="Lodge an item"><h2 className="guest-head">Lodge an item</h2>
    <div className="register-reply-fields">
      <label className="register-field">Type <select className="input" value={kind} onChange={e => setKind(e.target.value)} aria-label="Type">{RAISE.map(k => <option key={k} value={k}>{KIND[k]}</option>)}</select></label>
      {type && <p className="guest-note">{type.period}</p>}
      <label className="register-field">Subject <input className="input" value={f.title} maxLength={200} placeholder={guide.title} onChange={set("title")} aria-label="Subject" /></label>
      <label className="register-field">{kind === "rfi" ? "Question" : kind === "letter" ? "Letter" : kind === "variation_claim" ? "What it is for" : "Cause"}
        <textarea className="register-body" value={f.words} maxLength={8000} rows={5} placeholder={guide[wordsKey]} onChange={set("words")} aria-label="Words" /></label>
      {(kind === "delay_notice" || kind === "eot_claim") && <label className="register-field">Delay from <input type="date" className="input register-date" value={f.delay_from} onChange={set("delay_from")} aria-label="Delay from" /></label>}
      {kind === "eot_claim" && <label className="register-field">Delay to <input type="date" className="input register-date" value={f.delay_to} onChange={set("delay_to")} aria-label="Delay to" /></label>}
      {(kind === "eot_claim" || kind === "variation_claim") && <label className="register-field">Days claimed <input type="number" min={0} max={3650} className="input register-days-input" value={f.days_claimed} placeholder={guide.days_claimed} onChange={set("days_claimed")} aria-label="Days claimed" /></label>}
      {kind === "variation_claim" && <label className="register-field">Amount claimed, in dollars <input className="input register-money-input" inputMode="decimal" value={f.claimed} maxLength={20} placeholder={guide.claimed} onChange={set("claimed")} aria-label="Amount claimed" /></label>}
      <label className="register-field">Your reference <input className="input" value={f.ref} maxLength={100} placeholder={guide.ref} onChange={set("ref")} aria-label="Your reference" /></label>
    </div>
    <p><button type="button" className="btn btn-primary btn-small" disabled={busy || !f.title.trim()} onClick={send}>Lodge</button>{" "}
      <button type="button" className="cell-link" onClick={onCancel}>Cancel</button>
      <span className="guest-note"> SiteWise numbers it and records the time it was received. It cannot be edited afterwards; a mistake is fixed by withdrawing it and lodging another.</span></p>
    {error && <p role="alert">{error}</p>}
  </section>;
}

/** /party/{project}[/{item}]: the party's list and an item's sheet. */
function ProjectPage({ project, itemId }: { project: string; itemId: string }) {
  const [view, setView] = useState<ProjectView | null>(null);
  const [error, setError] = useState("");
  const [open, setOpen] = useState(itemId);
  const [raising, setRaising] = useState(false);
  const [note, setNote] = useState("");
  const load = useCallback(() => {
    request<ProjectView>("GET", `/party/projects/${project}/items`).then(setView)
      .catch(e => setError(e instanceof ApiError && e.status === 401 ? "signin" : e instanceof ApiError && e.status === 404 ? "Nothing on this project is addressed to you." : "The items could not be read. Reload to try again."));
  }, [project]);
  useEffect(load, [load]);
  const go = (id: string) => { setOpen(id); setRaising(false); setNote(""); history.replaceState(null, "", id ? `/party/${project}/${id}` : `/party/${project}`); };
  if (error === "signin") return <Shell title="SiteWise"><p>You are signed out. <a href="/">Sign in</a>, or open the link in an item's email.</p></Shell>;
  if (error) return <Shell title="SiteWise"><p role="alert">{error}</p><p><a href="/party">Projects you are a party to</a></p></Shell>;
  if (!view) return <Shell title="SiteWise"><p role="status">Opening…</p></Shell>;
  const item = view.items.find(i => i.id === open);
  const replace = (next: Item) => setView({ ...view, items: view.items.map(i => i.id === next.id ? next : i) });
  if (item) {
    const raiser = item.roles.includes("raiser");
    return <Shell title={`${item.label} ${item.title}`.trim()} meta={<><a href={`/party/${project}`} onClick={e => { e.preventDefault(); go(""); }}>{view.project.name}</a> · hosted by {view.project.host}</>}
      actions={<a className="btn btn-small" href={`/api/party/projects/${project}/items/${item.id}/export`}>Export as PDF</a>}>
      {note && <p className="reg-notice" role="status">{note}</p>}
      <ItemBody item={item} />
      <Respond key={`${item.id}-${item.version}-${item.messages.length}`} project={project} item={item} types={view.types} onDone={next => { replace(next); setNote("Sent. It is on the item's record."); }} />
      {raiser && item.status !== "withdrawn" && <p className="guest-note"><button type="button" className="cell-link" onClick={() => {
        void request<Item>("POST", `/party/projects/${project}/items/${item.id}/withdraw`, { version: item.version }).then(next => { replace(next); setNote("Withdrawn."); })
          .catch(e => setNote(e instanceof ApiError && e.message ? e.message : "Not withdrawn. Try again."));
      }}>Withdraw this item</button> if it was lodged in error; then lodge another.</p>}
    </Shell>;
  }
  const waiting = view.items.filter(i => i.waiting).length;
  return <Shell title={view.project.name} meta={<>hosted by {view.project.host} · signed in as {view.email} · <a href="/party">All projects</a></>}
    actions={!raising ? <button type="button" className="btn btn-primary btn-small" onClick={() => setRaising(true)}>Lodge an item</button> : undefined}>
    {raising && <Raise project={project} types={view.types} onCancel={() => setRaising(false)} onDone={created => { setView({ ...view, items: [created, ...view.items] }); setRaising(false); go(created.id); setNote(`Received ${stamp(new Date().toISOString())}. ${created.label}.`); }} />}
    <section className="guest-section" aria-label="Items">
      <h2 className="guest-head">{waiting > 0 ? `${waiting} waiting on you` : "Nothing is waiting on you"}</h2>
      {view.items.length === 0 ? <p className="guest-note">Nothing has been addressed to you on this project yet.</p> : <div className="register-scroll"><table className="register-table" aria-label="Items addressed to you">
        <thead><tr><th scope="col">No.</th><th scope="col">Subject</th><th scope="col">With</th><th scope="col">Due</th><th scope="col">Status</th></tr></thead>
        <tbody>{view.items.map(i => <tr key={i.id} tabIndex={0} data-waiting={i.waiting || undefined} onClick={() => go(i.id)} onKeyDown={e => { if (e.key === "Enter") go(i.id); }}>
          <th scope="row" className="register-no">{i.label || KIND[i.kind]}</th>
          <td><span className="register-value">{i.title}</span></td>
          <td>{i.with === "You" ? <strong>You</strong> : i.with || "—"}</td>
          <td className="register-date-cell">{i.due ?? "—"}{i.late_days ? <span className="register-late"> · {i.late_days} {i.late_days === 1 ? "day" : "days"} late</span> : null}</td>
          <td>{statusWords(i.status)}{i.details.result ? ` · ${resultWords(i.kind, i.details.result, i.details)}` : ""}</td>
        </tr>)}</tbody>
      </table></div>}
    </section>
  </Shell>;
}

/** The route, from the path and the fragment. A token is read once and leaves the address bar. */
function readRoute() {
  const hash = new URLSearchParams(window.location.hash.slice(1));
  const t = hash.get("t") ?? "", s = hash.get("s") ?? "";
  if (t || s) history.replaceState(null, "", window.location.pathname);
  const parts = window.location.pathname.split("/").filter(Boolean);
  return { t, s, link: parts[0] === "p", project: parts[0] === "party" ? parts[1] ?? "" : "", item: parts[0] === "party" ? parts[2] ?? "" : "" };
}

export default function PartyPage() {
  const [route, setRoute] = useState(readRoute);
  // A second link opened in the same tab changes only the fragment, which
  // loads nothing: take the new token and show its page.
  useEffect(() => {
    const again = () => { if (window.location.hash.length > 1) setRoute(readRoute()); };
    window.addEventListener("hashchange", again);
    return () => window.removeEventListener("hashchange", again);
  }, []);
  if (route.s) return <SignInPage key={route.s} token={route.s} />;
  if (route.link) return <LinkPage key={route.t} token={route.t} />;
  if (route.project) return <ProjectPage project={route.project} itemId={route.item} />;
  return <ProjectsPage />;
}
