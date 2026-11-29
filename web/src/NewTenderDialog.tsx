// New tender (docs/plans/2026-11-29-tender-assembly.md, 4.4) starts a
// tender on a package, a catalogue discipline or a title of the PM's own.
// Procurement's three dots open it; the Tenders tab it came with is gone
// (owner, 29 Nov 2026: Procurement is one page, each package's name opens
// its Tender page). It sends nothing and calls neither Jev nor the model.

import { useState } from "react";
import { ApiError, type Option } from "./api";
import { ConfirmDialog } from "./ConfirmDialog";
import type { PackageRecord } from "./packageApi";
import { newTenderBody } from "./tenderAssembly";
import { tenderApi, type PackageTender } from "./tenderPeriodApi";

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
