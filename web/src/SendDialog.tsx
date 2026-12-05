import { useEffect, useRef, useState } from "react";
import { ApiError, request } from "./api";
import { askChat, useChatOn } from "./chatBrief";
import { registerDialog } from "./chatView";
import { ConfirmDialog } from "./ConfirmDialog";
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
  /** The PM's unsent comments go, drawn on copies: "marked" sends the
   * commented sheets only, "pack" every document whole. */
  comments?: string;
  /** "yes": a letter in the Register tracks the reply. */
  track?: string;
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

export function SendDialog({ projectId, projectName, fields, update, documentOf, onSent, onClose }: {
  projectId: string;
  projectName: string;
  fields: SendFields;
  /** The fields of the latest open while the dialog was already open: each
   * one named is filled in, and what the PM typed elsewhere stays. */
  update?: SendFields;
  documentOf: (id: string) => SendDocument | undefined;
  onSent: (m: MailMessage) => void;
  onClose: () => void;
}) {
  const [to, setTo] = useState(fields.to ?? "");
  const [cc, setCc] = useState(fields.cc ?? "");
  const [subject, setSubject] = useState(fields.subject ?? `${projectName} transmittal`);
  const [note, setNote] = useState(fields.note ?? "");
  const [docs, setDocs] = useState<string[]>(split(fields.documents));
  const [withComments, setWithComments] = useState(!!fields.comments);
  const [pack, setPack] = useState(fields.comments === "pack");
  const [track, setTrack] = useState(fields.track === "yes");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [letterError, setLetterError] = useState("");
  const chatOn = useChatOn();
  const [drafting, setDrafting] = useState(false);

  const first = useRef(update);
  useEffect(() => {
    if (!update || update === first.current) return;
    if (update.to !== undefined) setTo(now => filledTo(now, update));
    if (update.cc !== undefined) setCc(update.cc);
    if (update.subject !== undefined) setSubject(update.subject);
    if (update.note !== undefined) setNote(update.note);
    if (update.documents !== undefined) setDocs(split(update.documents));
    if (update.comments !== undefined) { setWithComments(!!update.comments); setPack(update.comments === "pack"); }
    if (update.track !== undefined) setTrack(update.track === "yes");
  }, [update]);

  const clarifying = !!(fields.firm && fields.package);
  const known = docs.map(id => documentOf(id) ?? { id, name: "Document" });
  const total = known.reduce((n, d) => n + (d.size ?? 0), 0);
  const recipients = split(to);
  const tooBig = total > MAX_BYTES;
  // The comments group shows only when a listed document has comments not yet sent.
  const commented = known.filter(d => (d.comments ?? 0) > 0);
  const offersComments = !clarifying && !fields.issue && !fields.claim && (commented.length > 0 || !!fields.comments);
  // Draft asks chat for the cover note from the PM's own comments; chat
  // writes the note alone back in, so the rest stays as the PM left it.
  const draftable = chatOn && offersComments && withComments && !note.trim();
  const draft = () => {
    const names = (commented.length > 0 ? commented : known).map(d => d.name).join(", ");
    setDrafting(true);
    void askChat(`Draft the cover note for my comments on ${names}.`).finally(() => setDrafting(false));
  };
  const send = async () => {
    setBusy(true); setError("");
    try {
      const body: Record<string, unknown> = { to: recipients, cc: clarifying ? [] : split(cc), subject: subject.trim(), note, document_ids: docs };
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
  if (letterError) return <SentNote words={letterError} onClose={onClose} />;
  return (
    <ConfirmDialog tone="plain" title={clarifying ? `Clarification to ${fields.firm_name || "one firm"}` : fields.reply_to ? "Reply" : "Send"}
      message={clarifying
        ? "It goes to this firm alone, about its own tender, and sits on its thread and the Tender sheet. You are copied in. It can't be edited or deleted once sent."
        : "A numbered transmittal sheet goes with the documents. The message is kept in Messages and can't be edited or deleted once sent."}
      confirmLabel="Send" busy={busy} busyLabel="Sending…" confirmDisabled={recipients.length === 0 || tooBig}
      onConfirm={() => void send()} onCancel={onClose}>
      <div className="send-dialog">
        {fields.warning && <p className="send-error" role="note">{fields.warning}</p>}
        <label htmlFor="send-to">To</label>
        {/* A clarification goes to one firm: its address is Go's, not typed. */}
        <input id="send-to" className="input" list="send-firms" value={to} placeholder="name@example.com, another@example.com" readOnly={clarifying} onChange={e => setTo(e.target.value)} />
        {!clarifying && <>
          <label htmlFor="send-cc">Cc</label>
          <input id="send-cc" className="input" list="send-firms" value={cc} placeholder="You are copied in" onChange={e => setCc(e.target.value)} />
        </>}
        <FirmAddresses id="send-firms" />
        <label htmlFor="send-subject">Subject</label>
        <input id="send-subject" className="input" maxLength={300} value={subject} onChange={e => setSubject(e.target.value)} />
        <div className="send-note-head"><label htmlFor="send-note">Note</label>
          {draftable && <button type="button" className="cell-link send-draft" disabled={drafting} onClick={draft}>{drafting ? "Drafting…" : "Draft"}</button>}</div>
        <textarea id="send-note" className="input" rows={4} maxLength={10000} value={note} onChange={e => setNote(e.target.value)} />
        {fields.issue && <p className="send-docs-head">The issued report goes as it was issued.</p>}
        {fields.claim && <p className="send-docs-head">The payment schedule goes as it was issued, as a PDF. The day it is sent is entered as the day served, for you to confirm.</p>}
        {known.length > 0 && <>
          <p className="send-docs-head">{known.length} document{known.length === 1 ? "" : "s"}{total ? ` · ${sizeWords(total)}` : ""}</p>
          <ul className="send-docs">{known.map(d => <li key={d.id}>{d.name}
            {offersComments && withComments && <span className="send-doc-note">{d.comments ? ` · ${d.comments} ${d.comments === 1 ? "comment" : "comments"}` : pack ? "" : " · no comments, not sent"}</span>}
            <button type="button" className="cell-link" aria-label={`Leave out ${d.name}`} onClick={() => setDocs(ds => ds.filter(x => x !== d.id))}>Leave out</button></li>)}</ul>
        </>}
        {offersComments && <fieldset className="send-comments">
          <legend className="sr-only">Comments</legend>
          <label className="send-tick"><input type="checkbox" checked={withComments} onChange={e => setWithComments(e.target.checked)} /> With my comments</label>
          {withComments && <div className="send-choices">
            <label><input type="radio" name="send-comments" checked={!pack} onChange={() => setPack(false)} /> Commented sheets only</label>
            <label><input type="radio" name="send-comments" checked={pack} onChange={() => setPack(true)} /> Entire pack</label>
          </div>}
          {!fields.rfi && <label className="send-tick"><input type="checkbox" checked={track} onChange={e => setTrack(e.target.checked)} /> Track a reply in the Register</label>}
        </fieldset>}
        {tooBig && <p className="send-error" role="alert">These come to {sizeWords(total)}, more than the 10 MB a message can carry. Send fewer at a time.</p>}
        {error && <p className="send-error" role="alert">{error}</p>}
      </div>
    </ConfirmDialog>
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

/** SendHost holds the one Send dialog of a project. Screens and chat open it
 * through the chat view registry under the name "send". Opened again while
 * open, it fills in the fields named and keeps the rest as the PM left them. */
export function SendHost({ projectId, projectName, documentOf, onSent }: {
  projectId: string;
  projectName: string;
  documentOf: (id: string) => SendDocument | undefined;
  onSent: (m: MailMessage) => void;
}) {
  const [open, setOpen] = useState<{ fields: SendFields; update: SendFields } | null>(null);
  useEffect(() => registerDialog("send", {
    open: f => setOpen(now => {
      const named = Object.fromEntries(Object.entries(f as SendFields).filter(([, v]) => v !== undefined)) as SendFields;
      return now ? { fields: { ...now.fields, ...named }, update: named } : { fields: { ...named }, update: named };
    }),
  }), []);
  if (!open) return null;
  return <SendDialog projectId={projectId} projectName={projectName} fields={open.fields} update={open.update} documentOf={documentOf} onSent={onSent} onClose={() => setOpen(null)} />;
}

/** Words for a sent message's state, as the list shows it. */
export function sendState(m: MailMessage) {
  if (m.send_status === "queued") return `${transmittalNumber(m.number)} sending…`;
  if (m.send_status === "failed") return "Not sent";
  return "";
}
