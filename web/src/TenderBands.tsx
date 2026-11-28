// The Tender page's assembly (docs/plans/2026-11-29-tender-assembly.md,
// 4.5): before Release the PM fills in the project's name, address and
// client (the Profile's own fields, written through the Profile's routes),
// chooses the tender document, sets the dates and the late switch, lists
// the documents firms download and names the firms. Each field writes on
// change; a tender write goes through PATCH …/tender with the tender's
// version. After Release the page shows the summary strip and the frozen
// list instead. Nothing here calls Jev or the model.

import { useEffect, useRef, useState, type DragEvent, type ReactNode } from "react";
import { ApiError, upload } from "./api";
import { FILED_DOCUMENT_TYPE } from "./documentDrag";
import { FirmNameEditor, type NamedFirm } from "./FirmNameEditor";
import { profileApi, type ProfileField, type Site } from "./profileApi";
import { Band } from "./RegisterSheet";
import type { SavedReport } from "./reportApi";
import type { TransmittalSelection } from "./RfpTransmittal";
import { blockerAction, draftList, listedStateWords, summaryItems, withDocuments, withSheets } from "./tenderAssembly";
import { shortDate, sydneyInputs, type TenderAssembly, type TenderSheet } from "./tenderPeriodApi";

/** The project's name and its rename, from the project (the title's own). */
export interface ProjectFacts { name: string; rename: (name: string) => Promise<void>; onAddress?: (address: string) => void }

/** A filed document as the page lists it. */
export interface ListedDocument { id: string; title: string; number?: string; revision?: string; date?: string; discipline?: string; superseded?: boolean;
  /** Its filing state, and for a drawing set's sheet, the set and its page. */
  status?: string; source_id?: string; sheet_page?: number }

/** A tender write: the parts, the words when it saved, and the parts that put it back. */
/**
 * Writes the parts named; the answer's change id gives the notice its Undo.
 * A list change is a function of the sheet as the write before it left it,
 * so writes in a queue never undo each other.
 */
export type AssemblyWrite = (parts: TenderAssembly | ((s: TenderSheet) => TenderAssembly), done: string) => Promise<boolean>;

/** The guest page's cap on a tender file, kept for what the PM adds here (plan 4.5). */
const MAX_FILE = 200 << 20;

function Row({ label, children, htmlFor }: { label: string; children: ReactNode; htmlFor?: string }) {
  return <div className="pf-row"><label className="pf-label" htmlFor={htmlFor}>{label}</label><span className="pf-value">{children}</span></div>;
}

// DateField is a date that writes when it loses focus or on Enter, never
// while it is typed: a year typed digit by digit passes through 0002-…
// (review I3). It stays open while a write is saving; writes queue. Esc
// puts the saved day back.
function DateField({ id, label, value, onSave }: { id: string; label: string; value: string; onSave: (v: string) => void }) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  return <input id={id} type="date" className="input register-date" aria-label={label} value={v}
    onChange={e => setV(e.target.value)}
    onBlur={() => { if (v !== value) onSave(v); }}
    onKeyDown={e => { if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") setV(value); }} />;
}

// TextField is a field that writes when it loses focus or on Enter, and
// goes back to the saved value on Esc or when the write is refused.
function TextField({ id, value, label, placeholder, busy, onSave }: { id: string; value: string; label: string; placeholder?: string; busy?: boolean; onSave: (v: string) => Promise<boolean> }) {
  const [text, setText] = useState(value);
  const [saving, setSaving] = useState(false);
  useEffect(() => setText(value), [value]);
  const save = async () => {
    const v = text.trim();
    if (v === value.trim()) return;
    setSaving(true);
    const ok = await onSave(v);
    setSaving(false);
    if (!ok) setText(value);
  };
  return <input id={id} className="input" aria-label={label} value={text} placeholder={placeholder} maxLength={300} readOnly={saving || busy} aria-busy={saving}
    onChange={e => setText(e.target.value)} onBlur={() => void save()}
    onKeyDown={e => { if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") setText(value); }} />;
}

// ProjectBand is the Profile's project name, site address and client, as
// the RFP and the invitation print them. They are written where the
// Profile writes them, so the two pages never disagree.
export function ProjectBand({ projectId, project, onOpenProfile, onSignedOut }: { projectId: string; project?: ProjectFacts; onOpenProfile?: () => void; onSignedOut: () => void }) {
  const [site, setSite] = useState<Site | null>(null);
  const [client, setClient] = useState<ProfileField | null>(null);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  useEffect(() => {
    let stopped = false;
    Promise.all([profileApi.site(projectId), profileApi.get(projectId)]).then(([s, profile]) => {
      if (stopped) return;
      setSite(s);
      setClient([...profile.details, ...profile.header, ...profile.facts].find(f => f.key === "proj.client") ?? null);
    }).catch(e => { if (!stopped && e instanceof ApiError && e.status === 401) onSignedOut(); else if (!stopped) setError("Could not read the project's details. Try again."); });
    return () => { stopped = true; };
  }, [projectId, reload, onSignedOut]);
  const failed = (e: unknown, words: string) => {
    if (e instanceof ApiError && e.status === 401) onSignedOut();
    else { setError(e instanceof ApiError && e.status === 409 ? "That changed elsewhere. It has been read again." : words); setReload(n => n + 1); }
    return false;
  };
  const rename = async (name: string) => {
    if (!project || !name) return false;
    try { await project.rename(name); setError(""); return true; } catch (e) { return failed(e, "Could not rename the project. Try again."); }
  };
  const address = async (v: string) => {
    if (!site) return false;
    try { const s = await profileApi.setSite(site.id, site.version, { address: v }); setSite(s); project?.onAddress?.(s.address); setError(""); return true; }
    catch (e) { return failed(e, "Could not save the site address. Try again."); }
  };
  const setClientName = async (v: string) => {
    try {
      const profile = await profileApi.set(projectId, "proj.client", { part_id: client?.part_id, value: v || null });
      setClient([...profile.details, ...profile.header, ...profile.facts].find(f => f.key === "proj.client") ?? null);
      setError(""); return true;
    } catch (e) { return failed(e, "Could not save the client. Try again."); }
  };
  const clientValue = client ? client.options?.find(o => o.id === client.value)?.label ?? client.value : "";
  return <Band title="Project">
    <div className="pf-grid register-grid tender-assembly-grid">
      <Row label="Project name" htmlFor="tender-project-name">{project
        ? <TextField id="tender-project-name" label="Project name" value={project.name} onSave={rename} />
        : <span>—</span>}</Row>
      <Row label="Site address" htmlFor="tender-site-address">{site
        ? <TextField id="tender-site-address" label="Site address" value={site.address} placeholder="Not stated" onSave={address} />
        : <span className="register-muted">{error ? "—" : "Reading…"}</span>}</Row>
      <Row label="Client" htmlFor="tender-client"><TextField id="tender-client" label="Client" value={clientValue} placeholder="Not stated" onSave={setClientName} /></Row>
    </div>
    <p className="tender-band-action register-muted">These are the Profile's own fields; the request and the invitation print them.{onOpenProfile && <> <button type="button" className="cell-link" onClick={onOpenProfile}>Open Profile</button></>}</p>
    {error && <p className="send-error" role="alert">{error}</p>}
  </Band>;
}

// TenderBand is the tender document, the dates and the late switch. The
// tender document is the package's SiteWise RFP or RFT, or one of the
// project's documents the PM chose (their own Word or PDF file).
export function TenderBand({ sheet, report, documents, uploaded, busy, write, onUpload, onOpenReport }: {
  sheet: TenderSheet; report?: SavedReport; documents: ListedDocument[]; uploaded: Record<string, string>; busy: boolean; write: AssemblyWrite;
  onUpload: (file: File) => Promise<string | null>; onOpenReport: (id: string) => void;
}) {
  const p = sheet.particulars, t = sheet.tender;
  const own = p.request_document?.id ?? "";
  const [mode, setMode] = useState<"" | "report" | "document">(p.request_kind);
  useEffect(() => setMode(p.request_kind), [p.request_kind]);
  const kind = p.request === "rfp" ? "RFP" : "RFT";
  const state = p.request_kind === "report" ? (p.issue_number ? `Finalised issue ${p.issue_number}` : "Draft: finalise it first") : "";
  const listed = draftList(p);
  // The own document is chosen from the documents on the list, or the one already chosen.
  const choices = [...(own && !listed.includes(own) ? [own] : []), ...listed];
  const name = (id: string) => documents.find(d => d.id === id)?.title ?? (id === own ? p.request_document?.title : undefined) ?? (uploaded[id] ? `${uploaded[id]} (filing)` : "A document still filing");
  const start = t.closes_at ? sydneyInputs(t.closes_at) : null;
  const [time, setTime] = useState(start?.time ?? (p.proposed_closes_time || "17:00"));
  useEffect(() => setTime(start?.time ?? (p.proposed_closes_time || "17:00")), [t.closes_at]); // eslint-disable-line react-hooks/exhaustive-deps
  const fileInput = useRef<HTMLInputElement>(null);
  const chooseKind = (next: string) => {
    setMode(next as typeof mode);
    if (next === "report" && p.request_kind !== "report") void write({ request: { kind: "report" } }, `${report?.title ?? `The ${kind}`} is the tender document.`);
  };
  const chooseOwn = (id: string) => {
    if (!id || id === own) return;
    void write({ request: { kind: "document", document_id: id } }, `${name(id)} is the tender document.`);
  };
  return <Band title="Tender">
    <div className="pf-grid register-grid tender-assembly-grid" id="tender-document-row">
      <Row label="Tender document" htmlFor="tender-document">
        <select id="tender-document" className="input" aria-label="Tender document" value={mode} disabled={busy} onChange={e => chooseKind(e.target.value)}>
          {mode === "" && <option value="">Choose the tender document</option>}
          {report && <option value="report">{report.title}{state ? ` · ${state}` : ""}</option>}
          <option value="document">Your own document</option>
        </select>
        {mode === "report" && report && <button type="button" className="cell-link" onClick={() => onOpenReport(report.id)}>Open</button>}
      </Row>
      {mode === "document" && <Row label="Your document" htmlFor="tender-own-document">
        <select id="tender-own-document" className="input" aria-label="Your document" value={own} disabled={busy} onChange={e => chooseOwn(e.target.value)}>
          <option value="">{choices.length ? "Choose one of the listed documents" : "Add it to Documents below, or upload it"}</option>
          {choices.map(id => <option key={id} value={id}>{name(id)}</option>)}
        </select>
        <button type="button" className="cell-link" disabled={busy} onClick={() => fileInput.current?.click()}>Upload…</button>
        <input ref={fileInput} type="file" hidden aria-label="Upload your tender document" accept=".pdf,.doc,.docx,application/pdf"
          onChange={e => { const f = e.target.files?.[0]; e.target.value = ""; if (f) void onUpload(f).then(id => { if (id) chooseOwn(id); }); }} />
      </Row>}
      <Row label="Release">On Release</Row>
      <Row label="Questions close" htmlFor="tender-questions-close">
        <DateField id="tender-questions-close" label="Questions close" value={p.questions_close && !p.questions_close_default ? p.questions_close : ""}
          onSave={v => void write({ questions_close: v || null }, v ? `Questions close ${shortDate(v)}.` : "Questions close is SiteWise's default again.")} />
        {p.questions_close_default && p.questions_close ? <span className="register-muted">Default {shortDate(p.questions_close)}, 7 working days before closing</span>
          : !p.questions_close ? <span className="register-muted">Default: 7 working days before closing</span> : null}
      </Row>
      <Row label="Closes" htmlFor="tender-closes">
        <DateField id="tender-closes" label="Closing date" value={start?.on ?? ""}
          onSave={v => void write({ closes_on: v || null, closes_time: time || "17:00" }, v ? `Closes ${shortDate(v)}.` : "No closing date.")} />
        <input type="time" className="input register-date" aria-label="Closing time" disabled={!start} value={time}
          onChange={e => setTime(e.target.value)}
          onBlur={() => { if (start && time && time !== start.time) void write({ closes_on: start.on, closes_time: time }, "Closing time saved."); }} />
        {start ? <span className="register-muted">Sydney time</span> : <span className="register-muted">Optional: with none, nothing is late.</span>}
      </Row>
      <Row label="Late tenders">
        <label className="tender-release-late"><input type="checkbox" checked={t.accept_late} disabled={busy}
          onChange={e => void write({ accept_late: e.target.checked }, e.target.checked ? "Late tenders accepted, marked late." : "Late tenders refused after closing.")} /> Accept late tenders</label>
      </Row>
    </div>
  </Band>;
}

/** One file being added from the computer: its progress, or why it failed. */
interface Adding { key: string; name: string; progress: number; error?: string }

// DocumentsBand is the transmittal: the documents each firm's link lists.
// Documents come from the repository (selected there, then added here) or
// are dropped here, which files them as a drop on Documents does and adds
// each to the list.
export function DocumentsBand({ sheet, documents, uploaded, selection, busy, write, upload: send, onOpenDocument }: {
  sheet: TenderSheet; documents: ListedDocument[]; uploaded: Record<string, string>; selection?: TransmittalSelection; busy: boolean; write: AssemblyWrite;
  /** Files one file and adds it to the list; the document id, or null. */
  upload: (file: File, onProgress: (f: number) => void) => Promise<string | null>;
  onOpenDocument?: (id: string) => boolean;
}) {
  const p = sheet.particulars;
  const list = draftList(p);
  const own = p.request_document?.id;
  const [adding, setAdding] = useState<Adding[]>([]);
  const [over, setOver] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const doc = (id: string) => documents.find(d => d.id === id);
  const selected = selection?.selectedIds.filter(id => !list.includes(id)) ?? [];
  const addFiles = async (files: File[]) => {
    for (const [i, f] of files.entries()) {
      const key = `${Date.now()}-${i}-${f.name}`;
      if (f.size > MAX_FILE) { setAdding(a => [...a, { key, name: f.name, progress: 0, error: "Over 200 MB: not added." }]); continue; }
      setAdding(a => [...a, { key, name: f.name, progress: 0 }]);
      const id = await send(f, fraction => setAdding(a => a.map(x => x.key === key ? { ...x, progress: fraction } : x)));
      setAdding(a => id ? a.filter(x => x.key !== key) : a.map(x => x.key === key ? { ...x, error: "Not added. Drop it again." } : x));
    }
  };
  const drop = (e: DragEvent) => {
    e.preventDefault(); e.stopPropagation(); setOver(false);
    const filed = e.dataTransfer.getData(FILED_DOCUMENT_TYPE);
    if (filed) { void write(s => ({ document_ids: withDocuments(draftList(s.particulars), [filed]) }), `Added ${doc(filed)?.title ?? "the document"}.`); return; }
    const files = Array.from(e.dataTransfer.files);
    if (files.length) void addFiles(files);
  };
  const rows = own && !list.includes(own) ? [own, ...list] : list;
  return <Band title="Documents" className="tender-documents">
    <div className="tender-documents-actions" id="tender-documents">
      {selection && <>
        <button type="button" className="btn btn-small" disabled={busy} title="Select the tender's documents in the repository" onClick={() => selection.onShowDocuments(list)}>Select in Documents</button>
        <button type="button" className="btn btn-small" disabled={busy || selected.length === 0} title={selected.length ? `${selected.length} selected in the repository` : "Select documents in the repository first"}
          onClick={() => void write(s => ({ document_ids: withDocuments(draftList(s.particulars), selected) }), `Added ${selected.length} ${selected.length === 1 ? "document" : "documents"} from Documents.`)}>
          Add selected from Documents{selected.length ? ` (${selected.length})` : ""}</button>
      </>}
    </div>
    <div className="report-table-scroll"><table className="report-table rfp-transmittal-table tender-documents-table" aria-label="Tender documents">
      <thead><tr><th scope="col">Doc number</th><th scope="col">Title</th><th scope="col">Rev</th><th scope="col">Date</th><th scope="col">Discipline</th><th scope="col"><span className="sr-only">Remove</span></th></tr></thead>
      <tbody>{rows.length === 0 ? <tr><td colSpan={6}>No documents yet. Add them from Documents, or drop them below.</td></tr>
        : rows.map(id => { const d = doc(id); const tenderDoc = id === own; const state = listedStateWords(d?.status); return <tr key={id} data-state={d?.status}>
          <td>{d?.number || "—"}</td>
          <td>{d ? <>{onOpenDocument ? <button type="button" className="cell-link" onClick={() => onOpenDocument(id)}>{d.title}</button> : d.title}
              {state && <span className="register-muted"> · {state}</span>}
              {d.status === "split" && documents.some(x => x.source_id === id) && <> <button type="button" className="cell-link" disabled={busy}
                onClick={() => void write(s => ({ document_ids: withSheets(draftList(s.particulars), id, documents) }), `Listed the sheets of ${d.title} in its place.`)}>Use its sheets</button></>}</>
            : uploaded[id] ? <span>{uploaded[id]} <span className="register-muted">· filing…</span></span>
            : tenderDoc ? <span>{p.request_document?.title || "Your document"} <span className="register-muted">· filing…</span></span>
            : <span className="register-muted">Removed from Documents</span>}
            {tenderDoc && <span className="register-chip tender-doc-mark">Tender document</span>}</td>
          <td>{d?.revision || "—"}</td><td>{d?.date || "—"}</td><td>{d?.discipline || "—"}</td>
          <td className="pl-num">{!tenderDoc && <button type="button" className="table-action" aria-label={`Remove ${d?.title ?? "the document"} from the tender`} disabled={busy}
            onClick={() => void write(s => ({ document_ids: draftList(s.particulars).filter(x => x !== id) }), `Took ${d?.title ?? "the document"} off the tender.`)}>Remove</button>}</td>
        </tr>; })}</tbody>
    </table></div>
    <div className="tender-drop" data-over={over || undefined} aria-label="Drop files for the tender"
      onDragEnter={e => { e.stopPropagation(); if (e.dataTransfer.types.includes("Files") || e.dataTransfer.types.includes(FILED_DOCUMENT_TYPE)) { e.preventDefault(); setOver(true); } }}
      onDragOver={e => { e.stopPropagation(); if (e.dataTransfer.types.includes("Files") || e.dataTransfer.types.includes(FILED_DOCUMENT_TYPE)) { e.preventDefault(); e.dataTransfer.dropEffect = "copy"; setOver(true); } }}
      onDragLeave={() => setOver(false)} onDrop={drop}>
      <p>Drop files here to file them in Documents and add them to the tender, or <button type="button" className="cell-link" disabled={busy} onClick={() => fileInput.current?.click()}>choose files</button>. Up to 200 MB each.</p>
      <input ref={fileInput} type="file" multiple hidden aria-label="Add files to the tender" onChange={e => { const files = Array.from(e.target.files ?? []); e.target.value = ""; if (files.length) void addFiles(files); }} />
      {adding.length > 0 && <ul className="tender-adding" aria-label="Adding">{adding.map(a => <li key={a.key}>{a.name}: {a.error
        ? <span className="send-error">{a.error} <button type="button" className="cell-link" onClick={() => setAdding(x => x.filter(y => y.key !== a.key))}>Dismiss</button></span>
        : <progress max={1} value={a.progress} aria-label={`Uploading ${a.name}`} />}</li>)}</ul>}
    </div>
  </Band>;
}

// AddFirm names a firm on the package, as an empty Firm cell on
// Procurement does (the invited-firms route); its email is then typed in
// its Tenderers row.
export function AddFirm({ exclude, busy, opened, onOpened, onAdd }: { exclude: string[]; busy: boolean; opened: boolean; onOpened: (open: boolean) => void; onAdd: (firm: NamedFirm) => Promise<boolean> }) {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  if (!opened) return <p className="tender-band-action"><button type="button" className="table-action" disabled={busy} onClick={() => { setError(""); onOpened(true); }}>+ Add firm</button></p>;
  return <div className="tender-add-firm">
    <FirmNameEditor label="Firm to invite" exclude={exclude} busy={saving} error={error}
      onCommit={async firm => { setSaving(true); setError(""); const ok = await onAdd(firm); setSaving(false); if (ok) onOpened(false); else setError("Could not add the firm. Try again."); }}
      onCancel={() => onOpened(false)} />
  </div>;
}

// ReleaseCheck lists what stops Release, each line with the action that
// fixes it, as the RFP's Issue band lists its blockers. The words are Go's.
export function ReleaseCheck({ sheet, report, onAction }: { sheet: TenderSheet; report?: SavedReport; onAction: (kind: ReturnType<typeof blockerAction>, blocker: string) => void }) {
  const { blockers, ready } = sheet.release;
  const going = sheet.tenderers.filter(f => f.invited && !f.declined_at).length;
  const label: Record<string, string> = { document: "Choose", finalise: report ? `Open ${report.title}` : "Open", documents: "Show", email: "Add email", firm: "Add firm" };
  return <Band title="Release check" className="tender-release-check">
    {ready ? <p className="rfp-status" role="status">Ready to release to {going} {going === 1 ? "firm" : "firms"}.</p>
      : <ul className="rfp-markers rfp-blockers" aria-label="Blocks release">{blockers.map(b => { const a = blockerAction(b); return <li key={b}>{b}{a && <> <button type="button" className="cell-link" onClick={() => onAction(a, b)}>{label[a]}</button></>}</li>; })}</ul>}
  </Band>;
}

/** SummaryStrip: the released tender at a glance, under the head (plan 4.5). */
export function SummaryStrip({ sheet }: { sheet: TenderSheet }) {
  return <dl className="tender-strip" aria-label="Tender summary">{summaryItems(sheet).map(i => <div key={i.label} className="tender-strip-item"><dt>{i.label}</dt><dd>{i.value}</dd></div>)}</dl>;
}

// IssuedDocuments is what Release froze: what each firm's link lists,
// read-only, the tender document first and marked. Documents go out after
// Release only as an addendum.
export function IssuedDocuments({ sheet, documents, onOpenReport, onOpenDocument }: { sheet: TenderSheet; documents: ListedDocument[]; onOpenReport: (id: string) => void; onOpenDocument?: (id: string) => boolean }) {
  const p = sheet.particulars;
  const own = p.request_document?.id;
  const doc = (id: string) => documents.find(d => d.id === id);
  return <Band title="Issued documents">
    <div className="report-table-scroll"><table className="report-table rfp-transmittal-table" aria-label="Issued documents">
      <thead><tr><th scope="col">Doc number</th><th scope="col">Title</th><th scope="col">Rev</th><th scope="col">Date</th><th scope="col">Discipline</th></tr></thead>
      <tbody>
        {p.request_kind === "report" && p.report_id && <tr><td>—</td><td><button type="button" className="cell-link" onClick={() => onOpenReport(p.report_id!)}>{p.report_title}</button>{p.issue_number ? ` issue ${p.issue_number}` : ""} <span className="register-chip tender-doc-mark">Tender document</span></td><td>{p.issue_number || "—"}</td><td>{p.issued_at ? shortDate(p.issued_at) : "—"}</td><td>—</td></tr>}
        {p.document_ids.map(id => { const d = doc(id); return <tr key={id}>
          <td>{d?.number || "—"}</td>
          <td>{d ? (onOpenDocument ? <button type="button" className="cell-link" onClick={() => onOpenDocument(id)}>{d.title}</button> : d.title) : id === own ? p.request_document?.title : <span className="register-muted">Removed from Documents</span>}
            {id === own && <> <span className="register-chip tender-doc-mark">Tender document</span></>}</td>
          <td>{d?.revision || "—"}</td><td>{d?.date || "—"}</td><td>{d?.discipline || "—"}</td>
        </tr>; })}
        {p.document_ids.length === 0 && p.request_kind !== "report" && <tr><td colSpan={5}>No documents were issued.</td></tr>}
      </tbody>
    </table></div>
  </Band>;
}

/** uploadToTender files one file through the repository's upload and gives its document id. */
export function uploadFile(projectId: string, file: File, onProgress: (f: number) => void): Promise<string> {
  return upload(projectId, file, onProgress).done.then(r => r.doc.id);
}
