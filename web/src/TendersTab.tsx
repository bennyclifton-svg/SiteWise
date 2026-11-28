// The Tenders tab (docs/plans/2026-11-29-tender-assembly.md, 4.4): every
// live package with a tender row or a tender document, one row each, read
// from the board's tender figures (Go's) in the same round trip as the
// rest of Procurement. A row opens its Tender page. New tender starts one
// on a package, a catalogue discipline or a title of the PM's own; it
// sends nothing and calls neither Jev nor the model.

import { useState } from "react";
import { ApiError, type Option } from "./api";
import { ConfirmDialog } from "./ConfirmDialog";
import type { PackageRecord } from "./packageApi";
import type { SavedReport } from "./reportApi";
import { listsTender, firmsWords, newTenderBody, queriesWords, closesIn, STATUS_WORD } from "./tenderAssembly";
import { tenderApi, type PackageTender } from "./tenderPeriodApi";
import { cellClosing, cellDay } from "./tenderTime";
import type { TenderDocument } from "./TenderSheet";

export function TendersTab({ live, tenders, reports, documents, label, onOpen, onOpenReport, onOpenDocument, onNew }: {
  live: PackageRecord[]; tenders: Record<string, PackageTender>; reports: SavedReport[]; documents: TenderDocument[];
  label: (p: PackageRecord) => string;
  onOpen: (pkg: string) => void; onOpenReport: (id: string) => void; onOpenDocument?: (id: string) => boolean; onNew: () => void;
}) {
  const rows = live.filter(p => !p.group_id).filter(p => listsTender(tenders[p.id])).sort((a, b) => label(a).localeCompare(label(b)));
  // A combined member's tender is its group's, so only the group is listed.
  // A click on the row opens its Tender page; a link inside does its own job.
  const open = (pkg: string, target: EventTarget) => { if (!(target as HTMLElement).closest("button,a")) onOpen(pkg); };
  const title = (t: PackageTender) => t.request_kind === "document"
    ? documents.find(d => d.id === t.request_id)?.title ?? "Your own document"
    : t.request_title || reports.find(r => r.id === t.request_id)?.title || "";
  if (rows.length === 0) return <div className="tenders-empty" role="note">
    <p>A tender sends one package's documents to the firms you name, each with its own link to download them and lodge a price. Its queries, addenda and the tenders that come back are kept on its page.</p>
    <button type="button" className="btn btn-small" onClick={onNew}><span aria-hidden="true">+</span> New tender</button>
  </div>;
  return <table className="procurement-table tenders-table" aria-label="Tenders">
    <thead><tr>{["Package", "Document", "Status", "Released", "Closes", "Firms", "Queries", "Addenda"].map(h => <th key={h} scope="col">{h}</th>)}</tr></thead>
    <tbody>{rows.map(p => {
      const t = tenders[p.id];
      const doc = title(t);
      const days = closesIn(t.words);
      return <tr key={p.id} className="tenders-row" onClick={e => open(p.id, e.target)}>
        <th scope="row" className="discipline-cell"><button type="button" className="cell-link" aria-label={`Open the tender for ${label(p)}`} onClick={() => onOpen(p.id)}>{label(p)}</button></th>
        <td>{!t.request_id ? <span className="register-muted">Not chosen</span>
          : t.request_kind === "document" ? <button type="button" className="cell-link" title="Open the document" onClick={() => { if (!onOpenDocument?.(t.request_id!)) onOpen(p.id); }}>{doc}</button>
          : <button type="button" className="cell-link" title={`Open ${doc}`} onClick={() => onOpenReport(t.request_id!)}>{doc}</button>}</td>
        <td>{STATUS_WORD[t.status]}</td>
        <td>{t.released_at ? cellDay(t.released_at) : "—"}</td>
        <td>{t.closes_at ? <><Closing words={cellClosing(t.closes_at)} />{days && <span className="tenders-days">{days}</span>}</> : "—"}</td>
        <td>{firmsWords(t)}</td>
        <td>{queriesWords(t)}</td>
        <td>{t.addenda || "—"}</td>
      </tr>;
    })}</tbody>
  </table>;
}

/** "11 Dec 2099, 5 pm" that breaks only after the comma in a narrow column. */
function Closing({ words }: { words: string }) {
  const [day, clock] = words.split(", ");
  return <><span className="tenders-when">{day}</span>, <span className="tenders-when">{clock}</span></>;
}

// NewTenderDialog picks what the tender is for: a live package not yet
// released, a catalogue discipline with no row yet, or a title typed here
// (works or services). Create tender makes the tender row (and the package
// first when it is new) in one request, then the Tender page opens.
export function NewTenderDialog({ projectId, live, tenders, disciplines, label, onCancel, onCreated, onSignedOut }: {
  projectId: string; live: PackageRecord[]; tenders: Record<string, PackageTender>; disciplines: Option[];
  label: (p: PackageRecord) => string;
  onCancel: () => void; onCreated: (pkg: string) => void; onSignedOut: () => void;
}) {
  const [value, setValue] = useState("");
  const [title, setTitle] = useState("");
  const [kind, setKind] = useState<"works" | "services">("works");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const open = live.filter(p => !p.group_id && !tenders[p.id]?.released_at).sort((a, b) => label(a).localeCompare(label(b)));
  const used = new Set(live.map(p => p.discipline_id).filter(Boolean));
  const fresh = disciplines.filter(d => !used.has(d.id));
  const body = newTenderBody(value, title, kind);
  const create = async () => {
    if (!body) return;
    setBusy(true); setError("");
    try { const r = await tenderApi.create(projectId, body); onCreated(r.package.id); }
    catch (e) {
      if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
      setError(e instanceof ApiError && e.message && e.status > 0 && e.status < 500 ? e.message : "Could not start the tender. Try again.");
    } finally { setBusy(false); }
  };
  return <ConfirmDialog tone="plain" title="New tender" message="Choose the package this tender is for. Nothing is sent: you assemble the tender on its page, then release it."
    confirmLabel="Create tender" busy={busy} busyLabel="Creating…" confirmDisabled={!body} onCancel={onCancel} onConfirm={() => void create()}>
    <label className="register-field">Package<select className="input" value={value} autoFocus onChange={e => setValue(e.target.value)} aria-label="Package">
      <option value="">Choose a package</option>
      {open.length > 0 && <optgroup label="Packages">{open.map(p => <option key={p.id} value={`p:${p.id}`}>{label(p)}{tenders[p.id]?.has_tender ? " (tender started)" : ""}</option>)}</optgroup>}
      {fresh.some(d => d.id.startsWith("consultant.")) && <optgroup label="Consultants">{fresh.filter(d => d.id.startsWith("consultant.")).map(d => <option key={d.id} value={`d:${d.id}`}>{d.label}</option>)}</optgroup>}
      {fresh.some(d => !d.id.startsWith("consultant.")) && <optgroup label="Trades">{fresh.filter(d => !d.id.startsWith("consultant.")).map(d => <option key={d.id} value={`d:${d.id}`}>{d.label}</option>)}</optgroup>}
      <option value="title">A title of your own…</option>
    </select></label>
    {value === "title" && <>
      <label className="register-field">Title<input className="input" value={title} maxLength={200} onChange={e => setTitle(e.target.value)} aria-label="Title" placeholder="Landscaping" /></label>
      <fieldset className="tender-new-kind"><legend>It buys</legend>
        <label><input type="radio" name="tender-kind" checked={kind === "works"} onChange={() => setKind("works")} /> Works (a tender)</label>
        <label><input type="radio" name="tender-kind" checked={kind === "services"} onChange={() => setKind("services")} /> Services (a request for proposal)</label>
      </fieldset>
    </>}
    {error && <p className="send-error" role="alert">{error}</p>}
  </ConfirmDialog>;
}
