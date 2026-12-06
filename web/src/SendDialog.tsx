import { useEffect, useId, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ApiError, request } from "./api";
import { registerDialog } from "./chatView";
import { Pending } from "./Activity";
import { DescribeBar, DraftedNote } from "./DescribeBar";
import { IconBin, IconClose, IconDraft, IconForward, IconReply } from "./icons";
import { transmittalNumber, type MailMessage } from "./mailApi";

// Send… and Reply: the one way mail leaves SiteWise. The PM presses Send; chat only opens this filled in.
// A numbered transmittal sheet goes with the documents.

/** What Send was opened with. Every id was checked by Go when chat sent it. */
export interface SendFields {
  /** Comma-separated document ids. */
  documents?: string;
  to?: string;
  /** "yes": To is SiteWise's suggestion (where the documents came from, a
   * reply's sender), not words the PM gave: it fills an empty To only. */
  to_suggested?: string;
  cc?: string;
  subject?: string;
  note?: string;
  /** The message this replies to. */
  reply_to?: string;
  /** An issued version of the project report, sent as issued. */
  issue?: string;
  /** The register's RFI this message sends. */
  rfi?: string;
  /** A clarification: the package and the one firm it
   * goes to, about its own tender. Go checks both; To is that firm alone. */
  package?: string;
  firm?: string;
  /** The firm's name, for the dialog's words. */
  firm_name?: string;
  /** A progress claim whose issued payment schedule goes, as issued. */
  claim?: string;
  /** Set by Go when chat filled this in after reading outside text. */
  warning?: string;
  /** Set by Go when chat wrote the note: where its facts came from. The
   * note shows as SiteWise's draft, to check, until the PM edits it. */
  drafted?: string;
  /** The PM's unsent comments go, drawn on copies: "marked" sends the
   * commented sheets only, "pack" every document whole. */
  comments?: string;
  /** "yes": a letter in the Register tracks the reply. */
  track?: string;
  /** A forward's quoted message, folded under the box and sent after the
   * PM's words. The screen's own; chat never sends it. */
  quote?: string;
}

/** comments: how many unsent comments the document has. */
export interface SendDocument { id: string; name: string; size?: number; comments?: number }

/** A send's answer: a tracking letter that could not be raised says so. */
type SendReply = MailMessage & { letter?: string; letter_error?: string };

const MAX_BYTES = 10 << 20;

function sizeWords(bytes: number) {
  if (bytes >= 1 << 20) return `${(bytes / (1 << 20)).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(bytes / 1024))} KB`;
}

/** The organisation's firms with an address, offered under To and Cc as
 * "Name <address>" (the RFI sheet uses the same list). */
export function FirmAddresses({ id }: { id: string }) {
  const [firms, setFirms] = useState<{ name: string; email: string }[]>([]);
  useEffect(() => {
    request<{ firms?: { name: string; email: string }[] } | { name: string; email: string }[]>("GET", "/firms")
      .then(body => setFirms((Array.isArray(body) ? body : body.firms ?? []).filter(f => f.email)))
      .catch(() => setFirms([]));
  }, []);
  return <datalist id={id}>{firms.map(f => <option key={f.email} value={`${f.name} <${f.email}>`} />)}</datalist>;
}

export const split = (s?: string) => (s ?? "").split(",").map(x => x.trim()).filter(Boolean);

/** To after a fill while the dialog is open: a To given in the fill (the
 * PM's own words to chat) replaces it; SiteWise's suggestion only fills it
 * while it is empty, so what the PM typed is never overwritten. */
export function filledTo(now: string, fill: SendFields): string {
  if (fill.to === undefined) return now;
  return fill.to_suggested === "yes" && now.trim() ? now : fill.to;
}

/** What the composer says it is, at its head. */
function composeTitle(fields: SendFields): string {
  if (fields.firm && fields.package) return `Clarification to ${fields.firm_name || "one firm"}`;
  if (fields.reply_to) return "Reply";
  if (fields.quote !== undefined) return "Forward";
  return "New message";
}

/**
 * The one composer of a message, laid out as a mail client's (owner,
 * 6 December 2026): To, Cc and Subject as lines, the message as the big
 * box, Send and the bin at the foot. A new message opens it as a window;
 * Reply and Forward open it docked under the conversation (`inline`). Either
 * way the PM's press of Send is the only thing that sends.
 */
export function SendDialog({ projectId, projectName, fields, update, documentOf, onSent, onClose, inline = false, onDraft }: {
  projectId: string;
  projectName: string;
  fields: SendFields;
  /** The fields of the latest open while the dialog was already open: each
   * one named is filled in, and what the PM typed elsewhere stays. */
  update?: SendFields;
  documentOf: (id: string) => SendDocument | undefined;
  onSent: (m: MailMessage) => void;
  onClose: () => void;
  /** Docked under a conversation rather than a window. */
  inline?: boolean;
  /** The composer's words as they stand, so a docked draft survives the
   * conversation being left and opened again. */
  onDraft?: (fields: SendFields) => void;
}) {
  const [to, setTo] = useState(fields.to ?? "");
  const [cc, setCc] = useState(fields.cc ?? "");
  const [subject, setSubject] = useState(fields.subject ?? `${projectName} transmittal`);
  const [note, setNote] = useState(fields.note ?? "");
  // A forward's quoted message folds under the box, as a mail client's does;
  // shown, it joins the words to edit.
  const [quote, setQuote] = useState(fields.quote ?? "");
  const [docs, setDocs] = useState<string[]>(split(fields.documents));
  const [withComments, setWithComments] = useState(!!fields.comments);
  const [pack, setPack] = useState(fields.comments === "pack");
  const [track, setTrack] = useState(fields.track === "yes");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [letterError, setLetterError] = useState("");
  // The note as SiteWise drafted it, until the PM edits it or says it is
  // checked; Send asks once while it stands (2026-12-06-drafting-with-the-model).
  const [noteDrafted, setNoteDrafted] = useState(fields.note && fields.drafted ? fields.drafted : "");
  const [checking, setChecking] = useState(false);
  const frame = useRef<HTMLDialogElement>(null);
  const box = useRef<HTMLElement>(null);
  const body = useRef<HTMLTextAreaElement>(null);
  // A docked reply and the window can be open at once: their fields' ids differ.
  const id = useId();

  const first = useRef(update);
  useEffect(() => {
    if (!update || update === first.current) return;
    if (update.to !== undefined) setTo(now => filledTo(now, update));
    if (update.cc !== undefined) setCc(update.cc);
    if (update.subject !== undefined) setSubject(update.subject);
    if (update.note !== undefined) { setNote(update.note); setNoteDrafted(update.drafted ?? ""); setChecking(false); }
    if (update.documents !== undefined) setDocs(split(update.documents));
    if (update.comments !== undefined) { setWithComments(!!update.comments); setPack(update.comments === "pack"); }
    if (update.track !== undefined) setTrack(update.track === "yes");
  }, [update]);

  // The window is modal; docked, the message box takes the caret.
  useEffect(() => {
    const d = frame.current;
    if (d && !d.open) d.showModal();
    if (inline) { box.current?.scrollIntoView({ block: "nearest" }); body.current?.focus({ preventScroll: true }); }
    return () => d?.close();
  }, [inline]);

  const draftRef = useRef(onDraft);
  draftRef.current = onDraft;
  useEffect(() => {
    draftRef.current?.({ ...fields, to, cc, subject, note, quote: fields.quote !== undefined ? quote : undefined, documents: docs.join(","),
      comments: withComments ? (pack ? "pack" : "marked") : undefined, track: track ? "yes" : undefined });
    // fields is where the draft started; what it holds now is the state above.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [to, cc, subject, note, quote, docs, withComments, pack, track]);

  const clarifying = !!(fields.firm && fields.package);
  const known = docs.map(id => documentOf(id) ?? { id, name: "Document" });
  const total = known.reduce((n, d) => n + (d.size ?? 0), 0);
  const recipients = split(to);
  const tooBig = total > MAX_BYTES;
  // The comments group shows only when a listed document has comments not yet sent.
  const commented = known.filter(d => (d.comments ?? 0) > 0);
  const offersComments = !clarifying && !fields.issue && !fields.claim && (commented.length > 0 || !!fields.comments);
  // The Describe bar asks chat for the words, with what Send already holds,
  // so chat writes the note (and a subject) back in and the rest stays as
  // the PM left it. With comments ticked, the note is the cover note for them.
  const draftPrompt = (said: string) => {
    const names = (commented.length > 0 ? commented : known).map(d => d.name).join(", ");
    const tail = said ? `: ${said}` : ".";
    if (offersComments && withComments) return `Draft the cover note for my comments on ${names}${tail}`;
    const held = [recipients.length ? `to ${recipients.join(", ")}` : "", subject.trim() ? `subject "${subject.trim()}"` : "", known.length ? `with ${names}` : ""].filter(Boolean).join("; ");
    const what = fields.reply_to ? "my reply in Send" : fields.quote !== undefined ? "the note for this forward in Send" : "the message in Send";
    return `Draft ${what}${held ? ` (${held})` : ""}${tail}`;
  };
  const send = async () => {
    // SiteWise's words not yet checked: say so once, and one click sends.
    if (noteDrafted && !checking) { setChecking(true); return; }
    setChecking(false); setNoteDrafted("");
    setBusy(true); setError("");
    try {
      const body: Record<string, unknown> = { to: recipients, cc: clarifying ? [] : split(cc), subject: subject.trim(), note: note + quote, document_ids: docs };
      if (fields.reply_to) body.in_reply_to = fields.reply_to;
      if (fields.issue) body.issue = fields.issue;
      if (fields.rfi) body.rfi = fields.rfi;
      if (fields.firm && fields.package) { body.package_id = fields.package; body.firm_id = fields.firm; }
      if (fields.claim) body.claim = fields.claim;
      if (offersComments && withComments) body.comments = pack ? "pack" : "marked";
      if (offersComments && track && !fields.rfi) body.track = true;
      const m = await request<SendReply>("POST", `/projects/${projectId}/transmittals`, body);
      onSent(m);
      // The message went; a letter that was not raised is said before closing.
      if (m.letter_error) { setLetterError(m.letter_error); return; }
      onClose();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "The message could not be sent.");
    } finally { setBusy(false); }
  };
  const title = composeTitle(fields);
  const hint = clarifying
    ? "It goes to this firm alone, about its own tender, and sits on its thread and the Tender sheet. You are copied in. It can't be edited or deleted once sent."
    : "A numbered transmittal sheet goes with the documents. The message is kept in Messages and can't be edited or deleted once sent.";
  if (letterError) return inline
    ? <section className="mc mc-inline" aria-label={title}><p className="send-error" role="alert">Sent. {letterError}</p>
      <div className="mc-foot"><button type="button" className="btn btn-small" onClick={onClose}>Close</button></div></section>
    : <SentNote words={letterError} onClose={onClose} />;

  const form = <form className="mc-form" aria-describedby={`${id}-hint`} onSubmit={e => { e.preventDefault(); if (recipients.length > 0 && !tooBig && !busy) void send(); }}>
    {fields.warning && <p className="send-error mc-warning" role="note">{fields.warning}</p>}
    <div className="mc-line">
      <label htmlFor={`${id}-to`}>To</label>
      {/* A clarification goes to one firm: its address is Go's, not typed. */}
      <input id={`${id}-to`} className="field-plain" list={`${id}-firms`} value={to} placeholder="name@example.com, another@example.com" readOnly={clarifying} autoComplete="off" onChange={e => setTo(e.target.value)} />
    </div>
    {!clarifying && <div className="mc-line">
      <label htmlFor={`${id}-cc`}>Cc</label>
      <input id={`${id}-cc`} className="field-plain" list={`${id}-firms`} value={cc} placeholder="You are copied in" autoComplete="off" onChange={e => setCc(e.target.value)} />
    </div>}
    <FirmAddresses id={`${id}-firms`} />
    <div className="mc-line">
      <label htmlFor={`${id}-subject`}>Subject</label>
      <input id={`${id}-subject`} className="field-plain" maxLength={300} value={subject} onChange={e => setSubject(e.target.value)} />
    </div>
    <label className="sr-only" htmlFor={`${id}-note`}>Message</label>
    <textarea id={`${id}-note`} ref={body} className="field-plain mc-body" rows={inline ? 7 : 12} maxLength={10000} value={note}
      data-drafted={noteDrafted ? "" : undefined} aria-describedby={noteDrafted ? `${id}-drafted` : undefined}
      placeholder="Write your message, or describe it below and SiteWise drafts it" onChange={e => { setNote(e.target.value); setNoteDrafted(""); setChecking(false); }} />
    {noteDrafted && <p id={`${id}-drafted`} className="mc-drafted">
      <IconDraft /><span>SiteWise's draft. Check every figure and clause before you send.</span>
      <DraftedNote source={noteDrafted === "Drafted by SiteWise" ? "" : noteDrafted} />
      <button type="button" className="cell-link" onClick={() => { setNoteDrafted(""); setChecking(false); }}>It's checked</button></p>}
    {quote && <button type="button" className="mc-quote" title="Show the forwarded message" aria-label="Show the forwarded message"
      onClick={() => { setNote(n => n + quote); setQuote(""); }}>•••</button>}
    {fields.issue && <p className="send-docs-head">The issued report goes as it was issued.</p>}
    {fields.claim && <p className="send-docs-head">The payment schedule goes as it was issued, as a PDF. The day it is sent is entered as the day served, for you to confirm.</p>}
    {known.length > 0 && <>
      <p className="send-docs-head">{known.length} document{known.length === 1 ? "" : "s"}{total ? ` · ${sizeWords(total)}` : ""}</p>
      <ul className="send-docs">{known.map(d => <li key={d.id}>
        <span className="send-doc-name" title={d.name}>{d.name}</span>
        {offersComments && withComments && <span className="send-doc-note">{d.comments ? `${d.comments} ${d.comments === 1 ? "comment" : "comments"}` : pack ? "" : "no comments, not sent"}</span>}
        <button type="button" className="send-doc-out" aria-label={`Leave out ${d.name}`} title="Leave out" onClick={() => setDocs(ds => ds.filter(x => x !== d.id))}><IconClose /></button></li>)}</ul>
    </>}
    {offersComments && <fieldset className="send-comments">
      <legend className="sr-only">Comments</legend>
      <label className="send-tick"><input type="checkbox" checked={withComments} onChange={e => setWithComments(e.target.checked)} /> With my comments</label>
      {withComments && <div className="send-choices">
        <label><input type="radio" name={`${id}-comments`} checked={!pack} onChange={() => setPack(false)} /> Commented sheets only</label>
        <label><input type="radio" name={`${id}-comments`} checked={pack} onChange={() => setPack(true)} /> Entire pack</label>
      </div>}
      {!fields.rfi && <label className="send-tick"><input type="checkbox" checked={track} onChange={e => setTrack(e.target.checked)} /> Track a reply in the Register</label>}
    </fieldset>}
    {tooBig && <p className="send-error" role="alert">These come to {sizeWords(total)}, more than the 10 MB a message can carry. Send fewer at a time.</p>}
    {error && <p className="send-error" role="alert">{error}</p>}
    <DescribeBar prompt={draftPrompt} disabled={busy} placeholder={offersComments && withComments ? "Describe the cover note for your comments" : fields.reply_to ? "Describe your reply" : "Describe your message"} />
    {checking && <p className="drafted-check" role="alert">
      <span><span className="drafted-count">The message is SiteWise's draft</span> and you haven't changed it. Check every figure and clause before it goes.</span>
      <button type="submit" className="btn btn-small btn-primary" disabled={busy}>It's checked: send</button>
      <button type="button" className="cell-link" onClick={() => { setChecking(false); body.current?.focus(); }}>Keep editing</button></p>}
    <div className="mc-foot">
      <button type="submit" className="btn btn-primary mc-send" disabled={busy || recipients.length === 0 || tooBig}>
        {busy ? <Pending delayed>Sending…</Pending> : "Send"}
      </button>
      <p id={`${id}-hint`} className="mc-hint">{hint}</p>
      <button type="button" className="mail-icon-button mc-discard" aria-label="Discard" title="Discard" disabled={busy} onClick={onClose}><IconBin /></button>
    </div>
  </form>;

  if (inline) return <section ref={box} className="mc mc-inline" aria-label={title}>
    <p className="mc-inline-head">{fields.quote !== undefined ? <IconForward /> : <IconReply />}<span>{title}</span></p>
    {form}
  </section>;
  return (
    <dialog ref={frame} className="mc mc-window" aria-labelledby={`${id}-title`}
      onCancel={e => { e.preventDefault(); if (!busy) onClose(); }}>
      <header className="mc-title section-band">
        <h2 id={`${id}-title`}>{title}</h2>
        <button type="button" className="mail-icon-button" aria-label="Close" title="Close (Esc)" disabled={busy} onClick={onClose}><IconClose /></button>
      </header>
      {form}
    </dialog>
  );
}

/** The message went, but something beside it did not: one line and Close. */
function SentNote({ words, onClose }: { words: string; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) d.showModal();
    return () => d?.close();
  }, []);
  return <dialog ref={ref} className="confirm" aria-labelledby="sent-note-title" onCancel={e => { e.preventDefault(); onClose(); }}>
    <h2 id="sent-note-title">Sent</h2>
    <p role="alert">{words}</p>
    <div className="confirm-actions"><button type="button" className="btn btn-small" autoFocus onClick={onClose}>Close</button></div>
  </dialog>;
}

/** An open conversation's slot for a docked reply: the replies to its own
 * messages, and a forward started from it, are written there instead of the
 * window, as a mail client does. */
export interface Dock {
  /** The conversation: a draft docked in it waits there while it is left. */
  thread: string;
  /** Its messages, whose replies dock. */
  messages: string[];
  el: HTMLElement;
}
let dock: Dock | null = null;
const dockWatchers = new Set<() => void>();

/** Registers the open conversation's slot; it returns the undock. */
export function dockReplies(d: Dock): () => void {
  dock = d;
  dockWatchers.forEach(w => w());
  return () => { if (dock === d) { dock = null; dockWatchers.forEach(w => w()); } };
}

/** Whether fields open in the docked slot: it is on screen, and they reply to
 * one of its messages or forward from it (a quote is the screen's alone). */
function docks(fields: SendFields): boolean {
  // The slot itself is hidden while empty; its conversation says whether it is on screen.
  if (!dock || (dock.el.parentElement ?? dock.el).getClientRects().length === 0) return false;
  return (!!fields.reply_to && dock.messages.includes(fields.reply_to)) || fields.quote !== undefined;
}

/** A reply or a forward, docked: the same fields, and its kind. */
const kindOf = (f: SendFields) => f.quote !== undefined ? "forward" : f.reply_to ? `reply:${f.reply_to}` : "new";

/** SendHost holds the one Send window of a project. Screens and chat open it
 * through the chat view registry under the name "send". Opened again while
 * open, it fills in the fields named and keeps the rest as the PM left them.
 * A reply to a message of the conversation on screen docks under it instead. */
export function SendHost({ projectId, projectName, documentOf, onSent }: {
  projectId: string;
  projectName: string;
  documentOf: (id: string) => SendDocument | undefined;
  onSent: (m: MailMessage) => void;
}) {
  const [open, setOpen] = useState<{ fields: SendFields; update: SendFields } | null>(null);
  const [docked, setDocked] = useState<{ thread: string; key: number; fields: SendFields; update: SendFields } | null>(null);
  // The docked words as they stand, so a conversation left and opened again finds them.
  const draft = useRef<SendFields | null>(null);
  const [, setDockTick] = useState(0);
  useEffect(() => {
    const watch = () => setDockTick(n => n + 1);
    dockWatchers.add(watch);
    return () => { dockWatchers.delete(watch); };
  }, []);
  const isOpen = useRef(false);
  isOpen.current = !!open;
  useEffect(() => registerDialog("send", {
    open: f => {
      const named = Object.fromEntries(Object.entries(f as SendFields).filter(([, v]) => v !== undefined)) as SendFields;
      if (!isOpen.current && dock && docks(named)) {
        const thread = dock.thread;
        setDocked(now => {
          // The same kind in the same conversation fills in; another starts afresh.
          if (now && now.thread === thread && kindOf(now.fields) === kindOf(named)) return { ...now, fields: { ...(draft.current ?? now.fields), ...named }, update: named };
          draft.current = null;
          return { thread, key: Date.now(), fields: { ...named }, update: named };
        });
        return;
      }
      setOpen(now => now ? { fields: { ...now.fields, ...named }, update: named } : { fields: { ...named }, update: named });
    },
  }), []);
  const closeDocked = () => { draft.current = null; setDocked(null); };
  const here = docked && dock?.thread === docked.thread ? dock.el : null;
  return <>
    {here && docked && createPortal(<SendDialog key={docked.key} inline projectId={projectId} projectName={projectName} fields={draft.current ?? docked.fields} update={docked.update}
      documentOf={documentOf} onSent={onSent} onClose={closeDocked} onDraft={f => { draft.current = f; }} />, here)}
    {open && <SendDialog projectId={projectId} projectName={projectName} fields={open.fields} update={open.update} documentOf={documentOf} onSent={onSent} onClose={() => setOpen(null)} />}
  </>;
}

/** Words for a sent message's state, as the list shows it. */
export function sendState(m: MailMessage) {
  if (m.send_status === "queued") return `${transmittalNumber(m.number)} sending…`;
  if (m.send_status === "failed") return "Not sent";
  return "";
}
