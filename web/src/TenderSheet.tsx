// The Tender sheet (docs/plans/2026-11-26-tender-management.md, 6.2): one
// package's tender period, opened from its Procurement row. It is laid out
// as the register's sheet: the breadcrumb, one header row with the status
// chips, one primary action and the three dots, then bands. Every status,
// its words and every date are Go's; nothing here calls Jev or the model.
// Release is the PM's press in its dialog; chat only opens that dialog.

import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError } from "./api";
import { ConfirmDialog } from "./ConfirmDialog";
import { registerDialog } from "./chatView";
import { BackButton, MoreMenu, PagePrimaryAction, type MenuItem } from "./PageActions";
import { Band } from "./RegisterSheet";
import {
  clockWords, closingWords, shortDate, startingClosing, tenderApi, zoneWords,
  type Closing, type Tenderer, type TenderSheet as Sheet,
} from "./tenderPeriodApi";
import "./register.css";

interface Props {
  projectId: string;
  pkg: string;
  /** The row's name on Procurement, until the sheet has read its own. */
  label: string;
  tick: number;
  documents: { id: string; title: string }[];
  onBack: () => void;
  onOpenPrices: () => void;
  onOpenReport: (id: string) => void;
  onSignedOut: () => void;
}

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const live = (t: Tenderer) => t.invited && !t.declined_at;

export function TenderSheet({ projectId, pkg, label, tick, documents, onBack, onOpenPrices, onOpenReport, onSignedOut }: Props) {
  const [sheet, setSheet] = useState<Sheet | null>(null);
  const [error, setError] = useState("");
  const [loadError, setLoadError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  const [releasing, setReleasing] = useState(false);
  const [declining, setDeclining] = useState<Tenderer | null>(null);

  useEffect(() => {
    let stopped = false;
    tenderApi.sheet(projectId, pkg).then(s => { if (!stopped) { setSheet(s); setLoadError(""); } }).catch(e => {
      if (stopped) return;
      if (e instanceof ApiError && e.status === 401) onSignedOut();
      else setLoadError(e instanceof ApiError && e.status === 404 ? "This package is no longer on Procurement." : "Could not load the tender. Try again.");
    });
    return () => { stopped = true; };
  }, [projectId, pkg, tick, reload, onSignedOut]);

  // Chat opens the Release dialog filled in (checkTenderDialog); the PM presses Release.
  const canRelease = sheet?.tender.status === "issued";
  const openRelease = useRef(() => undefined as void);
  openRelease.current = () => { if (canRelease) setReleasing(true); };
  // It registers once the sheet has read, so a chat move waits for it.
  const loaded = !!sheet;
  useEffect(() => loaded ? registerDialog(`release:${pkg}`, { open: () => openRelease.current() }) : undefined, [pkg, loaded]);

  const fail = useCallback((e: unknown, fallback: string) => {
    if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
    setError(e instanceof ApiError && e.message && e.status !== 0 && e.status < 500 ? e.message : fallback);
    setReload(n => n + 1);
  }, [onSignedOut]);
  const run = async (work: () => Promise<unknown>, done: string, fallback: string) => {
    setBusy(true); setError(""); setNotice("");
    try { await work(); setNotice(done); setReload(n => n + 1); }
    catch (e) { fail(e, fallback); } finally { setBusy(false); }
  };

  const title = sheet?.package_title || label;
  const back = <PagePrimaryAction surface="procurement">
    <BackButton before={[{ label: "Procurement", onClick: onBack }]} to={title} onClick={onOpenPrices} here="Tender" title={`Open the prices for ${title}`} />
  </PagePrimaryAction>;
  if (!sheet) return <section className="register-sheet tender-sheet" aria-label="Tender">{back}
    {loadError ? <div className="banner" role="alert"><p>{loadError}</p><button type="button" className="btn btn-small" onClick={() => { setLoadError(""); setReload(n => n + 1); }}>Try again</button></div>
      : <p role="status">Opening…</p>}</section>;

  const { tender: t, particulars: p } = sheet;
  const released = !!t.released_at;
  const ref = p.report_title ? `${p.report_title}${p.issue_number ? `, issue ${p.issue_number}` : ""}` : "";
  const going = sheet.tenderers.filter(live);
  const items: MenuItem[] = [
    ...(p.report_id ? [{ label: `Open ${p.report_title || "the request"}`, icon: null, onSelect: () => onOpenReport(p.report_id!) }] : []),
    { label: "Open prices", icon: null, onSelect: onOpenPrices },
  ];
  const why = canRelease ? (sheet.release.ready ? `Release to ${plural(going.length, "firm")}: each gets its own email and link.` : sheet.release.blockers.join(" ")) : "";

  const setClosing = (c: Closing) => void run(() => tenderApi.set(projectId, pkg, c, t.version), "Saved.", "Could not save the closing. Try again.");
  const decline = (f: Tenderer, declined: boolean, reason = "") =>
    run(() => tenderApi.decline(projectId, pkg, f.firm_id, declined, reason), declined ? `${f.firm_name} declined.` : `${f.firm_name} is invited again.`, "Could not save. Try again.");
  const saveEmail = (f: Tenderer, email: string) =>
    run(() => tenderApi.email(projectId, pkg, f.firm_id, email, f.firm_version), email ? `Saved the email for ${f.firm_name}.` : `Cleared the email for ${f.firm_name}.`, "Could not save the email. Try again.");

  return <section className="register-sheet tender-sheet" aria-label={`${title} tender`} aria-busy={busy}>
    {back}
    <header className="register-sheet-head"><div className="register-sheet-title">
      <h2>{title}{ref ? ` · ${ref}` : ""}</h2>
      <span className="register-chip register-status">{t.words}</span>
      {released && <span className="register-chip">{t.closes_at ? `Closes ${shortDay(t.closes_at)}, ${clockWords(t.closes_at)} ${zoneWords(t.closes_at)}` : "No closing date"}</span>}
    </div><span className="register-sheet-actions">
      <MoreMenu label={`${title} tender actions`} items={items} />
      {canRelease && <button type="button" className="btn btn-primary btn-small" disabled={busy} title={why} aria-describedby="tender-release-what" onClick={() => setReleasing(true)}>Release</button>}
    </span></header>
    {why && <p id="tender-release-what" className="register-send-what" role="status" data-tone={sheet.release.ready ? undefined : "alert"}>{why}</p>}
    {error && <div className="banner" role="alert"><p>{error}</p></div>}
    {notice && <p className="reg-notice" role="status">{notice}</p>}

    <Band title="Particulars"><div className="pf-grid register-grid">
      <Row label="Issued">{p.issued_at
        ? <>{ref}, {shortDate(p.issued_at)} {p.report_id && <button type="button" className="cell-link" onClick={() => onOpenReport(p.report_id!)}>Open</button>}</>
        : <>Not issued yet. {p.report_id && <button type="button" className="cell-link" onClick={() => onOpenReport(p.report_id!)}>Open {p.report_title || "the request"}</button>}</>}</Row>
      <Row label="Released">{t.released_at ? `${shortDate(t.released_at)}, ${clockWords(t.released_at)}` : "Not released"}</Row>
      {released
        ? <Row label="Closes">{t.closes_at ? closingWords(t.closes_at) : "No closing date"}</Row>
        : <ClosingFields key={`${t.version}`} start={startingClosing(sheet)} busy={busy || t.status === "awarded"} onSave={setClosing} />}
      {released && <Row label="Late tenders">{t.accept_late ? "Accepted, marked late" : "Refused after closing"}</Row>}
      <Row label="Validity to">{p.valid_until ? shortDate(p.valid_until) : p.validity_days ? `${p.validity_days} days from closing` : "Not stated"}</Row>
      <Row label="Contact">{p.contact || "Not stated"}</Row>
      <Row label="Questions close">{p.questions_close ? <>{shortDate(p.questions_close)}{p.questions_close_default && <span className="register-muted"> (default)</span>}</> : "Not set"}</Row>
    </div></Band>

    <Band title="Tenderers">
      {sheet.tenderers.length === 0 ? <p className="reg-empty">No firms invited. Name firms on the package's row in Procurement.</p>
        : <div className="tender-scroll"><table className="pl-table tender-firms">
          <thead><tr><th scope="col">Firm</th><th scope="col">Contact</th><th scope="col">Status</th><th scope="col">Opened</th><th scope="col">Addenda</th><th scope="col">Tender</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
          <tbody>{sheet.tenderers.map(f => <tr key={f.firm_id} data-declined={f.declined_at ? "" : undefined}>
            <th scope="row">{f.firm_name}{f.contact ? <span className="register-muted"> · {f.contact}</span> : null}</th>
            <td className="tender-email-cell"><EmailCell firm={f} busy={busy} onSave={email => void saveEmail(f, email)} /></td>
            <td><span className="register-chip" data-band={f.status === "late" || f.status === "send_failed" ? "late" : undefined}>{f.words}</span>
              {f.declined_reason && <span className="register-muted"> “{f.declined_reason}”</span>}</td>
            <td>{f.opened_at ? shortDate(f.opened_at) : "—"}</td>
            <td>—</td>
            <td>{f.tendered_at ? `${clockWords(f.tendered_at)} ${shortDate(f.tendered_at)}` : "—"}</td>
            <td className="pl-num tender-firm-action">{!f.invited ? null : f.declined_at
              ? <button type="button" className="table-action" disabled={busy || t.status === "awarded"} onClick={() => void decline(f, false)}>Undo decline</button>
              : !f.submission_id && t.status !== "awarded" && <button type="button" className="table-action" disabled={busy} onClick={() => setDeclining(f)}>Decline…</button>}</td>
          </tr>)}</tbody>
        </table></div>}
    </Band>

    <Band title="Queries"><p className="reg-empty">No queries</p></Band>
    <Band title="Addenda"><p className="reg-empty">No addenda issued</p></Band>

    <section className="report-section register-history-band">
      <div className="report-section-head section-band"><h3>History</h3></div>
      {sheet.history.length === 0 ? <p className="reg-empty">Nothing has happened on this tender yet.</p>
        : <ol className="register-timeline" aria-label="History">{sheet.history.map((h, i) => <li key={`${h.at}-${i}`} data-kind={h.kind} data-tone={h.kind === "declined" ? "muted" : undefined}>
          <span className="register-when">{shortDate(h.at)}</span>
          <span className="register-mark" aria-hidden="true" />
          <div className="register-what"><p className="register-line">{h.words}</p></div>
        </li>)}</ol>}
    </section>

    {releasing && <ReleaseDialog sheet={sheet} documents={documents} projectId={projectId} onCancel={() => setReleasing(false)}
      onReleased={words => { setReleasing(false); setError(""); setNotice(words); setReload(n => n + 1); }} onSignedOut={onSignedOut} />}
    {declining && <DeclineDialog firm={declining} busy={busy} onCancel={() => setDeclining(null)}
      onConfirm={reason => { const f = declining; setDeclining(null); void decline(f, true, reason); }} />}
  </section>;
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return <div className="pf-row"><span className="pf-label">{label}</span><span className="pf-value">{children}</span></div>;
}

/** "Fri 12 Dec" for the head's chip. */
function shortDay(iso: string): string {
  return new Intl.DateTimeFormat("en-AU", { timeZone: "Australia/Sydney", weekday: "short", day: "numeric", month: "short" }).format(new Date(iso)).replace(",", "");
}

// ClosingFields are the closing and the late switch before Release, saved
// as each changes. A cleared date is no closing; the time stays 5:00 pm
// unless the PM changes it.
function ClosingFields({ start, busy, onSave }: { start: Closing; busy: boolean; onSave: (c: Closing) => void }) {
  const [on, setOn] = useState(start.closes_on ?? "");
  const [time, setTime] = useState(start.closes_time);
  const save = (next: Partial<Closing>) => {
    const c: Closing = { closes_on: on || null, closes_time: time || "17:00", accept_late: start.accept_late, ...next };
    if (c.closes_on === start.closes_on && c.closes_time === start.closes_time && c.accept_late === start.accept_late) return;
    onSave(c);
  };
  return <>
    <div className="pf-row"><span className="pf-label">Closes</span><span className="pf-value">
      <input type="date" className="input register-date" aria-label="Closing date" value={on} disabled={busy}
        onChange={e => setOn(e.target.value)} onBlur={() => save({})} />
      <input type="time" className="input register-date" aria-label="Closing time" value={time} disabled={busy || !on}
        onChange={e => setTime(e.target.value)} onBlur={() => save({})} />
      <span className="register-muted">{on ? "Sydney time" : "No closing date"}</span>
      {on && <button type="button" className="cell-link" disabled={busy} onClick={() => { setOn(""); save({ closes_on: null }); }}>Clear</button>}
    </span></div>
    <label className="pf-row"><span className="pf-label">Late tenders</span><span className="pf-value">
      <input type="checkbox" checked={start.accept_late} disabled={busy} onChange={e => save({ accept_late: e.target.checked })} />
      <span>Accept late tenders</span></span></label>
  </>;
}

// EmailCell is the firm's contact email, the cell itself the field
// (DESIGN.md): it writes the firm record when it loses focus. A firm with
// none reads "add email" in the user's colour.
function EmailCell({ firm, busy, onSave }: { firm: Tenderer; busy: boolean; onSave: (email: string) => void }) {
  const [value, setValue] = useState(firm.email);
  useEffect(() => setValue(firm.email), [firm.email, firm.firm_version]);
  return <input type="email" className="tender-email" aria-label={`Email for ${firm.firm_name}`} value={value} placeholder="add email" maxLength={254} size={1}
    data-missing={firm.email ? undefined : ""} disabled={busy}
    onChange={e => setValue(e.target.value)}
    onKeyDown={e => { if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") { setValue(firm.email); } }}
    onBlur={() => { const v = value.trim(); if (v !== firm.email) onSave(v); }} />;
}

function DeclineDialog({ firm, busy, onCancel, onConfirm }: { firm: Tenderer; busy: boolean; onCancel: () => void; onConfirm: (reason: string) => void }) {
  const [reason, setReason] = useState("");
  return <ConfirmDialog tone="plain" title={`${firm.firm_name} declined?`} message="The firm is marked declined and gets no Release or addendum. Undo decline puts it back."
    confirmLabel="Mark declined" busy={busy} busyLabel="Saving…" onCancel={onCancel} onConfirm={() => onConfirm(reason.trim())}>
    <label className="register-field">Reason (optional)<input className="input" value={reason} maxLength={200} onChange={e => setReason(e.target.value)} aria-label="Reason" /></label>
  </ConfirmDialog>;
}

// ReleaseDialog is Release's one confirmation (plan 6.3): the closing, the
// late switch, each firm with the address it goes to, and the issued
// documents, listed and not attached. A firm with no email blocks it.
function ReleaseDialog({ sheet, documents, projectId, onCancel, onReleased, onSignedOut }: {
  sheet: Sheet; documents: { id: string; title: string }[]; projectId: string;
  onCancel: () => void; onReleased: (words: string) => void; onSignedOut: () => void;
}) {
  const start = startingClosing(sheet);
  const [on, setOn] = useState(start.closes_on ?? "");
  const [time, setTime] = useState(start.closes_time || "17:00");
  const [late, setLate] = useState(start.accept_late);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const going = sheet.tenderers.filter(live);
  const missing = going.filter(f => !f.email.trim());
  // The server's blockers, except the closing (chosen here) and no email (listed per firm below).
  const other = sheet.release.blockers.filter(b => !missing.some(f => b.includes(f.firm_name)));
  const p = sheet.particulars;
  const title = (id: string) => documents.find(d => d.id === id)?.title ?? "A filed document";
  const release = async () => {
    setSending(true); setError("");
    try {
      const r = await tenderApi.release(projectId, sheet.package_id, { closes_on: on || null, closes_time: time || "17:00", accept_late: late });
      const numbers = r.messages.flatMap(m => m.number ? [`TR-${String(m.number).padStart(3, "0")}`] : []);
      onReleased(`Released to ${plural(r.messages.length, "firm")}${numbers.length ? ` (${numbers.join(", ")})` : ""}. Each message is in Messages.`);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
      setError(e instanceof ApiError && e.message && e.status !== 0 && e.status < 500 ? e.message
        : e instanceof ApiError && e.status === 0 ? e.message : "Release did not go. Nothing was sent. Try again.");
    } finally { setSending(false); }
  };
  const n = going.length;
  return <ConfirmDialog tone="plain" title={`Release ${sheet.package_title}?`}
    message={`Each firm gets its own email with the transmittal and its own link, sent together or not at all. You are copied in.`}
    confirmLabel={`Release to ${plural(n, "firm")}`} busy={sending} busyLabel="Releasing…" confirmDisabled={missing.length > 0 || other.length > 0 || n === 0}
    onCancel={onCancel} onConfirm={() => void release()}>
    <div className="tender-release">
      <fieldset className="tender-release-closing"><legend>Closing</legend>
        <label>Date <input type="date" className="input" aria-label="Closing date" value={on} onChange={e => setOn(e.target.value)} /></label>
        <label>Time <input type="time" className="input" aria-label="Closing time" value={time} disabled={!on} onChange={e => setTime(e.target.value)} /></label>
        {on ? <button type="button" className="cell-link" onClick={() => setOn("")}>No closing date</button> : <span className="register-muted">No closing date: nothing will be late.</span>}
        <span className="register-muted">{on ? "Sydney time" : ""}</span>
        <label className="tender-release-late"><input type="checkbox" checked={late} onChange={e => setLate(e.target.checked)} /> Accept late tenders</label>
      </fieldset>
      <h3>Goes to</h3>
      {n === 0 ? <p className="send-error">No firm to release to. Invite one on Procurement.</p>
        : <ul className="tender-release-firms">{going.map(f => <li key={f.firm_id}>{f.firm_name}: {f.email.trim()
          ? <span>{f.email}</span>
          : <span className="send-error" role="alert">Add an email for {f.firm_name}, or remove it.</span>}</li>)}</ul>}
      {other.map(b => <p key={b} className="send-error" role="alert">{b}</p>)}
      <h3>{p.report_title || "The request"}{p.issue_number ? `, issue ${p.issue_number}` : ""}</h3>
      {p.document_ids.length === 0 ? <p className="register-muted">The issued request only; it lists no other documents.</p>
        : <ul className="tender-release-docs">{p.document_ids.map(id => <li key={id}>{title(id)}</li>)}</ul>}
      <p className="register-muted">Firms download these from their link; nothing is attached.</p>
      {error && <p className="send-error" role="alert">{error}</p>}
    </div>
  </ConfirmDialog>;
}
