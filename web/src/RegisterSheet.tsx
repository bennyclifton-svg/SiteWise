// A register row opened as one sheet in the middle panel (owner,
// 20 November 2026). An RFI's sheet holds who it goes to, its question, its
// transmittal and its history, and its one Send goes through the same
// POST /transmittals and checks as the Send dialog. Every edit goes through
// POST /ops (area delivery) with Undo. Nothing here calls Jev or the model;
// every date shown is a record's own.

import { useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, request } from "./api";
import { statusChip, statusItems } from "./Delivery";
import { ClaimDetail } from "./ClaimSheet";
import { Addressed, Responses } from "./ItemThread";
import { QueryDetail } from "./QuerySheet";
import { numberLabel, rfiNumber, type DeliveryRecord, type RFIDetails } from "./deliveryApi";
import type { MailMessage } from "./mailApi";
import { BackButton, MoreMenu, type MenuItem } from "./PageActions";
import { PanelHead, PrimaryButton } from "./PanelHead";
import { RfpTransmittal, type TransmittalSelection } from "./RfpTransmittal";
import { editOps, type RegisterData } from "./registerData";
import { rfiHistory, rowHistory, type HistoryLine } from "./registerHistory";
import { cond, GATE_WORDS, KIND, RECEIVED, STATUSES } from "./registerKinds";
import { FirmAddresses, split } from "./SendDialog";
import { PrepareResponse } from "./PrepareResponse";
import { DescribeBar, DraftedNote, DraftedSendCheck, DraftedStrip } from "./DescribeBar";
import "./register.css";

/** What chat filled in when it opened an RFI to send (dialog send with rfi), or an item's reply (dialog respond):
 * the reply's words with their sources, and on a claim received a proposed result. */
export interface SheetFill {
  n: number; to?: string; cc?: string; subject?: string; warning?: string; reply?: string; replyDrafted?: string;
  result?: { outcome: string; days_granted?: string; approved?: string; reasons?: string; source: string };
}

interface Props {
  data: RegisterData;
  id: string;
  projectId: string;
  backTo: string;
  onClose: () => void;
  documents: { id: string; title: string }[];
  transmittal?: TransmittalSelection;
  onOpenDocument: (id: string) => void;
  /** Opens a message of the thread in the repository's Messages. */
  onOpenMessage: (id: string) => void;
  /** A message was queued: the repository's Messages reads again. */
  onSent: () => void;
  fill?: SheetFill;
}

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const sourceIds = (r: DeliveryRecord) => [...new Set((r.provenance.sources ?? []).flatMap(s => s.document_id ? [s.document_id] : []))];

export function RegisterSheet(props: Props) {
  const { data, id, backTo, onClose } = props;
  const row = data.rowOf(id);
  // The breadcrumb is the top line of the sheet's heading (PanelHead).
  const crumbs = <BackButton to={backTo} onClick={onClose} title={`Back to ${backTo} (Esc)`} here={row ? rowLabel(row) : undefined} />;
  useEffect(() => {
    // Escape in the right-hand panel belongs to its tables (clearing a selection).
    const key = (e: KeyboardEvent) => { if (e.key === "Escape" && !(e.target as HTMLElement).closest("input,textarea,select,[role=menu],[role=dialog],.project-side-panel")) onClose(); };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [onClose]);
  if (!data.view) return <section className="register-sheet" aria-label="Register row"><PanelHead crumbs={crumbs} title="Register row" /><p role="status">Opening…</p></section>;
  if (!row) return <section className="register-sheet" aria-label="Register row"><PanelHead crumbs={crumbs} title="Register row" /><p className="reg-empty">This row is no longer on the register.</p></section>;
  return <section className="register-sheet" aria-label={`${rowLabel(row)} ${row.title}`} aria-busy={data.busy}>
    {row.kind === "rfi" ? <RfiSheet {...props} row={row} crumbs={crumbs} /> : <OtherSheet {...props} row={row} crumbs={crumbs} />}
  </section>;
}

/** One band of the sheet, headed as an RFP's sections are. */
export function Band({ title, children, className = "" }: { title: string; children: ReactNode; className?: string }) {
  return <section className={`report-section register-band ${className}`.trim()}>
    <div className="report-section-head section-band"><h3>{title}</h3></div>
    {children}
  </section>;
}

// Every correspondence sheet has one anatomy (owner, 5 December 2026): the
// heading; in the main column the item as a card (a blue head naming the
// kind and which way it went, its lines, its words, a foot with its action
// and what is owed), then a card for its result, Responses, and History
// folded; beside it, the Particulars. Each card's head is the app's one
// section band, the Profile's and the RFP's.

/** The sheet's two columns: the item and what came of it; its particulars beside. */
export function SheetBody({ side, children }: { side: ReactNode; children: ReactNode }) {
  return <div className="register-sheet-body">
    <div className="register-sheet-main">{children}</div>
    <aside className="register-sheet-side" aria-label="Particulars">{side}</aside>
  </div>;
}

/** The item itself, as a compose card. */
export function ItemCard({ title, foot, children }: { title: string; foot?: ReactNode; children: ReactNode }) {
  return <section className="compose-card register-item-card" aria-label={title}>
    <div className="report-section-head section-band"><h3>{title}</h3></div>
    {children}
    {foot && <div className="compose-foot">{foot}</div>}
  </section>;
}

/** One line of the item card: its name, then a field (a label wraps it) or a value. */
export function CardLine({ label, children, value = false, drafted = false }: { label: string; children: ReactNode; value?: boolean; drafted?: boolean }) {
  const inner = <><span className="compose-label">{label}</span>{children}</>;
  const mark = drafted ? "" : undefined;
  return value ? <div className="compose-line compose-value" data-drafted={mark}>{inner}</div> : <label className="compose-line" data-drafted={mark}>{inner}</label>;
}

/** The Particulars card beside the item: label | value rows. */
export function Particulars({ children }: { children: ReactNode }) {
  return <Band title="Particulars"><div className="pf-grid register-grid">{children}</div></Band>;
}

/** One particular, read only; pass field for a row whose value is an input. */
export function Particular({ label, children, field = false, band }: { label: string; children: ReactNode; field?: boolean; band?: string }) {
  const inner = <><span className="pf-label">{label}</span><span className="pf-value" data-band={band}>{children}</span></>;
  return field ? <label className="pf-row">{inner}</label> : <div className="pf-row">{inner}</div>;
}

/** History as a folded card: open when something in it waits for the PM, and once opened it stays open. */
export function HistoryFold({ count, actionable = false, title = "History", children }: { count: number; actionable?: boolean; title?: string; children: ReactNode }) {
  const [open, setOpen] = useState(actionable);
  useEffect(() => { if (actionable) setOpen(true); }, [actionable]);
  // A line that arrives while the sheet is open (the PM's send, a link, a
  // reply) is news: show it rather than leave it folded away.
  const seen = useRef(count);
  useEffect(() => { if (count > seen.current) setOpen(true); seen.current = count; }, [count]);
  return <details className="compose-card register-history-fold" open={open} onToggle={e => setOpen(e.currentTarget.open)}>
    <summary className="report-section-head section-band"><h3>{title} · {plural(count, "event")}</h3></summary>
    {children}
  </details>;
}

/** Which way an item went, for its card's head: "EOT claim · received". */
export function cardTitle(kind: string, out: boolean): string {
  return `${KIND[kind]?.[0] ?? kind} · ${out ? "raised by you" : "received"}`;
}

/** "RFI-003", "Condition 14", or the kind's name. */
export function rowLabel(r: DeliveryRecord): string {
  if (r.kind === "condition") return `Condition ${cond(r).number ?? ""}`.trim();
  return numberLabel(r.kind, r.number) || KIND[r.kind]?.[0] || r.kind;
}

// Head is the sheet's heading (PanelHead): the breadcrumb, number and
// title, the status chip that says who holds it, the due chip, then Send as
// the one primary action (an RFI only) and the three dots.
function Head({ row, data, crumbs, action, extra = [], projectId }: { row: DeliveryRecord; data: RegisterData; crumbs: ReactNode; action?: ReactNode; extra?: MenuItem[]; projectId: string }) {
  const [renaming, setRenaming] = useState(false);
  // One item as a PDF: its particulars, its words, its result and its thread.
  const exportItem: MenuItem = { label: "Export as PDF", icon: null, onSelect: () => { window.location.href = `/api/projects/${projectId}/delivery/${row.id}/export?format=pdf`; } };
  const run = (fields: Record<string, unknown>, label: string) => data.run(editOps([row], fields), label, "sheet");
  const status = statusItems([row], data.busy, (s, label) => void run({ status: s }, label)).flatMap(m => typeof m === "object" && "label" in m ? [{ label: m.label, icon: null, disabled: m.disabled, onSelect: m.onSelect }] : []);
  const items: MenuItem[] = [{ label: "Rename", icon: null, disabled: data.busy, onSelect: () => setRenaming(true) }, ...status, ...extra, exportItem,
    { label: "Remove from register", icon: null, disabled: data.busy, onSelect: () => void run({ retired: true }, "Removed.") }];
  const due = row.kind === "condition" ? GATE_WORDS[cond(row).stage ?? ""] ?? "Gate not known" : row.target_date ? `Due ${row.target_date}` : "";
  return <PanelHead
    className="register-sheet-head"
    crumbs={crumbs}
    title={renaming
      ? <input className="input register-rename" defaultValue={row.title} maxLength={200} autoFocus aria-label="Item"
        onKeyDown={e => { if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") { e.currentTarget.value = row.title; e.currentTarget.blur(); } }}
        onBlur={e => { const v = e.target.value.trim(); setRenaming(false); if (v && v !== row.title) void run({ title: v }, "Renamed."); }} />
      : <>{rowLabel(row)} · {row.title}</>}
    action={action}
    more={<MoreMenu label={`${rowLabel(row)} actions`} items={items} />}
  >
    <span className="register-chip register-status" data-band={(row.readings?.length ?? 0) > 0 || row.review_status === "proposed" ? "amber" : undefined}>{statusChip(row)}</span>
    {due && <span className="register-chip" data-band={row.late_days ? "late" : undefined}>{due}{row.late_days ? ` · ${plural(row.late_days, "day")} late` : ""}</span>}
  </PanelHead>;
}

function Notice({ data }: { data: RegisterData }) {
  return <>
    {data.error && data.last?.from !== "list" && <div className="banner" role="alert"><p>{data.error}</p></div>}
    {data.last && data.last.from === "sheet" && <p className="reg-notice" role="status">{data.last.label} <button type="button" className="cell-link" disabled={data.busy} onClick={data.undo}>Undo</button></p>}
    {data.said && !data.last && <p className="reg-notice" role="status">{data.said}</p>}
  </>;
}

function RfiSheet({ row, crumbs, data, projectId, documents, transmittal, onOpenDocument, onOpenMessage, onSent, fill }: Props & { row: DeliveryRecord; crumbs: ReactNode }) {
  const d = row.details as RFIDetails;
  const number = rfiNumber(row.number);
  const defaultSubject = `${number} ${row.title}`.trim();
  const saved = { to: (d.to ?? []).join(", "), cc: (d.cc ?? []).join(", "), subject: d.subject ?? "", question: d.question ?? "" };
  const [to, setTo] = useState(saved.to);
  const [cc, setCc] = useState(saved.cc);
  const [subject, setSubject] = useState(saved.subject);
  const [question, setQuestion] = useState(saved.question);
  const [warning, setWarning] = useState("");
  const [sending, setSending] = useState(false);
  const [sendNote, setSendNote] = useState<{ error?: string; done?: string } | null>(null);
  const pending = useRef<Promise<unknown> | null>(null);
  // A read after any write brings the row's saved values in, except into a
  // field the PM has changed since the last read: the save of one field
  // must not wipe what is being typed in the next.
  const was = useRef({ id: row.id, ...saved });
  useEffect(() => {
    const before = was.current, fresh = before.id !== row.id;
    const take = (now: string, old: string, set: (fn: (v: string) => string) => void) => set(v => (fresh || v.trim() === old.trim() ? now : v));
    take(saved.to, before.to, setTo); take(saved.cc, before.cc, setCc); take(saved.subject, before.subject, setSubject); take(saved.question, before.question, setQuestion);
    was.current = { id: row.id, ...saved };
  }, [row.id, row.version]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { setSendNote(null); setWarning(""); }, [row.id]);
  // Chat opened this RFI to send it: its fields go in, unsaved, for the PM to check.
  useEffect(() => {
    if (!fill) return;
    if (fill.to !== undefined) setTo(fill.to);
    if (fill.cc !== undefined) setCc(fill.cc);
    if (fill.subject !== undefined) setSubject(fill.subject);
    setWarning(fill.warning ?? "");
  }, [fill]);

  // The sheet saves one field at a time, as each loses focus, so two saves
  // can be in flight together (To, then Cc). Each goes after the one before,
  // and without a version: Go puts the field into the row's current details
  // (liftRFIFields) and takes the version it holds, so the second save
  // neither fails on the first's new version nor undoes it.
  const save = (fields: Record<string, unknown>, label = "Saved.") => {
    const p = Promise.resolve(pending.current).catch(() => undefined)
      .then(() => data.run([{ op: "delivery.edit", fields: { item: row.id, ...fields } }], label, "sheet"));
    pending.current = p;
    return p;
  };
  const dirty = () => {
    const out: Record<string, unknown> = {};
    if (to.trim() !== saved.to) out.to = split(to);
    if (cc.trim() !== saved.cc) out.cc = split(cc);
    if (subject.trim() !== saved.subject && subject.trim() !== defaultSubject) out.subject = subject.trim();
    if (question !== saved.question) out.question = question;
    return out;
  };
  const saveIfChanged = (key: "to" | "cc" | "subject" | "question") => {
    const f = dirty();
    if (key in f) void save({ [key]: f[key] });
  };

  const recipients = split(to), copies = split(cc), docs = sourceIds(row);
  const sendOff = data.view?.send_off ?? "";
  const what = `Send to ${plural(recipients.length + copies.length, "address", "addresses")} with ${plural(docs.length, "document")}`;
  const why = sendOff || (recipients.length === 0 ? "Add who it goes to under To." : "");
  // Send: what is on the sheet, through the one send route. A field the PM
  // changed is saved first, so the RFI keeps what went.
  const send = async () => {
    setSending(true); setSendNote(null);
    try {
      await pending.current;
      const f = dirty();
      if (Object.keys(f).length) await save(f);
      const m = await request<MailMessage>("POST", `/projects/${projectId}/transmittals`, {
        to: recipients, cc: copies, subject: (subject.trim() || defaultSubject), note: question, document_ids: docs, rfi: row.id,
      });
      setWarning("");
      const tr = m.number ? ` as TR-${String(m.number).padStart(3, "0")}` : "";
      setSendNote({ done: `Sent${tr}. It is in Messages.` });
      onSent();
      data.reload();
    } catch (e) {
      setSendNote({ error: e instanceof ApiError && e.message ? e.message : "The message could not be sent. Try again." });
    } finally { setSending(false); }
  };

  const titleOf = (doc: string) => documents.find(x => x.id === doc)?.title ?? "a document";
  const lines = rfiHistory(row, titleOf);
  const accept = (reading: string) => void data.run(editOps([row], { accept_reading: reading }), "Accepted the answer.", "sheet");
  const dismiss = (reading: string) => void data.run([{ op: "delivery.edit", fields: { item: row.id, dismiss_readings: [reading] } }], "Dismissed.", "sheet");
  // A reply with no possible answer to accept: the same edit the PM could
  // make by hand, its document an answer and the RFI answered on the
  // reply's own date.
  const useReply = (l: HistoryLine) => {
    if (l.readingId) return accept(l.readingId);
    if (!l.documentId) return;
    const fields: Record<string, unknown> = { details: { answer_documents: [...(d.answer_documents ?? []), l.documentId] }, status: "answered" };
    if (!row.actual_date && l.date) fields.actual_date = l.date;
    void data.run(editOps([row], fields), "Accepted the answer.", "sheet");
  };
  const raisedTypical = data.view?.response_typical ? " (typical)" : "";
  const theirRef = !!(d.ref || d.raised_by);
  // What SiteWise drafted is orange with its source until the PM edits it
  // or confirms it; Send counts it (2026-12-06-drafting-with-the-model).
  const drafted = d.drafted ?? {};
  const confirm = (field: string | true) => save({ confirm_drafted: field === true ? true : [field] }, field === true ? "Confirmed what SiteWise drafted." : "Confirmed.");
  const note = (field: string) => drafted[field] ? <DraftedNote source={drafted[field]} onConfirm={() => void confirm(field)} /> : null;
  const [checking, setChecking] = useState(false);
  useEffect(() => setChecking(false), [row.id]);
  const draftPrompt = (said: string) => `Draft ${number} (an RFI${recipients.length ? ` to ${recipients.join(", ")}` : ""}${docs.length ? `, with ${plural(docs.length, "document")} attached` : ""})${said ? `: ${said}` : ", from the project's records."}`;

  // History folds away unless a line in it waits for the PM (a reply to use,
  // a possible answer).
  const actionable = lines.some(l => (l.kind === "reply" && l.tone !== "answer" && !!l.documentId) || l.kind === "reading");

  return <>
    <Head row={row} data={data} crumbs={crumbs} projectId={projectId} />
    {warning && <p className="send-error" role="note">{warning}</p>}
    <Notice data={data} />
    {/* An RFI someone else raised, which has not gone out from here, is one to answer. */}
    {!!d.raised_by && !d.sent_message_id && row.status !== "withdrawn" && row.status !== "closed" && <PrepareResponse projectId={projectId} subject={{ item: row.id }} />}
    <SheetBody side={<Particulars>
      <Particular label="With">{row.with || "—"}{note("owner")}</Particular>
      <Particular label="Raised" field>
        <input type="date" className="input register-date" key={`${row.id}-${row.version}-raised`} defaultValue={d.raised_on ?? ""} disabled={data.busy} aria-label="Raised"
          onBlur={e => { if (e.target.value !== (d.raised_on ?? "")) void save({ raised_on: e.target.value || null }); }} /></Particular>
      <Particular label="Response time">{data.view?.response_days ?? 5} working days{raisedTypical}</Particular>
      <Particular label="Due" band={row.late_days ? "late" : undefined}>{row.target_date ?? "—"}{row.late_days ? ` · ${plural(row.late_days, "day")} late` : ""}{note("target_date")}</Particular>
      {/* The sender's own number matters only on an RFI someone else raised. */}
      {theirRef && <Particular label="Their ref" field>
        <input className="input" key={`${row.id}-${row.version}-ref`} defaultValue={d.ref ?? ""} maxLength={100} disabled={data.busy} aria-label="Their ref"
          onBlur={e => { if (e.target.value !== (d.ref ?? "")) void save({ ref: e.target.value }); }} /></Particular>}
    </Particulars>}>
      <ItemCard title={theirRef ? cardTitle("rfi", false) : row.status === "draft" ? "New RFI" : cardTitle("rfi", true)}
        foot={<>
          {checking && <DraftedSendCheck drafted={drafted} busy={data.busy || sending} act="send"
            onConfirm={() => void confirm(true).then(ok => { setChecking(false); if (ok) void send(); })} onCancel={() => setChecking(false)} />}
          <PrimaryButton disabled={!!why || sending || data.busy} busy={sending} title={why || what} aria-describedby="rfi-send-what"
            onClick={() => { if (Object.keys(drafted).length) setChecking(true); else void send(); }}>{sending ? "Sending…" : "Send"}</PrimaryButton>
          <p id="rfi-send-what" className="register-send-what compose-note" role={sendNote?.error ? "alert" : "status"} data-tone={sendNote?.error || sendOff ? "alert" : undefined}>
            {sendNote?.error ?? sendNote?.done ?? (why || what)}</p>
        </>}>
        <DraftedStrip drafted={drafted} busy={data.busy} onConfirmAll={() => void confirm(true)} />
        <CardLine label="To"><input className="field-plain" list="rfi-firms" value={to} placeholder="name@example.com, or a firm" onChange={e => setTo(e.target.value)} onBlur={() => saveIfChanged("to")} aria-label="To" /></CardLine>
        <CardLine label="Cc"><input className="field-plain" list="rfi-firms" value={cc} placeholder="You are copied in" onChange={e => setCc(e.target.value)} onBlur={() => saveIfChanged("cc")} aria-label="Cc" /></CardLine>
        <CardLine label="Subject" drafted={!!drafted.subject}><input className="field-plain" maxLength={300} value={subject} placeholder={defaultSubject} onChange={e => setSubject(e.target.value)} onBlur={() => saveIfChanged("subject")} aria-label="Subject" />{note("subject")}</CardLine>
        <FirmAddresses id="rfi-firms" />
        <textarea className="compose-body field-plain" aria-label="Question" placeholder="The question" value={question} maxLength={8000} rows={5} onChange={e => setQuestion(e.target.value)} onBlur={() => saveIfChanged("question")}
          data-drafted={drafted.question ? "" : undefined} />
        {drafted.question && <p className="compose-pad compose-drafted">{note("question")}</p>}
        {!d.sent_message_id && <DescribeBar prompt={draftPrompt} disabled={data.busy} placeholder="Describe what you need to know, and from whom" label={`Describe what ${number} should ask`} />}
        {/* An RFI's documents are its transmittal, chosen as an RFP's are: select
            in the repository, then Update Transmittal (owner, 20 November 2026). */}
        <div className="compose-attach register-transmittal">
          <RfpTransmittal busy={data.busy} selection={transmittal} onWrite={async (_key, ids) => { await save({ source_refs: (ids as string[]).map(x => ({ document_id: x })) }, "Updated the transmittal."); }}
            block={{ id: "rfi:transmittal", label: "Transmittal", text: "", provisional: false, edited: false, conflict: false, source_missing: false, citation_ids: [],
              table: { columns: ["Doc number", "Title", "Rev", "Date", "Discipline"], rows: row.transmittal ?? [] },
              basis: { document_ids: docs } }} />
        </div>
      </ItemCard>
      <Addressed key={`a-${(row.addressees ?? []).map(x => x.role + x.email).join("|")}`} row={row} data={data} />
      <Responses row={row} data={data} onOpenDocument={onOpenDocument} fill={fill} />
      <HistoryFold title="Mail and history" count={lines.length} actionable={actionable}>
        <Timeline lines={lines} render={l => <>
          {l.kind === "sent" && l.message && <button type="button" className="cell-link" onClick={() => onOpenMessage(l.message!.id)}>Open what was sent</button>}
          {l.kind === "reply" && l.message && <>
            <button type="button" className="cell-link" onClick={() => onOpenMessage(l.message!.id)}>Open the reply</button>
            {l.tone !== "answer" && l.documentId && <button type="button" className="btn btn-small" disabled={data.busy} onClick={() => useReply(l)}>Use as the answer</button>}
          </>}
          {l.kind === "answer" && l.documentId && <button type="button" className="cell-link" onClick={() => onOpenDocument(l.documentId!)}>Open</button>}
          {l.kind === "reading" && l.readingId && <>
            <button type="button" className="cell-link" onClick={() => l.documentId && onOpenDocument(l.documentId)}>Open</button>
            <button type="button" className="btn btn-small" disabled={data.busy} onClick={() => accept(l.readingId!)}>Accept</button>
            <button type="button" className="cell-link" disabled={data.busy} onClick={() => dismiss(l.readingId!)}>Dismiss</button>
          </>}
          {l.kind === "typed" && <TypedAnswer text={d.answer ?? ""} busy={data.busy} onSave={text => void save({ answer: text }, "Saved the answer.")} />}
        </>} />
        {!(d.answer ?? "").trim() && <AddAnswer busy={data.busy} onSave={text => void save({ answer: text }, "Saved the answer.")} />}
      </HistoryFold>
    </SheetBody>
  </>;
}

// Timeline draws history lines: the date in a fixed column, a mark on a
// thin line, and the words with their actions.
function Timeline({ lines, render }: { lines: HistoryLine[]; render: (l: HistoryLine) => ReactNode }) {
  return <ol className="register-timeline" aria-label="History">
    {lines.map(l => <li key={l.key} data-tone={l.tone} data-kind={l.kind}>
      <span className="register-when">{l.date || "—"}</span>
      <span className="register-mark" aria-hidden="true" />
      <div className="register-what">
        <p className="register-line">{l.text}{l.detail ? <span className="register-muted"> · {l.detail}</span> : null}</p>
        {l.quote && <blockquote className="register-quote">{l.quote}</blockquote>}
        <div className="register-line-actions">{render(l)}</div>
      </div>
    </li>)}
  </ol>;
}

function TypedAnswer({ text, busy, onSave }: { text: string; busy: boolean; onSave: (text: string) => void }) {
  const [editing, setEditing] = useState(false);
  if (!editing) return <><blockquote className="register-quote register-typed">{text}</blockquote>
    <button type="button" className="cell-link" disabled={busy} onClick={() => setEditing(true)}>Edit</button></>;
  return <AnswerForm initial={text} busy={busy} onCancel={() => setEditing(false)} onSave={t => { setEditing(false); onSave(t); }} />;
}

function AddAnswer({ busy, onSave }: { busy: boolean; onSave: (text: string) => void }) {
  const [open, setOpen] = useState(false);
  if (!open) return <p className="register-add-answer"><button type="button" className="cell-link" disabled={busy} onClick={() => setOpen(true)}>Add an answer</button></p>;
  return <AnswerForm initial="" busy={busy} onCancel={() => setOpen(false)} onSave={t => { setOpen(false); onSave(t); }} />;
}

function AnswerForm({ initial, busy, onSave, onCancel }: { initial: string; busy: boolean; onSave: (text: string) => void; onCancel: () => void }) {
  const [text, setText] = useState(initial);
  return <form className="register-answer-form" onSubmit={e => { e.preventDefault(); onSave(text); }}>
    <label className="register-field">Answer<textarea aria-label="Answer" value={text} maxLength={8000} rows={3} autoFocus onChange={e => setText(e.target.value)} /></label>
    <p><button className="btn btn-small" disabled={busy || text === initial}>Save</button> <button type="button" className="cell-link" onClick={onCancel}>Cancel</button></p>
  </form>;
}

// OtherSheet is a notice, a consent condition or one of the older kinds:
// today's detail, in the sheet, with its history.
function OtherSheet({ row, crumbs, data, projectId, documents, onOpenDocument, onOpenMessage, fill }: Props & { row: DeliveryRecord; crumbs: ReactNode }) {
  const query = row.kind === "tender_query";
  // A tender query is withdrawn or reopened here; it is answered by its
  // addendum, or privately on its sheet.
  const queryItems: MenuItem[] = !query || (row.details as { answered_in?: string }).answered_in ? []
    : row.status === "open" ? [{ label: "Withdraw", icon: null, disabled: data.busy, onSelect: () => void data.run(editOps([row], { status: "withdrawn" }), "Withdrawn.", "sheet") }]
      : [{ label: "Reopen", icon: null, disabled: data.busy, onSelect: () => void data.run(editOps([row], { status: "open" }), "Reopened.", "sheet") }];
  const extra: MenuItem[] = query ? queryItems : row.kind !== "rfi" && row.kind !== "notice" && row.kind !== "condition" && !RECEIVED.has(row.kind)
    ? (STATUSES[row.kind] ?? []).filter(s => s !== row.status).map(s => ({ label: `Set ${s.replaceAll("_", " ")}`, icon: null, disabled: data.busy, onSelect: () => void data.run(editOps([row], { status: s }), "Saved.", "sheet") }))
    : row.kind === "condition" ? [{ label: "Not applicable", icon: null, disabled: data.busy, onSelect: () => void data.run(editOps([row], { status: "not_applicable" }), "Marked not applicable.", "sheet") }] : [];
  const notice = row.details as { notice?: string; received_on?: string | null; message_id?: string; direction?: string };
  const historyLines = rowHistory(row);
  const history = <HistoryFold count={historyLines.length}><Timeline lines={historyLines} render={() => null} /></HistoryFold>;
  const sources = row.provenance.sources ?? [];
  return <>
    <Head row={row} data={data} crumbs={crumbs} extra={extra} projectId={projectId} />
    <Notice data={data} />
    {RECEIVED.has(row.kind) && notice.direction !== "out" && row.status !== "withdrawn" && row.status !== "closed" && <PrepareResponse projectId={projectId} subject={{ item: row.id }} />}
    {RECEIVED.has(row.kind) ? <ClaimDetail row={row} data={data} projectId={projectId} onOpenMessage={onOpenMessage} onOpenDocument={onOpenDocument} fill={fill} history={history} />
      : query ? <QueryDetail row={row} data={data} history={history} />
      : row.kind === "condition"
      ? <ConditionDetail row={row} busy={data.busy} documents={documents} onOpenDocument={onOpenDocument} history={history}
        onLink={doc => void data.run(editOps([row], { link_evidence: doc }), "Linked the evidence.", "sheet")}
        onAccept={id => void data.run(editOps([row], { accept_reading: id }), "Linked the evidence.", "sheet")}
        onDismiss={id => void data.run([{ op: "delivery.edit", fields: { item: row.id, dismiss_readings: [id] } }], "Dismissed.", "sheet")}
        onSatisfied={() => void data.run(editOps([row], { status: "satisfied" }), "Marked satisfied.", "sheet")}
        onAddToRFP={() => void data.addToRFP(row)} />
      : <SheetBody side={<Particulars>
          <Particular label="With">{row.with || "—"}</Particular>
          <Particular label="Due" band={row.late_days ? "late" : undefined}>{row.target_date ?? "—"}{row.late_days ? ` · ${plural(row.late_days, "day")} late` : ""}</Particular>
          {notice.received_on && <Particular label="Received">{notice.received_on}</Particular>}
        </Particulars>}>
        <ItemCard title={cardTitle(row.kind, notice.direction === "out")}
          foot={notice.message_id || sources.length > 0 ? <>
            {notice.message_id && <button type="button" className="btn btn-small" onClick={() => onOpenMessage(notice.message_id!)}>Open the message</button>}
            {sources.map((src, i) => <button key={i} type="button" className="cell-link" onClick={() => src.document_id && onOpenDocument(src.document_id)}>{src.filename || "Document"}{src.page ? ` p. ${src.page}` : ""}</button>)}
          </> : undefined}>
          <CardLine label="Subject" value><span>{row.title}</span></CardLine>
          {row.kind === "notice"
            ? <p className="compose-text">{notice.notice || "No words were recorded for this notice."}</p>
            : <p className="compose-text register-muted">Recorded on the register.</p>}
        </ItemCard>
        {history}
      </SheetBody>}
  </>;
}

// ConditionDetail is what is particular to a consent condition: the
// council's words, the page it is on, how each value was decided, its
// evidence and what can be done next.
function ConditionDetail({ row, busy, documents, history, onOpenDocument, onLink, onAccept, onDismiss, onSatisfied, onAddToRFP }: {
  row: DeliveryRecord; busy: boolean; documents: { id: string; title: string }[]; history: ReactNode; onOpenDocument: (id: string) => void;
  onLink: (doc: string) => void; onAccept: (reading: string) => void; onDismiss: (reading: string) => void; onSatisfied: () => void; onAddToRFP: () => void;
}) {
  const d = cond(row);
  const [link, setLink] = useState("");
  const fields = row.provenance.reading?.fields ?? {};
  const how = (field: string, label: string) => {
    const f = fields[field];
    const who = row.review_status !== "proposed" ? "you" : !f ? "not read" : f.band === "rule" ? "the notice's heading" : f.band === "amber" ? "SiteWise read it" : "not decided";
    return <span className="register-chip" data-band={f?.band === "amber" ? "amber" : undefined}>{label}: {who}</span>;
  };
  const title = (id: string) => documents.find(x => x.id === id)?.title ?? "Document deleted";
  const evidence = d.evidence ?? [];
  return <SheetBody side={<Particulars>
    <Particular label="Gate">{GATE_WORDS[d.stage ?? ""] ?? "Gate not known"}</Particular>
    <Particular label="With">{row.with || "—"}</Particular>
    {d.stage_heading && <Particular label="Heading">{d.stage_heading}</Particular>}
    {d.consent_ref && <Particular label="Consent">{d.consent_ref}</Particular>}
    <Particular label="Evidence">{evidence.length ? plural(evidence.length, "document") : "None linked"}</Particular>
  </Particulars>}>
    <ItemCard title="Consent condition"
      foot={<>
        {row.status !== "satisfied" && <button type="button" className="btn btn-small" disabled={busy} onClick={onSatisfied}>Satisfied</button>}
        <button type="button" className="cell-link" disabled={busy || !row.package_id || !!d.rfp} title={!row.package_id ? "Give it to a package first" : d.rfp ? "Already on the RFP" : undefined} onClick={onAddToRFP}>{d.rfp ? "On the RFP" : "Add to RFP"}</button>
        <span className="compose-note">Evidence never satisfies a condition; only your click does.</span>
      </>}>
      {row.provenance.flag && <p className="register-flag compose-pad" data-band="amber">{row.provenance.flag}</p>}
      <p className="register-council compose-text">{d.text || "No words were read for this condition."}</p>
      {d.source && <p className="compose-pad"><button type="button" className="cell-link" onClick={() => onOpenDocument(d.source!.document_id)}>Open page {d.source.page}</button>{d.consent_ref ? ` · ${d.consent_ref}` : ""}</p>}
      {row.review_status === "proposed" && <p className="register-chips compose-pad">To check: {how("timing", "Gate")} {how("party", "Who acts")} {how("system", "System")} {how("evidence", "Evidence needed")}</p>}
      <div className="compose-attach">
        {evidence.length > 0 && <p>Evidence: {evidence.map(e => <button key={e.document_id} type="button" className="cell-link" onClick={() => onOpenDocument(e.document_id)}>{title(e.document_id)}</button>)}</p>}
        {(row.readings ?? []).map(rd => <div key={rd.id} className="register-reading" data-band="amber">
          <span>Possible evidence: {rd.document}{rd.basis ? ` (${rd.basis})` : ""}</span>
          <button type="button" className="cell-link" onClick={() => onOpenDocument(rd.document_id)}>Open</button>
          <button type="button" className="btn btn-small" disabled={busy} onClick={() => onAccept(rd.id)}>Link</button>
          <button type="button" className="cell-link" disabled={busy} onClick={() => onDismiss(rd.id)}>Dismiss</button>
        </div>)}
        <div className="register-pair">
          <label className="register-field">Link evidence<select value={link} disabled={busy} onChange={e => setLink(e.target.value)} aria-label="Evidence document">
            <option value="">Choose a filed document…</option>{documents.map(x => <option key={x.id} value={x.id}>{x.title}</option>)}</select></label>
          <button type="button" className="btn btn-small" disabled={busy || !link} onClick={() => { onLink(link); setLink(""); }}>Link</button>
        </div>
      </div>
    </ItemCard>
    {history}
  </SheetBody>;
}
