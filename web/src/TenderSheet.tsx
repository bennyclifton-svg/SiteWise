// The Tender sheet (docs/plans/2026-11-26-tender-management.md, 6.2): one
// package's tender period, opened from its Procurement row. It is laid out
// as the register's sheet: the breadcrumb, one header row with the status
// chips, one primary action and the three dots, then bands. Every status,
// its words and every date are Go's; nothing here calls Jev or the model.
// Release is the PM's press in its dialog; chat only opens that dialog.
// So is an addendum's Issue (slice 3): chat drafts it and opens Add
// addendum filled in; the PM presses Issue, which goes to every firm not
// declined. There is no way to send an addendum to one firm.
// Queries (slice 4) are register rows: a firm asks on its link page or the
// PM types one in here; Add addendum picks the open ones to answer once, to
// all; a row opens its register sheet. Who asked is shown to the project
// team only and is never printed to another firm.
// Assembly (docs/plans/2026-11-29-tender-assembly.md, 4.5): before Release
// the page itself puts the tender together, band by band (Project, Tender,
// Documents, Tenderers, Release check), each field writing on change; the
// RFP or RFT is only the document's words. After Release a summary strip
// sits under the head and Issued documents lists what Release froze.
// Close out (slice 5): after closing, Send a clarification opens Send to one
// firm that tendered, about its own tender. Once awarded, Close-out letters
// lists the award letter first and an unsuccessful notice to every other
// firm that tendered, in Go's wording the PM may edit; one press sends them
// all, the award letter queued first. A letter is never sent twice. The
// tender record is one PDF printed from the records. Chat opens Send and
// the close-out dialog filled in; it never presses Send.

import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError } from "./api";
import type { SavedReport } from "./reportApi";
import type { TransmittalSelection } from "./RfpTransmittal";
import { submissionApi } from "./submissionApi";
import { AddFirm, DocumentsBand, IssuedDocuments, ProjectBand, ReleaseCheck, SummaryStrip, TenderBand, uploadFile, type AssemblyWrite, type ProjectFacts } from "./TenderBands";
import { draftList, oneAtATime, retryOnConflict, STATUS_WORD as STATUS, withDocuments, type BlockerAction } from "./tenderAssembly";
import { ConfirmDialog } from "./ConfirmDialog";
import { dialogOf, registerDialog } from "./chatView";
import { BackButton, MoreMenu, type MenuItem } from "./PageActions";
import { PanelHead, PrimaryButton } from "./PanelHead";
import { Band } from "./RegisterSheet";
import {
  clarificationNote, clarificationSubject, clockWords, closingWords, shortDate, startingClosing, sydneyInputs, tenderApi, zoneWords,
  type Addendum, type AddendumAnswer, type CloseOutLetter, type Tenderer, type TendererAddendum, type TenderQuery, type TenderSheet as Sheet,
} from "./tenderPeriodApi";

export type { ProjectFacts };
import "./register.css";

interface Props {
  projectId: string;
  pkg: string;
  /** The row's name on Procurement, until the sheet has read its own. */
  label: string;
  tick: number;
  /** Filed documents: the Release dialog's list and the addendum's picker. */
  documents: TenderDocument[];
  onBack: () => void;
  onOpenPrices: () => void;
  onOpenReport: (id: string) => void;
  /** Opens a query's register sheet, with the breadcrumb back to this sheet. */
  onOpenQuery?: (id: string) => void;
  onSignedOut: () => void;
  /** The repository's selection, for Select in Documents and Add selected from Documents. */
  transmittal?: TransmittalSelection;
  /** The project's name and its rename, for the Project band. */
  project?: ProjectFacts;
  onOpenDocument?: (id: string) => boolean;
  onOpenProfile?: () => void;
  /** The package's RFP or RFT, when it has one. */
  report?: SavedReport;
}

/** A filed document as the dialogs list it; superseded when a later revision is filed. */
export interface TenderDocument { id: string; title: string; number?: string; revision?: string; date?: string; discipline?: string; superseded?: boolean;
  /** Its filing state ("filed" when left out), and for a drawing set's sheet, the set and its page. */
  status?: string; source_id?: string; sheet_page?: number }

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const live = (t: Tenderer) => t.invited && !t.declined_at;

export function TenderSheet({ projectId, pkg, label, tick, documents, onBack, onOpenPrices, onOpenReport, onOpenQuery, onSignedOut, transmittal, project, onOpenDocument, onOpenProfile, report }: Props) {
  const [sheet, setSheet] = useState<Sheet | null>(null);
  const [error, setError] = useState("");
  const [loadError, setLoadError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  const [releasing, setReleasing] = useState(false);
  const [declining, setDeclining] = useState<Tenderer | null>(null);
  // Add addendum, or Extend closing (an addendum carrying only a new closing).
  const [addending, setAddending] = useState<"add" | "extend" | null>(null);
  const [asking, setAsking] = useState(false);
  const [closingOut, setClosingOut] = useState(false);
  const [clarifying, setClarifying] = useState(false);
  // The last assembly write: its words and the change the change log puts
  // back (Undo). Undo shows only beside those words, never beside a later notice.
  const [undo, setUndo] = useState<{ words: string; change: string } | null>(null);
  const [addingFirm, setAddingFirm] = useState(false);
  // Files dropped here this visit, by document id, until they are filed.
  const [uploaded, setUploaded] = useState<Record<string, string>>({});
  // The listed documents read again as filing finishes (their status is a blocker).
  const docsKey = documents.map(d => `${d.id}:${d.status ?? ""}`).join(",");

  useEffect(() => {
    let stopped = false;
    // A read that left before a write can land after it: never go back a version.
    tenderApi.sheet(projectId, pkg).then(s => { if (!stopped) { setSheet(old => old && old.package_id === s.package_id && s.tender.version < old.tender.version ? old : s); setLoadError(""); } }).catch(e => {
      if (stopped) return;
      if (e instanceof ApiError && e.status === 401) onSignedOut();
      else setLoadError(e instanceof ApiError && e.status === 404 ? "This package is no longer on Procurement." : "Could not load the tender. Try again.");
    });
    return () => { stopped = true; };
  }, [projectId, pkg, tick, reload, onSignedOut, docsKey]);

  // Chat opens the Release dialog filled in (checkTenderDialog); the PM presses Release.
  const canRelease = sheet?.tender.status === "issued";
  const openRelease = useRef((): string => "");
  openRelease.current = () => {
    if (canRelease) { setReleasing(true); return ""; }
    return sheet ? `Release is not open: this tender is ${STATUS[sheet.tender.status].toLowerCase()}${sheet.tender.status === "draft" ? "; choose the tender document first" : ""}.` : "";
  };
  // It registers once the sheet has read, so a chat move waits for it.
  const loaded = !!sheet;
  useEffect(() => loaded ? registerDialog(`release:${pkg}`, { open: () => openRelease.current() }) : undefined, [pkg, loaded]);
  // Chat opens Add addendum with the draft in it (checkTenderDialog); the PM presses Issue.
  const canAddendum = sheet?.tender.status === "out_to_tender";
  const openAddendum = useRef((): string => "");
  openAddendum.current = () => {
    if (canAddendum) { setAddending("add"); return ""; }
    return sheet ? `Add addendum is not open: an addendum goes only while out to tender, and this tender is ${STATUS[sheet.tender.status].toLowerCase()}.` : "";
  };
  useEffect(() => loaded ? registerDialog(`addendum:${pkg}`, { open: () => openAddendum.current() }) : undefined, [pkg, loaded]);
  // Close-out letters once awarded (checkTenderDialog); the PM presses Send.
  const canCloseOut = sheet?.tender.status === "awarded" && !!sheet.close_out?.awarded;
  const openCloseOut = useRef((): string => "");
  openCloseOut.current = () => {
    if (canCloseOut) { setClosingOut(true); return ""; }
    return sheet ? `Close-out letters are not open: this tender is ${STATUS[sheet.tender.status].toLowerCase()}; they go after award.` : "";
  };
  useEffect(() => loaded ? registerDialog(`closeout:${pkg}`, { open: () => openCloseOut.current() }) : undefined, [pkg, loaded]);
  // A clarification goes after closing, to one firm that tendered.
  const tendered = sheet ? sheet.tenderers.filter(f => !!f.submission_id && f.status !== "withdrawn") : [];
  const canClarify = !!sheet && !sheet.tender.held && (!!sheet.tender.released_at || sheet.tender.status === "awarded") && tendered.length > 0;
  const clarify = useRef((_f: Tenderer): string => "");
  clarify.current = (f: Tenderer) => {
    const send = dialogOf("send");
    if (!sheet || !send) return "Send could not be opened.";
    if (!f.email) return `Add an email for ${f.firm_name} first.`;
    send.open({ to: f.email, subject: clarificationSubject(sheet.package_title, sheet.particulars.request), note: clarificationNote(f.firm_name, sheet.package_title, sheet.particulars.request), package: sheet.package_id, firm: f.firm_id, firm_name: f.firm_name });
    return "";
  };
  const openClarify = useRef((_firm?: string): string => "");
  openClarify.current = (firm?: string) => {
    if (!canClarify) return sheet ? `A clarification is not open: it goes after closing to a firm that tendered, and this tender is ${STATUS[sheet.tender.status].toLowerCase()}.` : "";
    const f = tendered.find(t => t.firm_id === firm);
    if (f) return clarify.current(f);
    setClarifying(true);
    return "";
  };
  useEffect(() => loaded ? registerDialog(`clarification:${pkg}`, { open: f => openClarify.current(f?.firm) }) : undefined, [pkg, loaded]);

  const fail = useCallback((e: unknown, fallback: string) => {
    if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
    setError(e instanceof ApiError && e.message && e.status !== 0 && e.status < 500 ? e.message : fallback);
    setReload(n => n + 1);
  }, [onSignedOut]);
  const run = async (work: () => Promise<unknown>, done: string, fallback: string): Promise<boolean> => {
    setBusy(true); setError(""); setNotice(""); setUndo(null);
    try { await work(); setNotice(done); setReload(n => n + 1); return true; }
    catch (e) { fail(e, fallback); return false; } finally { setBusy(false); }
  };

  // An assembly write (plan 4.5): the parts named, at the tender's version.
  // The answer carries the new version, so the next write needs no read.
  const sheetRef = useRef(sheet);
  sheetRef.current = sheet;
  // Writes go one at a time (review M5): an upload that finishes while
  // another write is saving waits its turn, and its parts are worked out
  // from the sheet as that write left it. A version conflict (another tab,
  // chat) reads the sheet again and tries once more.
  const writeNowRef = useRef<(parts: Parameters<AssemblyWrite>[0], done: string) => Promise<boolean>>(async () => false);
  const [write] = useState<AssemblyWrite>(() => oneAtATime((parts: Parameters<AssemblyWrite>[0], done: string) => writeNowRef.current(parts, done)));
  writeNowRef.current = async (parts: Parameters<AssemblyWrite>[0], done: string): Promise<boolean> => {
    if (!sheetRef.current) return false;
    setBusy(true); setError(""); setNotice(""); setUndo(null);
    try {
      const send = async () => {
        const s = sheetRef.current!;
        const named = typeof parts === "function" ? parts(s) : parts;
        return { s, named, t: await tenderApi.assemble(projectId, pkg, named, s.tender.version) };
      };
      const sent = await retryOnConflict(send, async () => {
        const fresh = await tenderApi.sheet(projectId, pkg);
        sheetRef.current = fresh;
        setSheet(fresh);
      }, e => e instanceof ApiError && e.status === 409);
      const { s, named: parts2, t } = sent;
      const own = s.particulars.request_document?.id;
      const next = { ...s, tender: t, particulars: parts2.document_ids ? { ...s.particulars, document_ids: [...(own ? [own] : []), ...parts2.document_ids.filter(id => id !== own)] } : s.particulars };
      sheetRef.current = next;
      setSheet(next);
      setNotice(done);
      if (t.change_id) setUndo({ words: done, change: t.change_id });
      setReload(n => n + 1);
      return true;
    } catch (e) { fail(e, "Could not save. Try again."); return false; } finally { setBusy(false); }
  };
  // Undo is the change log's (tender assembly slice 3): it puts back the
  // tender row as the write left it, or says what changed since.
  const undoLast = (change: string) => run(() => tenderApi.undo(projectId, change), "Undone.", "Could not undo: the tender changed since. Read it again.");
  // A file dropped on the page is filed as a drop on Documents is, then listed.
  const fileOne = async (file: File, onProgress: (f: number) => void): Promise<string | null> => {
    try {
      const id = await uploadFile(projectId, file, onProgress);
      setUploaded(u => ({ ...u, [id]: file.name }));
      return id;
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) onSignedOut();
      else setError(e instanceof ApiError && e.message && e.status > 0 && e.status < 500 ? e.message : `Could not upload ${file.name}. Drop it again.`);
      return null;
    }
  };
  const addFile = async (file: File, onProgress: (f: number) => void): Promise<string | null> => {
    const id = await fileOne(file, onProgress);
    if (!id || !sheetRef.current) return null;
    return await write(s => ({ document_ids: withDocuments(draftList(s.particulars), [id]) }), `Added ${file.name}. It is filed in Documents.`) ? id : null;
  };
  const invite = async (firm: Parameters<typeof submissionApi.invite>[2]) => {
    try { await submissionApi.invite(projectId, pkg, firm); setReload(n => n + 1); return true; }
    catch (e) { if (e instanceof ApiError && e.status === 401) onSignedOut(); return false; }
  };
  const blockerGo = (a: BlockerAction, words: string) => {
    const go = (id: string) => { const el = document.getElementById(id); el?.scrollIntoView({ block: "center" }); el?.focus({ preventScroll: true }); };
    if (a === "document") go("tender-document");
    if (a === "finalise") { const id = sheetRef.current?.particulars.report_id ?? report?.id; if (id) onOpenReport(id); }
    if (a === "documents") go("tender-documents");
    if (a === "firm") setAddingFirm(true);
    if (a === "email") {
      const name = /^Add an email for (.+), or remove it\.$/.exec(words)?.[1];
      const cell = [...document.querySelectorAll<HTMLInputElement>("input.tender-email")].find(i => i.getAttribute("aria-label") === `Email for ${name}`);
      cell?.scrollIntoView({ block: "center" }); cell?.focus({ preventScroll: true });
    }
  };

  const title = sheet?.package_title || label;
  // The middle step is the package's request (the RFP or RFT); before the
  // sheet has read it, the package's prices.
  const request = sheet?.particulars.report_id;
  const back = (
    <BackButton before={[{ label: "Procurement", onClick: onBack }]} to={title} onClick={() => request ? onOpenReport(request) : onOpenPrices()} here="Tender"
      title={request ? `Open ${sheet?.particulars.report_title || "the request"}` : `Open the prices for ${title}`} />
  );
  if (!sheet) return <section className="register-sheet tender-sheet" aria-label="Tender"><PanelHead className="register-sheet-head" crumbs={back} title={title} />
    {loadError ? <div className="banner" role="alert"><p>{loadError}</p><button type="button" className="btn btn-small" onClick={() => { setLoadError(""); setReload(n => n + 1); }}>Try again</button></div>
      : <p role="status">Opening…</p>}</section>;

  const { tender: t, particulars: p } = sheet;
  const released = !!t.released_at;
  const ref = p.report_title ? `${requestName(p.report_title, title)}${p.issue_number ? ` issue ${p.issue_number}` : ""}` : "";
  const going = sheet.tenderers.filter(live);
  const items: MenuItem[] = [
    ...(p.report_id ? [{ label: `Open ${p.report_title || "the request"}`, icon: null, onSelect: () => onOpenReport(p.report_id!) }] : []),
    // Held until closing (owner, D7): nothing to open until then.
    ...(t.held ? [] : [{ label: "Open prices", icon: null, onSelect: onOpenPrices }]),
    ...(canAddendum ? [{ label: "Extend closing", icon: null, onSelect: () => setAddending("extend") }] : []),
    ...(canClarify ? [{ label: "Send a clarification…", icon: null, onSelect: () => setClarifying(true) }] : []),
    // The record lists every lodgement, so it waits for closing as the figures do.
    ...(t.held ? [] : [{ label: "Tender record (PDF)", icon: null, onSelect: () => { window.location.href = tenderApi.recordUrl(projectId, sheet.package_id); } }]),
  ];
  // Before Release the Release check band lists what stops it; the line under the head says only that it is ready.
  const why = canRelease && sheet.release.ready ? `Release to ${plural(going.length, "firm")}: each gets its own email and link.` : "";
  const assembling = !released && t.status !== "awarded";

  const start = startingClosing(sheet);
  const decline = (f: Tenderer, declined: boolean, reason = "") =>
    run(() => tenderApi.decline(projectId, pkg, f.firm_id, declined, reason), declined ? `${f.firm_name} declined.` : `${f.firm_name} is invited again.`, "Could not save. Try again.");
  const acknowledge = (f: Tenderer, a: TendererAddendum) =>
    run(() => tenderApi.acknowledge(projectId, f.submission_id!, a.report_id, a.state !== "acknowledged"),
      a.state === "acknowledged" ? `Addendum ${a.number} is no longer marked acknowledged by ${f.firm_name}'s tender.` : `${f.firm_name}'s tender marked as acknowledging Addendum ${a.number}.`,
      "Could not save. Try again.");
  const discard = (d: Addendum) => run(() => tenderApi.discardAddendum(projectId, pkg, d.report_id), "Draft addendum discarded.", "Could not discard the draft. Try again.");
  const saveEmail = (f: Tenderer, email: string) =>
    run(() => tenderApi.email(projectId, pkg, f.firm_id, email, f.firm_version), email ? `Saved the email for ${f.firm_name}.` : `Cleared the email for ${f.firm_name}.`, "Could not save the email. Try again.");

  return <section className="register-sheet tender-sheet" aria-label={`${title} tender`} aria-busy={busy}>
    {/* The heading every drilled-in view wears (PanelHead): the breadcrumb,
        the title with its status chips, then the one primary action and the
        three dots at the right of the title's row. */}
    <PanelHead className="register-sheet-head" crumbs={back} title={<>{title}{ref ? ` · ${ref}` : ""}</>}
      action={assembling
        ? <PrimaryButton disabled={busy || !canRelease} title={canRelease ? why || "See the Release check" : "Choose the tender document first"} aria-describedby={why ? "tender-release-what" : undefined} onClick={() => setReleasing(true)}>Release</PrimaryButton>
        : canAddendum ? <PrimaryButton disabled={busy} title="An addendum goes to every firm not declined" onClick={() => setAddending("add")}>Add addendum</PrimaryButton>
        : canCloseOut ? <PrimaryButton disabled={busy} title="The award letter first, then a notice to every other firm that tendered" onClick={() => setClosingOut(true)}>Close-out letters</PrimaryButton>
        : undefined}
      more={<MoreMenu label={`${title} tender actions`} items={items} />}>
      <span className="register-chip register-status">{STATUS[t.status]}</span>
      {released && <span className="register-chip">{closingChip(t)}</span>}
    </PanelHead>
    {released && <SummaryStrip sheet={sheet} />}
    {why && <p id="tender-release-what" className="register-send-what" role="status">{why}</p>}
    {error && <div className="banner" role="alert"><p>{error}</p></div>}
    {notice && <p className="reg-notice" role="status">{notice}{undo?.words === notice && <> <button type="button" className="cell-link" disabled={busy} onClick={() => void undoLast(undo.change)}>Undo</button></>}</p>}

    {assembling && <>
      <ProjectBand projectId={projectId} project={project} onOpenProfile={onOpenProfile} onSignedOut={onSignedOut} />
      <TenderBand sheet={sheet} report={report} documents={documents} uploaded={uploaded} busy={busy} write={write} onUpload={file => fileOne(file, () => undefined)} onOpenReport={onOpenReport} />
      <DocumentsBand sheet={sheet} documents={documents} uploaded={uploaded} selection={transmittal} busy={busy} write={write} upload={addFile} onOpenDocument={onOpenDocument} />
    </>}

    {!assembling && <Band title="Particulars"><div className="pf-grid register-grid">
      <Row label="Issued">{p.request_kind === "document" && p.request_document
        ? <>Your own document, {p.request_document.title} {onOpenDocument && <button type="button" className="cell-link" onClick={() => onOpenDocument(p.request_document!.id)}>Open</button>}</>
        : p.issued_at
        ? <>{p.report_title}{p.issue_number ? `, issue ${p.issue_number}` : ""}, {shortDate(p.issued_at)} {p.report_id && <button type="button" className="cell-link" onClick={() => onOpenReport(p.report_id!)}>Open</button>}</>
        : <>Not issued yet. {p.report_id && <button type="button" className="cell-link" onClick={() => onOpenReport(p.report_id!)}>Open {p.report_title || "the request"}</button>}</>}</Row>
      <Row label="Released">{t.released_at ? `${shortDate(t.released_at)}, ${clockWords(t.released_at)}` : "Not released"}</Row>
      {/* Read-only: the closing and the late switch are set in the Release dialog. */}
      {released
        ? <Row label="Closes">{t.closes_at ? closingWords(t.closes_at) : "No closing date"}</Row>
        : <Row label="Closes">{start.closes_on ? `${shortDate(start.closes_on)}, ${clock24(start.closes_time)}` : "No closing date"}<span className="register-muted"> (set at Release)</span></Row>}
      <Row label="Late tenders">{(released ? t.accept_late : start.accept_late) ? "Accepted, marked late" : "Refused after closing"}{!released && <span className="register-muted"> (set at Release)</span>}</Row>
      <Row label="Validity to">{p.valid_until ? shortDate(p.valid_until) : p.validity_days ? `${p.validity_days} days from closing` : "Not stated"}</Row>
      <Row label="Contact">{p.contact || "Not stated"}</Row>
      <Row label="Prices">{t.held ? "Held until closing" : released && t.closes_at ? "Open since closing" : "Open"}</Row>
      <Row label="Questions close">{p.questions_close ? <>{shortDate(p.questions_close)}{p.questions_close_default && <span className="register-muted"> (default)</span>}</> : "Not set"}</Row>
    </div></Band>}

    <Band title="Tenderers">
      {sheet.tenderers.length === 0 ? <p className="reg-empty">No firms invited{assembling ? " yet. Add the firms this tender goes to." : "."}</p>
        : <div className="tender-scroll"><table className="pl-table tender-firms">
          <thead><tr><th scope="col">Firm</th><th scope="col">Contact</th><th scope="col">Status</th><th scope="col">Opened</th><th scope="col">Addenda</th><th scope="col">Tender</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
          <tbody>{sheet.tenderers.map(f => <tr key={f.firm_id} data-declined={f.declined_at ? "" : undefined}>
            <th scope="row">{f.firm_name}{f.contact ? <span className="register-muted"> · {f.contact}</span> : null}</th>
            <td className="tender-email-cell"><EmailCell firm={f} onSave={email => saveEmail(f, email)} /></td>
            <td><span className="register-chip" data-band={f.status === "late" || f.status === "send_failed" ? "late" : undefined}>{f.words}</span>
              {f.declined_reason && <span className="register-muted"> “{f.declined_reason}”</span>}</td>
            <td>{f.opened_at ? shortDate(f.opened_at) : "—"}</td>
            <td className="tender-addenda-cell" data-band={f.addenda?.some(a => a.state === "to_check") ? "red" : undefined}>
              <AddendaCell firm={f} busy={busy} onToggle={a => void acknowledge(f, a)} /></td>
            <td>{f.tendered_at ? `${clockWords(f.tendered_at)} ${shortDate(f.tendered_at)}` : "—"}{f.tendered_at && t.held && <span className="register-muted" title="Its figures are held until closing"> · held</span>}</td>
            <td className="pl-num tender-firm-action">{!f.invited ? null : f.declined_at
              ? <button type="button" className="table-action" disabled={busy || t.status === "awarded"} onClick={() => void decline(f, false)}>Undo decline</button>
              : !f.submission_id && t.status !== "awarded" && <button type="button" className="table-action" disabled={busy} onClick={() => setDeclining(f)}>Decline…</button>}</td>
          </tr>)}</tbody>
        </table></div>}
      {assembling && <AddFirm exclude={sheet.tenderers.map(f => f.firm_id)} busy={busy} opened={addingFirm} onOpened={setAddingFirm} onAdd={invite} />}
    </Band>

    {assembling && <ReleaseCheck sheet={sheet} report={report} onAction={blockerGo} />}

    {(t.status === "closed" || t.status === "awarded") && t.closes_at && <Band title="Received at closing">
      {sheet.receipt.length === 0 ? <p className="reg-empty">No tender was received.</p>
        : <div className="tender-scroll"><table className="pl-table tender-receipt" aria-label="Received at closing">
          <thead><tr><th scope="col">Firm</th><th scope="col">Lodged</th><th scope="col">On time / Late</th><th scope="col">Files</th></tr></thead>
          <tbody>{sheet.receipt.map(r => <tr key={`${r.firm_id ?? r.files[0]?.submission_id}-${r.late}`}>
            <th scope="row">{r.firm_name}</th>
            <td>{clockWords(r.lodged_at)} {shortDate(r.lodged_at)}</td>
            <td>{r.late ? <span className="register-chip" data-band="late">Late</span> : r.by_link ? "On time" : <span className="register-muted">Filed by the project team</span>}</td>
            <td>{r.files.map(x => <span key={x.submission_id} className="tender-receipt-file">{x.filename}{x.replaced && <span className="register-muted"> (replaced)</span>}</span>)}</td>
          </tr>)}</tbody>
        </table></div>}
    </Band>}

    <Band title="Queries">
      {sheet.queries.length === 0 ? <p className="reg-empty">No queries{released && t.status === "out_to_tender" ? ". Firms ask on their link page; a phone or email query is typed in here." : ""}</p>
        : <div className="tender-scroll"><table className="pl-table tender-queries" aria-label="Queries">
          <thead><tr><th scope="col">No.</th><th scope="col">Question</th><th scope="col">Firm</th><th scope="col">Due</th><th scope="col">Status</th></tr></thead>
          <tbody>{sheet.queries.map(q => <tr key={q.id} data-closed={q.status === "withdrawn" ? "" : undefined}>
            <th scope="row">{onOpenQuery ? <button type="button" className="cell-link" aria-label={`Open ${q.label}`} onClick={() => onOpenQuery(q.id)}>{q.label}</button> : q.label}</th>
            <td className="tender-query-question">{q.title}</td>
            <td>{q.firm_name || "—"}</td>
            <td>{q.due ? shortDate(q.due) : "—"}{q.due_basis === "questions_close" && <span className="register-muted" title="The package's questions close, earlier than the response time"> · questions close</span>}</td>
            <td><span className="register-chip" data-band={q.late_days ? "late" : undefined}>{q.words}{q.late_days ? ` · ${plural(q.late_days, "day")} late` : ""}</span></td>
          </tr>)}</tbody>
        </table></div>}
      {(t.status === "issued" || t.status === "out_to_tender") && <p className="tender-band-action"><button type="button" className="table-action" disabled={busy} onClick={() => setAsking(true)}>+ Add query</button></p>}
    </Band>
    {!assembling && <Band title="Addenda">
      {sheet.addenda.length === 0 && !sheet.addendum_draft ? <p className="reg-empty">No addenda issued</p>
        : <div className="tender-scroll"><table className="pl-table tender-addenda" aria-label="Addenda">
          <thead><tr><th scope="col">No.</th><th scope="col">Issued</th><th scope="col">Contents</th><th scope="col">Closing</th><th scope="col">Opened by</th></tr></thead>
          <tbody>{sheet.addenda.map(a => <tr key={a.report_id}>
            <th scope="row">{a.number}</th>
            <td>{a.issued_at ? `${shortDate(a.issued_at)}, ${clockWords(a.issued_at)}` : "—"}</td>
            <td>{a.contents}{a.documents.some(d => d.superseded) && <span className="register-muted"> · a document since superseded</span>}</td>
            <td>{a.closes_at ? `Extended to ${shortDate(a.closes_at)}, ${clockWords(a.closes_at)}` : "Unchanged"}</td>
            <td>{a.opened_by} of {a.recipients}</td>
          </tr>)}
          {sheet.addendum_draft && <tr key="draft" className="tender-addendum-draft">
            <th scope="row">Draft</th>
            <td className="register-muted">Not issued</td>
            <td>{sheet.addendum_draft.contents}</td>
            <td>{sheet.addendum_draft.closes_at ? `To ${shortDate(sheet.addendum_draft.closes_at)}, ${clockWords(sheet.addendum_draft.closes_at)}` : "Unchanged"}</td>
            <td className="pl-num tender-firm-action">
              {canAddendum && <button type="button" className="table-action" disabled={busy} onClick={() => setAddending("add")}>Open</button>}
              <button type="button" className="table-action" disabled={busy} onClick={() => void discard(sheet.addendum_draft!)}>Discard</button></td>
          </tr>}</tbody>
        </table></div>}
    </Band>}

    {released && <IssuedDocuments sheet={sheet} documents={documents} onOpenReport={onOpenReport} onOpenDocument={onOpenDocument} />}

    {sheet.close_out && <CloseOutBand co={sheet.close_out} />}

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
      onReleased={words => { setReleasing(false); setError(""); setNotice(words); setReload(n => n + 1); }}
      onConflict={() => setReload(n => n + 1)} onSignedOut={onSignedOut} />}
    {addending && <AddendumDialog sheet={sheet} mode={addending} documents={documents} projectId={projectId} onCancel={() => setAddending(null)}
      onIssued={words => { setAddending(null); setError(""); setNotice(words); setReload(n => n + 1); }}
      onConflict={() => setReload(n => n + 1)} onSignedOut={onSignedOut} />}
    {asking && <QueryDialog firms={sheet.tenderers.filter(f => !f.declined_at)} busy={busy} onCancel={() => setAsking(false)}
      onConfirm={(question, firm) => { setAsking(false); void run(() => tenderApi.addQuery(projectId, sheet.package_id, question, firm), "Added the query. It is on the register.", "Could not add the query. Try again."); }} />}
    {closingOut && sheet.close_out && <CloseOutDialog sheet={sheet} projectId={projectId} onCancel={() => setClosingOut(false)}
      onSent={words => { setClosingOut(false); setError(""); setNotice(words); setReload(n => n + 1); }}
      onConflict={() => setReload(n => n + 1)} onSignedOut={onSignedOut} />}
    {clarifying && <ClarifyPicker firms={tendered} onCancel={() => setClarifying(false)}
      onPick={f => { setClarifying(false); const why = clarify.current(f); if (why) setError(why); }} />}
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

/**
 * "Closes Fri 12 Dec, 5:00 pm AEDT · 9 days". The days are Go's, read from
 * the tender's words ("closes in 9 days"), so the browser's clock is not
 * asked.
 */
function closingChip(t: Sheet["tender"]): string {
  if (!t.closes_at) return "No closing date";
  const at = `${shortDay(t.closes_at)}, ${clockWords(t.closes_at)} ${zoneWords(t.closes_at)}`;
  if (t.status !== "out_to_tender") return `Closed ${at}`;
  const days = /closes (in \d+ days|today|tomorrow)/.exec(t.words)?.[1]?.replace(/^in /, "");
  return `Closes ${at}${days ? ` · ${days}` : ""}`;
}

/** "17:00" as "5:00 pm". */
function clock24(hhmm: string): string {
  const [h, m] = hhmm.split(":").map(Number);
  return `${h % 12 || 12}:${String(m).padStart(2, "0")} ${h < 12 ? "am" : "pm"}`;
}

/** The request's name without the package's ("RFP — Town Planner" on Town Planner reads "RFP"). */
function requestName(report: string, pkg: string): string {
  if (!pkg || !report.includes(pkg)) return report;
  return report.replace(pkg, "").replace(/^[\s—–·:-]+|[\s—–·:-]+$/g, "") || report;
}

// EmailCell is the firm's contact email, the cell itself the field
// (DESIGN.md): it writes the firm record when it loses focus. A firm with
// none reads "add email" in the user's colour. Only this cell waits while
// it saves; a refused address goes back to the stored one (the sheet's
// banner says why).
function EmailCell({ firm, onSave }: { firm: Tenderer; onSave: (email: string) => Promise<boolean> }) {
  const [value, setValue] = useState(firm.email);
  const [saving, setSaving] = useState(false);
  useEffect(() => setValue(firm.email), [firm.email, firm.firm_version]);
  const save = async () => {
    const v = value.trim();
    if (v === firm.email) return;
    setSaving(true);
    const ok = await onSave(v);
    setSaving(false);
    if (!ok) setValue(firm.email);
  };
  return <input type="email" className="tender-email" aria-label={`Email for ${firm.firm_name}`} value={value} placeholder="add email" maxLength={254} size={1}
    data-missing={firm.email ? undefined : ""} readOnly={saving} aria-busy={saving}
    onChange={e => setValue(e.target.value)}
    onKeyDown={e => { if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") { setValue(firm.email); } }}
    onBlur={() => void save()} />;
}

/** "A1 ✓", "A2 to check": each issued addendum against the firm, Go's state in words. */
const ADDENDUM_WORDS: Record<TendererAddendum["state"], string> = {
  acknowledged: "✓", to_check: "to check", after_tender: "issued after this tender", opened: "opened", not_opened: "not opened", not_sent: "not sent",
};

// AddendaCell lists the firm against each addendum. On a firm's tender each
// is the PM's tick: pressing it marks the tender as acknowledging that
// addendum, or takes the mark off; pressing it again puts it back.
function AddendaCell({ firm, busy, onToggle }: { firm: Tenderer; busy: boolean; onToggle: (a: TendererAddendum) => void }) {
  const list = firm.addenda ?? [];
  if (list.length === 0) return <>—</>;
  const tendered = !!firm.submission_id && firm.status !== "withdrawn";
  return <span className="tender-addenda">{list.map(a => {
    const words = `A${a.number} ${ADDENDUM_WORDS[a.state]}`;
    const band = a.state === "to_check" ? "amber" : undefined;
    if (!tendered || a.state === "after_tender") return <span key={a.report_id} className="register-chip" data-band={band}>{words}</span>;
    const ticked = a.state === "acknowledged";
    return <button key={a.report_id} type="button" className="register-chip tender-ack" data-band={band} aria-pressed={ticked} disabled={busy}
      title={ticked ? `${a.source === "rule" ? "Its tender cites" : "Marked as acknowledging"} Addendum ${a.number}. Press to take the mark off.` : `Press if ${firm.firm_name}'s tender acknowledges Addendum ${a.number}.`}
      onClick={() => onToggle(a)}>{words}</button>;
  })}</span>;
}

function DeclineDialog({ firm, busy, onCancel, onConfirm }: { firm: Tenderer; busy: boolean; onCancel: () => void; onConfirm: (reason: string) => void }) {
  const [reason, setReason] = useState("");
  return <ConfirmDialog tone="plain" title={`${firm.firm_name} declined?`} message="The firm is marked declined and gets no Release or addendum. Undo decline puts it back."
    confirmLabel="Mark declined" busy={busy} busyLabel="Saving…" onCancel={onCancel} onConfirm={() => onConfirm(reason.trim())}>
    <label className="register-field">Reason (optional)<input className="input" value={reason} maxLength={200} onChange={e => setReason(e.target.value)} aria-label="Reason" /></label>
  </ConfirmDialog>;
}

// QueryDialog types in a query that came by phone or email: the question
// and, when known, the firm. It becomes a register row (TQ-n).
function QueryDialog({ firms, busy, onCancel, onConfirm }: { firms: Tenderer[]; busy: boolean; onCancel: () => void; onConfirm: (question: string, firm: string) => void }) {
  const [question, setQuestion] = useState("");
  const [firm, setFirm] = useState("");
  return <ConfirmDialog tone="plain" title="Add a query" message="A question a firm asked by phone or email. It is numbered on the register; answer it in the next addendum, where the firm is never named."
    confirmLabel="Add query" busy={busy} busyLabel="Saving…" confirmDisabled={!question.trim()} onCancel={onCancel} onConfirm={() => onConfirm(question.trim(), firm)}>
    <label className="register-field">Firm (optional)<select className="input" value={firm} onChange={e => setFirm(e.target.value)} aria-label="Firm">
      <option value="">Not recorded</option>{firms.map(f => <option key={f.firm_id} value={f.firm_id}>{f.firm_name}</option>)}</select></label>
    <label className="register-field">Question<textarea className="input" rows={4} maxLength={2000} value={question} autoFocus onChange={e => setQuestion(e.target.value)} aria-label="Question" /></label>
  </ConfirmDialog>;
}

// ReleaseDialog is Release's one confirmation (plan 6.3): the closing and
// the late switch as the page set them (tender assembly 4.5: they are set
// on the page, not here), each firm with the address it goes to, and the
// documents, listed and not attached. A firm with no email blocks it.
function ReleaseDialog({ sheet, documents, projectId, onCancel, onReleased, onConflict, onSignedOut }: {
  sheet: Sheet; documents: TenderDocument[]; projectId: string;
  onCancel: () => void; onReleased: (words: string) => void; onConflict: () => void; onSignedOut: () => void;
}) {
  const start = startingClosing(sheet);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const going = sheet.tenderers.filter(live);
  const missing = going.filter(f => !f.email.trim());
  // The server's blockers other than a firm with no email, which is listed against that firm below.
  const other = sheet.release.blockers.filter(b => !missing.some(f => b.includes(f.firm_name)));
  const p = sheet.particulars;
  const title = (id: string) => documents.find(d => d.id === id)?.title ?? (id === p.request_document?.id ? p.request_document.title : "A filed document");
  const release = async () => {
    setSending(true); setError("");
    try {
      const r = await tenderApi.release(projectId, sheet.package_id, { closes_on: start.closes_on || null, closes_time: start.closes_time || "17:00", accept_late: start.accept_late });
      const numbers = r.messages.flatMap(m => m.number ? [`TR-${String(m.number).padStart(3, "0")}`] : []);
      onReleased(`Released to ${plural(r.messages.length, "firm")}${numbers.length ? ` (${numbers.join(", ")})` : ""}. Each message is in Messages.`);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
      // The tender changed under the dialog (released elsewhere, a firm's email): read it again.
      if (e instanceof ApiError && e.status === 409) onConflict();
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
      <h3>Closing</h3>
      <p>{sheet.tender.closes_at ? closingWords(sheet.tender.closes_at) : "No closing date: nothing will be late."}
        {" · "}{start.accept_late ? "late tenders accepted, marked late" : "late tenders refused"}</p>
      <p className="register-muted">Change the closing on the tender page before releasing.</p>
      <h3>Goes to</h3>
      {n === 0 ? <p className="send-error">No firm to release to. Invite one on Procurement.</p>
        : <ul className="tender-release-firms">{going.map(f => <li key={f.firm_id}>{f.firm_name}: {f.email.trim()
          ? <span>{f.email}</span>
          : <span className="send-error" role="alert">Add an email for {f.firm_name}, or remove it.</span>}</li>)}</ul>}
      {other.map(b => <p key={b} className="send-error" role="alert">{b}</p>)}
      <h3>{p.request_kind === "document" ? "Documents" : `${p.report_title || "The request"}${p.issue_number ? `, issue ${p.issue_number}` : ""}`}</h3>
      {p.document_ids.length === 0 ? <p className="register-muted">The issued request only; it lists no other documents.</p>
        : <ul className="tender-release-docs">{p.document_ids.map(id => <li key={id}>{title(id)}</li>)}</ul>}
      <p className="register-muted">Firms download these from their link; nothing is attached.</p>
      {error && <p className="send-error" role="alert">{error}</p>}
    </div>
  </ConfirmDialog>;
}

// AddendumDialog is Add addendum and Extend closing (plan 6.3): up to three
// parts (answers typed once, the asker never printed; filed documents,
// superseded revisions marked; a new closing), then Issue to every firm not
// declined. Inside five working days of closing it offers Go's extension,
// ticked. Issue saves the draft and issues it; a failed issue leaves the
// draft on the sheet.
function AddendumDialog({ sheet, mode, documents, projectId, onCancel, onIssued, onConflict, onSignedOut }: {
  sheet: Sheet; mode: "add" | "extend"; documents: TenderDocument[]; projectId: string;
  onCancel: () => void; onIssued: (words: string) => void; onConflict: () => void; onSignedOut: () => void;
}) {
  const draft = sheet.addendum_draft;
  const w = sheet.addendum_window;
  const start = draft?.closes_at ? sydneyInputs(draft.closes_at) : w ? sydneyInputs(w.extend_to) : mode === "extend" && sheet.tender.closes_at ? sydneyInputs(sheet.tender.closes_at) : null;
  // Open queries not marked private can be answered here, once, to all.
  const open = sheet.queries.filter(q => q.status === "open" && !q.private);
  const [answers, setAnswers] = useState<AddendumAnswer[]>(draft?.answers.length ? draft.answers : mode === "add" && open.length === 0 ? [{ question: "", answer: "" }] : []);
  const [docs, setDocs] = useState<string[]>(draft?.documents.map(d => d.id) ?? []);
  const [extend, setExtend] = useState(!!(draft?.closes_at || w || mode === "extend"));
  const [on, setOn] = useState(start?.on ?? "");
  const [time, setTime] = useState(start?.time ?? "17:00");
  const [filter, setFilter] = useState("");
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const going = sheet.tenderers.filter(live);
  const missing = going.filter(f => !f.email.trim());
  const typed = answers.filter(a => a.question.trim() || a.answer.trim());
  const half = typed.some(a => !a.question.trim() || !a.answer.trim());
  const closing = extend && on ? { closes_on: on, closes_time: time || "17:00" } : { closes_on: null };
  const empty = typed.length === 0 && docs.length === 0 && !closing.closes_on;
  const next = (sheet.addenda.at(-1)?.number ?? 0) + 1;
  // An addendum sends filed documents.
  const shown = documents.filter(d => (!d.status || d.status === "filed") && (!filter.trim() || `${d.number ?? ""} ${d.title}`.toLowerCase().includes(filter.trim().toLowerCase())));
  const named = (id: string) => documents.find(d => d.id === id) ?? draft?.documents.find(d => d.id === id);
  // The draft as last saved from this dialog, so a second press edits it.
  const [held, setHeld] = useState(draft ? { id: draft.report_id, version: draft.version } : null);
  const [warn, setWarn] = useState<string[]>(draft?.name_warnings ?? []);
  const [checked, setChecked] = useState(false);
  const issue = async () => {
    setSending(true); setError("");
    try {
      const parts = { answers: typed.map(a => ({ question: a.question.trim(), answer: a.answer.trim(), ...(a.query_id ? { query_id: a.query_id } : {}) })), document_ids: docs, ...closing };
      const saved = held ? await tenderApi.editAddendum(projectId, sheet.package_id, held.id, parts, held.version) : await tenderApi.draftAddendum(projectId, sheet.package_id, parts);
      setHeld({ id: saved.report_id, version: saved.version });
      // Go found a firm's name in the wording: the PM checks it and ticks
      // before it goes. The draft is saved; nothing is sent.
      const named = saved.name_warnings ?? [];
      setWarn(named);
      if (named.length > 0 && !checked) return;
      const r = await tenderApi.issueAddendum(projectId, sheet.package_id, saved.report_id, named.length > 0 && checked);
      onIssued(`Addendum ${r.addendum.number ?? next} issued to ${plural(r.messages.length, "firm")}. Each message is in Messages.`);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
      if (e instanceof ApiError && e.status === 409) onConflict();
      setError(e instanceof ApiError && e.message && e.status !== 0 && e.status < 500 ? e.message
        : e instanceof ApiError && e.status === 0 ? e.message : "The addendum did not go. Nothing was sent. Try again.");
    } finally { setSending(false); }
  };
  // New wording is checked afresh: the tick is for the words it was given on.
  const setAnswer = (i: number, part: Partial<AddendumAnswer>) => { setChecked(false); setAnswers(list => list.map((a, j) => j === i ? { ...a, ...part } : a)); };
  const queryOf = (id?: string): TenderQuery | undefined => id ? sheet.queries.find(q => q.id === id) : undefined;
  // Picking a query adds an answer with its question filled in, to reword
  // in neutral terms; unpicking takes that answer out.
  const pick = (q: TenderQuery, on: boolean) => setAnswers(list => on
    ? [...list.filter(a => a.question.trim() || a.answer.trim() || a.query_id), { question: q.question, answer: "", query_id: q.id }]
    : list.filter(a => a.query_id !== q.id));
  const n = going.length;
  return <ConfirmDialog tone="plain" title={mode === "extend" ? `Extend closing for ${sheet.package_title}?` : `Addendum ${next} to ${sheet.package_title}`}
    message={`It goes to every firm not declined, each its own email with the notice attached, sent together or not at all. You are copied in. Once issued it is never changed.`}
    confirmLabel={`Issue to ${plural(n, "firm")}`} busy={sending} busyLabel="Issuing…" confirmDisabled={empty || half || missing.length > 0 || n === 0 || (extend && !on) || (warn.length > 0 && !checked)}
    onCancel={onCancel} onConfirm={() => void issue()}>
    <div className="tender-release tender-addendum">
      {w && <p className="tender-addendum-window" role="status">Closes in {plural(w.working_days_left, "working day")}.
        <label className="tender-release-late"><input type="checkbox" checked={extend} onChange={e => { setExtend(e.target.checked); if (e.target.checked && !on) { const x = sydneyInputs(w.extend_to); setOn(x.on); setTime(x.time); } }} /> Extend to {closingWords(w.extend_to)}?</label></p>}
      {mode === "add" && <>
        <h3>Answers</h3>
        <p className="register-muted">The question in neutral words and your answer. The firm that asked is never named. It is not in the notice, the email or any firm's link page.</p>
        {open.length > 0 && <fieldset className="tender-addendum-queries"><legend>Open queries</legend>
          <ul className="tender-addendum-picker">{open.map(q => <li key={q.id}><label>
            <input type="checkbox" checked={answers.some(a => a.query_id === q.id)} onChange={e => pick(q, e.target.checked)} />
            {" "}{q.label} {q.title}{q.firm_name ? <span className="register-muted"> · {q.firm_name}</span> : null}</label></li>)}</ul>
        </fieldset>}
        {answers.map((a, i) => <div key={a.query_id ?? i} className="tender-addendum-answer">
          {queryOf(a.query_id) && <p className="register-muted">Answers {queryOf(a.query_id)!.label}.</p>}
          <label className="register-field">Question {i + 1}<textarea className="input" rows={2} maxLength={2000} value={a.question} onChange={e => setAnswer(i, { question: e.target.value })} /></label>
          {queryOf(a.query_id) && <p className="register-muted">Reword so the asker cannot be identified.</p>}
          <label className="register-field">Answer {i + 1}<textarea className="input" rows={2} maxLength={4000} value={a.answer} onChange={e => setAnswer(i, { answer: e.target.value })} /></label>
          <button type="button" className="cell-link" onClick={() => setAnswers(list => list.filter((_, j) => j !== i))}>Remove</button>
        </div>)}
        <button type="button" className="cell-link" onClick={() => setAnswers(list => [...list, { question: "", answer: "" }])}>Add an answer</button>
        {half && <p className="send-error" role="alert">Give each answer its question and its answer.</p>}
        <h3>Documents</h3>
        {docs.length > 0 && <ul className="tender-release-docs">{docs.map(id => { const d = named(id); return <li key={id}>{d ? `${d.number ? `${d.number} ` : ""}${d.title}${d.revision ? ` rev ${d.revision}` : ""}` : "A filed document"}{d?.superseded && <span className="register-muted"> (superseded)</span>} <button type="button" className="cell-link" onClick={() => setDocs(list => list.filter(x => x !== id))}>Remove</button></li>; })}</ul>}
        <label className="register-field">Find a filed document<input className="input" value={filter} onChange={e => setFilter(e.target.value)} aria-label="Find a filed document" /></label>
        <ul className="tender-addendum-picker">{shown.slice(0, 50).map(d => <li key={d.id}><label>
          <input type="checkbox" checked={docs.includes(d.id)} onChange={e => setDocs(list => e.target.checked ? [...list, d.id] : list.filter(x => x !== d.id))} />
          {" "}{d.number ? `${d.number} ` : ""}{d.title}{d.revision ? ` rev ${d.revision}` : ""}{d.superseded && <span className="register-muted"> (superseded)</span>}</label></li>)}</ul>
        <p className="register-muted">Firms download these from their link; only the notice is attached.</p>
      </>}
      {mode === "add" && sheet.queries.some(q => q.status === "open" && q.private) && <p className="register-muted">A query marked private is not listed: its answer goes to that firm alone.</p>}
      {mode === "extend" && draft && (draft.answers.length > 0 || draft.documents.length > 0) && <p className="register-muted">The open draft's {draft.contents.replace(" · new closing", "")} go with this extension.</p>}
      <fieldset className="tender-release-closing"><legend>{mode === "extend" ? "New closing" : "New closing (optional)"}</legend>
        {!w && mode === "add" && <label className="tender-release-late"><input type="checkbox" checked={extend} onChange={e => setExtend(e.target.checked)} /> Move the closing</label>}
        {extend && <>
          <label>Date <input type="date" className="input" aria-label="New closing date" value={on} onChange={e => setOn(e.target.value)} /></label>
          <label>Time <input type="time" className="input" aria-label="New closing time" value={time} onChange={e => setTime(e.target.value)} /></label>
          <span className="register-muted">Sydney time{sheet.tender.closes_at ? `; now ${closingWords(sheet.tender.closes_at)}` : ""}</span>
        </>}
      </fieldset>
      <h3>Goes to</h3>
      {n === 0 ? <p className="send-error">No firm to send to.</p>
        : <ul className="tender-release-firms">{going.map(f => <li key={f.firm_id}>{f.firm_name}: {f.email.trim()
          ? <span>{f.email}</span>
          : <span className="send-error" role="alert">Add an email for {f.firm_name}, or remove it.</span>}</li>)}</ul>}
      {warn.length > 0 && <div className="tender-addendum-names" role="alert">
        <p>The wording names {warn.join(", ")}, {warn.length === 1 ? "a firm" : "firms"} on this package. An addendum goes to every tenderer: reword it so no one can tell who asked.</p>
        <label className="tender-release-late"><input type="checkbox" checked={checked} onChange={e => setChecked(e.target.checked)} /> I have checked the wording: it does not identify who asked</label>
      </div>}
      {error && <p className="send-error" role="alert">{error}</p>}
    </div>
  </ConfirmDialog>;
}

const LETTER: Record<CloseOutLetter["kind"], string> = { award: "Award letter", unsuccessful: "Unsuccessful notice" };
const tr = (n: number) => `TR-${String(n).padStart(3, "0")}`;
const letterWord = (kind: string) => LETTER[kind as CloseOutLetter["kind"]] ?? "Letter";

// CloseOutBand lists the close-out letters and what was sent; after an Undo
// of the award, the letters sent under it stay listed as sent.
function CloseOutBand({ co }: { co: NonNullable<Sheet["close_out"]> }) {
  return <Band title="Close-out letters">
    {co.awarded && co.letters.length > 0 && <div className="tender-scroll"><table className="pl-table tender-letters" aria-label="Close-out letters">
      <thead><tr><th scope="col">Letter</th><th scope="col">Firm</th><th scope="col">Sent</th></tr></thead>
      <tbody>{co.letters.map(l => <tr key={l.firm_id}>
        <th scope="row">{LETTER[l.kind]}</th><td>{l.firm_name}</td>
        <td>{l.other ? <span className="register-muted">{l.words}</span> : l.sent ? `${tr(l.sent.number)}, ${shortDate(l.sent.sent_at)} ${clockWords(l.sent.sent_at)}` : <span className="register-muted">Not sent</span>}</td>
      </tr>)}</tbody>
    </table></div>}
    {co.awarded && co.letters.length === 0 && <p className="reg-empty">No firm is due a letter.</p>}
    {co.awarded && co.no_letter.length > 0 && <p className="register-muted">No letter to {co.no_letter.join(", ")}: they did not tender, declined or withdrew.</p>}
    {co.earlier.length > 0 && <p className="register-muted" role="note">Sent under an award since undone, and they stay sent: {co.earlier.map(l => `${letterWord(l.kind)} to ${l.firm_name} (${tr(l.number)})`).join("; ")}.</p>}
  </Band>;
}

// ClarifyPicker chooses the firm a clarification goes to: one firm that
// tendered. Send then opens filled in, To that firm alone.
function ClarifyPicker({ firms, onCancel, onPick }: { firms: Tenderer[]; onCancel: () => void; onPick: (f: Tenderer) => void }) {
  const [firm, setFirm] = useState(firms[0]?.firm_id ?? "");
  const chosen = firms.find(f => f.firm_id === firm);
  return <ConfirmDialog tone="plain" title="Send a clarification" message="A clarification goes in writing to one firm about its own tender. Send opens filled in, to that firm alone."
    confirmLabel="Open Send" confirmDisabled={!chosen || !chosen.email} onCancel={onCancel} onConfirm={() => chosen && onPick(chosen)}>
    <label className="register-field">Firm<select className="input" value={firm} onChange={e => setFirm(e.target.value)} aria-label="Firm">
      {firms.map(f => <option key={f.firm_id} value={f.firm_id}>{f.firm_name}{f.email ? "" : " (no email)"}</option>)}</select></label>
  </ConfirmDialog>;
}

// CloseOutDialog is Close-out letters (plan 3.3 item 7, D10): the award
// letter first, then one unsuccessful notice per other firm that tendered,
// each in Go's wording and editable here. One press sends every letter not
// yet sent, the award letter queued first; a letter sent is shown as sent
// and never goes again. Firms that did not tender get nothing.
function CloseOutDialog({ sheet, projectId, onCancel, onSent, onConflict, onSignedOut }: {
  sheet: Sheet; projectId: string; onCancel: () => void; onSent: (words: string) => void; onConflict: () => void; onSignedOut: () => void;
}) {
  const co = sheet.close_out!;
  const due = co.letters.filter(l => !l.sent);
  const [bodies, setBodies] = useState<Record<string, string>>(() => Object.fromEntries(due.map(l => [l.firm_id, l.body])));
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const missing = due.filter(l => !l.email.trim());
  const empty = due.some(l => !(bodies[l.firm_id] ?? "").trim());
  const send = async () => {
    setSending(true); setError("");
    try {
      const r = await tenderApi.closeOut(projectId, sheet.package_id, due.map(l => ({ firm_id: l.firm_id, body: bodies[l.firm_id] ?? "" })));
      const numbers = r.messages.flatMap(m => m.number ? [tr(m.number)] : []);
      onSent(`Sent ${plural(r.messages.length, "letter")}${numbers.length ? ` (${numbers.join(", ")})` : ""}, the award letter first. Each message is in Messages.`);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
      if (e instanceof ApiError && e.status === 409) onConflict();
      setError(e instanceof ApiError && e.message && e.status !== 0 && e.status < 500 ? e.message
        : e instanceof ApiError && e.status === 0 ? e.message : "The letters did not go. Nothing was sent. Try again.");
    } finally { setSending(false); }
  };
  return <ConfirmDialog tone="plain" title={`Close-out letters for ${sheet.package_title}`}
    message="The successful firm is told first: its letter is queued before the others. Each firm gets its own email; you are copied in. An unsuccessful notice names no other firm and no price."
    confirmLabel={due.length === 0 ? "All sent" : `Send ${plural(due.length, "letter")}`} busy={sending} busyLabel="Sending…"
    confirmDisabled={due.length === 0 || missing.length > 0 || empty} onCancel={onCancel} onConfirm={() => void send()}>
    <div className="tender-release tender-closeout">
      {co.award_letter_gone && <p className="register-muted" role="note">An award letter went to {co.award_letter_gone.firm_name} ({tr(co.award_letter_gone.number)}) under an earlier award. None goes again: write to the firm through Send.</p>}
      {co.letters.map(l => <div key={l.firm_id} className="tender-closeout-letter" data-sent={l.sent ? "" : undefined}>
        <h3>{LETTER[l.kind]} · {l.firm_name}</h3>
        {l.other ? <p className="register-muted">{l.words}</p> : l.sent
          ? <p className="register-muted">Sent {shortDate(l.sent.sent_at)}, {clockWords(l.sent.sent_at)} ({tr(l.sent.number)}). It is not sent again.</p>
          : <>
            <p className="register-muted">To {l.email || <span className="send-error" role="alert">no email: add it on the sheet</span>} · {l.subject}</p>
            <label className="register-field">Letter to {l.firm_name}<textarea className="input" rows={7} maxLength={10000} value={bodies[l.firm_id] ?? ""}
              onChange={e => setBodies(b => ({ ...b, [l.firm_id]: e.target.value }))} /></label>
          </>}
      </div>)}
      <p className="register-muted">{co.no_letter.length > 0 ? `Firms that did not tender get nothing: ${co.no_letter.join(", ")}.` : "Firms that did not tender get nothing."}</p>
      {error && <p className="send-error" role="alert">{error}</p>}
    </div>
  </ConfirmDialog>;
}
