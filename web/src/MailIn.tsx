import { useEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from "react";
import { ApiError, request } from "./api";
import { dialogOf, showingLine, useChatTable } from "./chatView";
import { ConfirmDialog } from "./ConfirmDialog";
import type { DocumentOrigin } from "./DocumentWorkspace";
import { PrepareResponse } from "./PrepareResponse";
import { IconAttach, IconChevronLeft, IconChevronRight, IconConfirmed, IconCopy, IconDownload, IconForward, IconReply, IconRetry, IconSearch } from "./icons";
import { HELD_WORDS, NOTICE_WORDS, readMail, readMessage, transmittalNumber, type MailList, type MailMessage, type MailPart } from "./mailApi";
import { filesOf, forwardFields, fullDate, groupThreads, inFilter, initial, listDate, matches, people, replyFields, senderLabel, threadOf, threadSubject, type MailFilter, type Thread } from "./mailThreads";
import { BackButton, MoreMenu } from "./PageActions";
import { PanelHead, PrimaryButton } from "./PanelHead";
import { packageApi } from "./packageApi";
import { invoiceApi, uploadInvoice, type Contract } from "./invoiceApi";
import { dockReplies, sendState } from "./SendDialog";
import { clickRow, emptySelection, selectAll, type Selection } from "./table/selection";
import { useWorkTabs, WorkPage } from "./WorkTabs";
import "./mail.css";

// Correspondence's Messages, laid out as a mail client
// (docs/design/2026-12-05-messages-as-mail.md): a list of conversations, and
// a reading view a row drills in to. A message is a record: nothing here
// edits or deletes one that is filed or sent, and every word is shown as
// text, never as HTML.

/**
 * A received message's acts. "Add to register" posts a notice row; the
 * other two go through the Cost Plan's own routes, each started only by the
 * PM's click: Read as progress claim sends a filed attachment's bytes to
 * POST /invoices as the picked contract's progress claim (the one claim
 * fan-out already budgeted); Add variation posts the variation with the
 * message's body document linked.
 */
export type ChipAction = "register" | "claim" | "variation";
export function chipAction(pick: string): ChipAction {
  if (pick === "payment_claim") return "claim";
  if (pick === "variation_claim") return "variation";
  return "register";
}
/** Plan 3: read a filed attachment as the contract's progress claim. */
export async function readAsProgressClaim(projectId: string, documentId: string, filename: string, contractPackage: string): Promise<void> {
  const res = await fetch(`/api/documents/${documentId}/file`, { credentials: "same-origin" });
  if (!res.ok) throw new ApiError(res.status, "The attachment could not be read. Open it and try again.");
  const file = new File([await res.blob()], filename);
  await uploadInvoice(projectId, file, () => undefined, contractPackage).done;
}
/** Plan 3: add a variation on a contract line with the message's body linked. */
export async function addVariation(projectId: string, m: MailMessage, contractPackage: string, line: string): Promise<void> {
  const body = m.parts.find(p => p.n === 0)?.document_id;
  await request("POST", `/projects/${projectId}/variations`, { package: contractPackage, line, title: m.subject || "Variation", link_documents: body ? [body] : [] });
}
export const CHIP_ACTIONS: Record<ChipAction, boolean> = { register: true, claim: true, variation: true };

const CHIP_LABEL: Record<ChipAction, string> = { register: "Add to register", claim: "Read as progress claim", variation: "Add variation" };

/** Correspondence's heading, with this view's three dots and primary action. */
export type MailHead = (more?: ReactNode, action?: ReactNode) => ReactNode;

interface Props {
  projectId: string;
  /** Moves when a mail event arrives. */
  tick: number;
  /** Correspondence's heading (its Register | Messages tabs); the reading view wears its own. */
  head: MailHead;
  /** Opens a filed document in the viewer, with the way back; false when it is not filed yet. */
  onOpenDocument: (id: string, from?: DocumentOrigin) => boolean;
  /** Whether the project has mail, so the panel's switch offers Messages. */
  onMail: (state: MailState) => void;
}

/** The project has mail when intake is on (an address) or any message exists. */
export interface MailState { available: boolean; held: number }

export function MailRepository({ projectId, tick, head, onOpenDocument, onMail }: Props) {
  const [list, setList] = useState<MailList | null>(null);
  const [copied, setCopied] = useState(false);
  const [rotate, setRotate] = useState(false);
  const [notice, setNotice] = useState("");
  const load = () => readMail(projectId).then(setList).catch(() => undefined);
  useEffect(() => { void load(); }, [projectId, tick]);
  const hasMessages = (list?.messages.length ?? 0) > 0;
  const available = !!list?.address || hasMessages, held = list?.held ?? 0;
  // A conversation's tab restored after its mail is gone closes.
  const work = useWorkTabs();
  const shownThread = work.active?.kind === "mail" ? work.active.id : "";
  useEffect(() => { if (list && !hasMessages && shownThread) work.close(`mail:${shownThread}`); }, [list, hasMessages, shownThread, work]);
  useEffect(() => onMail({ available, held }), [available, held, onMail]);
  const copy = async () => {
    try { await navigator.clipboard.writeText(list?.address ?? ""); setCopied(true); setTimeout(() => setCopied(false), 1500); } catch { setCopied(false); }
  };
  const doRotate = async () => {
    try { await request("POST", `/projects/${projectId}/mail/address`); setRotate(false); setNotice("The project has a new address."); await load(); }
    catch (e) { setNotice(e instanceof ApiError ? e.message : "The address could not be changed."); setRotate(false); }
  };
  const newMessage = () => dialogOf("send")?.open({});
  // The list's heading: New message as the one primary action, the address's acts in the three dots.
  const listHead = head(
    list?.address ? <MoreMenu label="Messages actions" items={[
      { label: copied ? "Copied" : "Copy the project's address", icon: <IconCopy />, onSelect: () => void copy() },
      { label: "New address…", icon: null, onSelect: () => setRotate(true) },
    ]} /> : undefined,
    <PrimaryButton onClick={newMessage} aria-label="New message" title="New message">+ New</PrimaryButton>,
  );
  const address = list?.address ? <p className="mail-address">
    Email documents to <code>{list.address}</code>
    <button type="button" className="mail-icon-button mail-copy" aria-label={copied ? "Copied" : "Copy the address"} title={copied ? "Copied" : "Copy the address"} onClick={() => void copy()}>
      {copied ? <IconConfirmed /> : <IconCopy />}
    </button>
    <span className="sr-only" role="status">{copied ? "Copied" : ""}</span>
  </p> : null;
  return (
    <div className="mail-repository">
      {notice && <p className="reg-notice" role="status">{notice}</p>}
      {hasMessages
        ? <Messages projectId={projectId} list={list!} reload={load} onOpenDocument={onOpenDocument} head={listHead} address={address} />
        : <>{listHead}{address}<p className="reg-empty">{list?.address ? "No messages yet. Mail sent to the address above is filed here." : "No messages yet. What you send from SiteWise is kept here."}</p></>}
      {rotate && <ConfirmDialog title="Give the project a new address" message="Replies to messages sent from the old address will not arrive. Mail to the old address stops at once." confirmLabel="New address" busy={false} onConfirm={() => void doRotate()} onCancel={() => setRotate(false)} />}
    </div>
  );
}

const FILTERS: { id: MailFilter; label: string }[] = [{ id: "all", label: "All" }, { id: "in", label: "Received" }, { id: "out", label: "Sent" }, { id: "held", label: "Held" }];

function Messages({ projectId, list, reload, onOpenDocument, head, address }: {
  projectId: string; list: MailList; reload: () => Promise<void>; onOpenDocument: (id: string, from?: DocumentOrigin) => boolean; head: ReactNode; address: ReactNode;
}) {
  // A conversation opens as a work tab (docs/plans/2026-12-06-workbench-tabs.md)
  // and is drawn from here, over the hidden list; the message chat or a link
  // asked for is kept per conversation.
  const work = useWorkTabs();
  const [focusOf, setFocusOf] = useState<Record<string, string>>({});
  const [filter, setFilter] = useState<MailFilter>("all");
  const [query, setQuery] = useState("");
  // Selection holds conversations; chat is told the messages they hold.
  const [selection, setSelection] = useState<Selection>(emptySelection);
  const [only, setOnly] = useState<{ ids: Set<string>; shown?: string } | null>(null);
  const [packages, setPackages] = useState<{ id: string; title: string }[]>([]);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [discard, setDiscard] = useState<MailMessage | null>(null);
  const [pick, setPick] = useState<{ m: MailMessage; action: "claim" | "variation" } | null>(null);
  useEffect(() => {
    packageApi.list(projectId).then(o => setPackages(o.items.filter(p => !p.retired_at).map(p => ({ id: p.id, title: p.title })))).catch(() => setPackages([]));
  }, [projectId]);
  const threads = useMemo(() => groupThreads(list.messages), [list]);
  const heldCount = useMemo(() => threads.filter(t => inFilter(t, "held")).length, [threads]);
  // A filter chosen while nothing is held any more falls back to All.
  const shownFilter: MailFilter = filter === "held" && heldCount === 0 ? "all" : filter;
  const rows = useMemo(() => threads.filter(t => only ? t.messages.some(m => only.ids.has(m.id)) : inFilter(t, shownFilter) && matches(t, query)), [threads, only, shownFilter, query]);
  const rowIds = rows.map(t => t.id);
  const selectedMessages = threads.filter(t => selection.ids.includes(t.id)).flatMap(t => t.messages.map(m => m.id));
  const shownId = work.active?.kind === "mail" ? work.active.id : "";
  const openThread = shownId ? threads.find(t => t.id === shownId) : undefined;
  const words = (t: Thread) => `Mail · ${threadSubject(t)}`;
  const setOpen = (open: { thread: string; message?: string }) => {
    const t = threads.find(x => x.id === open.thread);
    setFocusOf(f => { const next = { ...f }; if (open.message) next[open.thread] = open.message; else delete next[open.thread]; return next; });
    work.open({ kind: "mail", id: open.thread, label: t ? words(t) : "Mail" });
  };
  // Its tab closes when the conversation is gone; it takes the subject once known.
  useEffect(() => {
    if (!shownId) return;
    const t = threads.find(x => x.id === shownId);
    if (t) work.relabel(`mail:${shownId}`, words(t)); else work.close(`mail:${shownId}`);
  }, [shownId, threads, work]);
  useChatTable("messages", "correspondence", {
    select: ids => { setSelection(selectAll(threads.filter(t => t.messages.some(m => ids.includes(m.id))).map(t => t.id))); },
    only: (ids, shown) => { setOnly({ ids: new Set(ids), shown }); },
    clear: () => { setOnly(null); setSelection(emptySelection); },
    open: id => { const t = threadOf(threads, id); if (t) setOpen({ thread: t.id, message: id }); },
  }, selectedMessages, true);

  const act = async (fn: () => Promise<unknown>, done: string) => {
    setBusy(true); setNotice("");
    try { await fn(); setNotice(done); await reload(); }
    catch (e) { setNotice(e instanceof ApiError ? e.message : "That could not be done. Try again."); }
    finally { setBusy(false); }
  };
  const patch = (m: MailMessage, body: Record<string, unknown>) => request("PATCH", `/projects/${projectId}/mail/${m.id}`, { version: m.version, ...body });
  // A delay pick covers a notice of delay and an EOT claim alike (Jev's one
  // eot_delay option), so the PM says which: each is its own numbered kind.
  // Every other pick is a notice row.
  const addToRegister = (m: MailMessage, kind: "notice" | "eot_claim" | "delay_notice" = m.notice === "eot_delay" ? "eot_claim" : "notice") => act(() => request("POST", `/projects/${projectId}/delivery`,
    kind === "notice" ? {
      kind, title: m.subject || "Notice", status: "open",
      details: { message_id: m.id, notice: NOTICE_WORDS[m.notice ?? ""] ?? "", received_on: m.received_at.slice(0, 10) },
    } : {
      kind, title: m.subject || (kind === "eot_claim" ? "EOT claim" : "Notice of delay"), status: "open",
      details: { message_id: m.id, received_on: m.received_at.slice(0, 10), raised_by: (m.sender_name || m.with).slice(0, 200) },
    }), kind === "eot_claim" ? "Recorded the EOT claim." : kind === "delay_notice" ? "Recorded the notice of delay." : "Added to the register.");
  const runChip = (m: MailMessage, a: ChipAction = chipAction(m.notice ?? "")) => {
    if (a === "register") return addToRegister(m);
    setPick({ m, action: a });
  };
  const acts: MessageActs = {
    busy, packages, onOpenDocument,
    toList: () => { if (openThread) work.close(`mail:${openThread.id}`, "messages"); setNotice(""); },
    package: (m, id) => void act(() => patch(m, { package_id: id }), "Saved."),
    accept: m => void act(() => request("POST", `/projects/${projectId}/mail/${m.id}/accept`), "Accepted. Its files are filing."),
    discard: m => setDiscard(m),
    retry: m => void act(() => request("POST", `/projects/${projectId}/transmittals`, { retry: m.id }), "Sending again."),
    register: (m, kind) => void addToRegister(m, kind),
    chip: (m, a) => void runChip(m, a),
    dismiss: m => void act(() => patch(m, { pick_state: "dismissed" }), "Dismissed."),
  };
  const dialogs = <>
    {pick && <ContractPicker projectId={projectId} message={pick.m} action={pick.action} onClose={() => setPick(null)}
      onDone={words => { setPick(null); setNotice(words); void reload(); }} />}
    {discard && <ConfirmDialog title="Discard held message" message={`Discard the message from ${discard.sender} and its files? It can't be put back.`} confirmLabel="Discard" busy={busy}
      onConfirm={() => { const m = discard; setDiscard(null); void act(() => request("POST", `/projects/${projectId}/mail/${m.id}/discard`), "Discarded."); }} onCancel={() => setDiscard(null)} />}
  </>;

  let conversation: ReactNode = null;
  if (openThread) {
    // Step through the conversations as the list shows them; one filtered
    // out of the list (chat opened it) steps through them all. A step puts
    // the next one in the same tab.
    const order = rowIds.includes(openThread.id) ? rows : threads;
    const at = order.findIndex(t => t.id === openThread.id);
    const key = `mail:${openThread.id}`;
    conversation = <WorkPage kind="mail" id={openThread.id}><section className="correspondence-messages" aria-label="Conversation">
      <ThreadView projectId={projectId} thread={openThread} focus={focusOf[openThread.id]} acts={acts} notice={notice}
        position={{ at, of: order.length, prev: order[at - 1]?.id, next: order[at + 1]?.id }}
        onStep={id => { const t = threads.find(x => x.id === id); work.replace(key, { kind: "mail", id, label: t ? words(t) : "Mail" }); }}
        onBack={() => { work.close(key, "messages"); setNotice(""); }} />
      {dialogs}
    </section></WorkPage>;
  }
  const choose = (t: Thread, e: { ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }) => {
    const add = e.ctrlKey || e.metaKey || e.shiftKey;
    setSelection(clickRow(selection, t.id, rowIds, { ctrl: e.ctrlKey || e.metaKey, shift: e.shiftKey }));
    // A plain click opens the conversation, as a mail client does; Ctrl and Shift only select.
    if (!add) { setOpen({ thread: t.id }); setNotice(""); }
  };
  return (
    <div className="mail-messages">
      {conversation}
      {head}
      <div className="mail-bar">
        <div className="mail-filters" role="group" aria-label="Show">
          {FILTERS.filter(f => f.id !== "held" || heldCount > 0).map(f => <button key={f.id} type="button" className="mail-filter" aria-pressed={shownFilter === f.id && !only}
            onClick={() => { setOnly(null); setFilter(f.id); }}>{f.label}{f.id === "held" ? ` ${heldCount}` : ""}</button>)}
        </div>
        <label className="mail-search">
          <IconSearch />
          <input type="search" className="field-plain" placeholder="Search messages" aria-label="Search messages" value={query} onChange={e => { setOnly(null); setQuery(e.target.value); }} />
        </label>
        {address}
      </div>
      {notice && <p className="reg-notice" role="status">{notice}</p>}
      {only && <p className="reg-filter">{showingLine("messages", only.ids.size, only.shown)} · <button type="button" className="cell-link" onClick={() => setOnly(null)}>Clear</button></p>}
      <div className="register-scroll">
        <table className="register-table mail-list" aria-label="Messages. Click to open.">
          <colgroup><col className="mail-col-who" /><col /><col className="mail-col-clip" /><col className="mail-col-pkg" /><col className="mail-col-date" /></colgroup>
          <thead><tr><th scope="col">With</th><th scope="col">Subject</th><th scope="col"><span className="sr-only">Files</span></th><th scope="col">Discipline</th><th scope="col" className="mail-date">Date</th></tr></thead>
          <tbody>
            {rows.map(t => <ThreadRow key={t.id} thread={t} selected={selection.ids.includes(t.id)} onClick={e => choose(t, e)}
              onKey={e => { if (e.key === "Enter") { setOpen({ thread: t.id }); setNotice(""); } }} />)}
            {rows.length === 0 && <tr className="register-empty"><td colSpan={5}>{query ? `No conversation holds "${query}".` : "Nothing here."}</td></tr>}
          </tbody>
        </table>
      </div>
      {!openThread && dialogs}
    </div>
  );
}

/** The marks a conversation's row carries, in plain words. A held row says
 * Held; its reason is the mark's hover and is read out, and the reading view
 * shows it in full, so it never crowds the subject off a narrow row. */
function rowMarks(t: Thread): { text: string; tone?: string; more?: string }[] {
  const out: { text: string; tone?: string; more?: string }[] = [];
  const held = t.messages.find(m => m.status === "held");
  if (held) out.push({ text: "Held", tone: "held", more: HELD_WORDS[held.reason] ?? held.reason });
  for (const m of t.messages) {
    const s = sendState(m);
    if (s && !out.some(o => o.text === s)) out.push({ text: s, tone: m.send_status === "failed" ? "alert" : undefined });
  }
  const pick = [...t.messages].reverse().find(m => m.notice && CHIP_ACTIONS[chipAction(m.notice)]);
  if (pick) out.push({ text: `Possible ${NOTICE_WORDS[pick.notice!] ?? "notice"} · to check`, tone: "check" });
  return out;
}

function ThreadRow({ thread: t, selected, onClick, onKey }: {
  thread: Thread; selected: boolean; onClick: (e: MouseEvent) => void; onKey: (e: KeyboardEvent) => void;
}) {
  const m = t.latest;
  const who = people(t);
  const files = t.messages.some(x => filesOf(x).length > 0);
  const pkg = m.package || t.messages.find(x => x.package)?.package || "";
  return <tr className="mail-thread" tabIndex={0} aria-selected={selected || undefined} data-held={t.messages.some(x => x.status === "held") || undefined} onClick={onClick} onKeyDown={onKey}>
    <td className="mail-who" title={who}>
      <span className="mail-who-name">{who}</span>{t.messages.length > 1 && <span className="mail-count">{t.messages.length}</span>}
    </td>
    <td className="mail-subject-cell" title={threadSubject(t)}>
      {rowMarks(t).map(k => <span key={k.text} className="mail-mark" data-tone={k.tone} title={k.more}>{k.text}{k.more && <span className="sr-only"> · {k.more}</span>}</span>)}
      <span className="mail-subject">{threadSubject(t)}</span>
      {m.snippet && <span className="mail-snippet"> – {m.snippet}</span>}
    </td>
    <td className="mail-clip">{files && <span title="Has files" aria-label="Has files"><IconAttach /></span>}</td>
    <td className="mail-pkg" title={pkg}>{pkg}</td>
    <td className="mail-date" title={fullDate(m.received_at)}>{listDate(m.received_at)}</td>
  </tr>;
}

/** What a message's card may do; the list owns the state they change. */
interface MessageActs {
  busy: boolean;
  packages: { id: string; title: string }[];
  onOpenDocument: (id: string, from?: DocumentOrigin) => boolean;
  /** Back past the conversation to the list (the viewer's breadcrumb). */
  toList: () => void;
  package: (m: MailMessage, id: string) => void;
  accept: (m: MailMessage) => void;
  discard: (m: MailMessage) => void;
  retry: (m: MailMessage) => void;
  register: (m: MailMessage, kind?: "notice" | "eot_claim" | "delay_notice") => void;
  chip: (m: MailMessage, a?: ChipAction) => void;
  dismiss: (m: MailMessage) => void;
}

function ThreadView({ projectId, thread, focus, acts, notice, position, onStep, onBack }: {
  projectId: string; thread: Thread; focus?: string; acts: MessageActs; notice: string;
  position: { at: number; of: number; prev?: string; next?: string }; onStep: (id: string) => void; onBack: () => void;
}) {
  const latest = thread.latest;
  // The newest message is open, and the one chat or a link asked for; the rest fold to one line.
  const [unfolded, setUnfolded] = useState<Set<string>>(() => new Set([latest.id, ...(focus ? [focus] : [])]));
  useEffect(() => { setUnfolded(new Set([thread.latest.id, ...(focus ? [focus] : [])])); }, [thread.id, thread.latest.id, focus]);
  useEffect(() => {
    if (!focus) return;
    requestAnimationFrame(() => document.getElementById(`mail-card-${focus}`)?.scrollIntoView({ block: "nearest" }));
  }, [focus]);
  useEffect(() => {
    // Escape goes back to the list, as the register's sheet does; not from the reply being written.
    const key = (e: globalThis.KeyboardEvent) => { if (e.key === "Escape" && !(e.target as HTMLElement).closest("input,textarea,select,[role=menu],[role=dialog],.project-side-panel,.mc")) onBack(); };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [onBack]);
  // Reply and Forward are written under the conversation, as a mail client
  // does: Send docks them in this slot while the conversation is on screen.
  const slot = useRef<HTMLDivElement>(null);
  const ids = thread.messages.map(m => m.id).join(",");
  useEffect(() => slot.current ? dockReplies({ thread: thread.id, messages: ids.split(","), el: slot.current }) : undefined, [thread.id, ids]);
  const toggle = (id: string) => setUnfolded(s => { const n = new Set(s); if (n.has(id)) n.delete(id); else n.add(id); return n; });
  const reply = (m: MailMessage) => dialogOf("send")?.open(replyFields(m));
  const forward = async (m: MailMessage) => {
    const full = m.body !== undefined ? m : await readMessage(projectId, m.id).catch(() => m);
    // The original folds under the box; it goes after the PM's words.
    const f = forwardFields(full);
    dialogOf("send")?.open({ ...f, note: "", quote: f.note });
  };
  const pkg = latest.package || thread.messages.find(x => x.package)?.package || "";
  const pickMsg = [...thread.messages].reverse().find(m => m.notice && CHIP_ACTIONS[chipAction(m.notice)]);
  const held = latest.status === "held";
  const subject = threadSubject(thread);
  // One band: the way back, the subject, and on its right the stepper and the
  // three dots. What the conversation is filed as sits under the subject.
  return <section className="mail-reading" aria-label={`Conversation: ${subject}`}>
    <PanelHead className="mail-reading-head"
      crumbs={<BackButton to="Messages" onClick={onBack} title="Back to Messages (Esc)" here={subject} />}
      title={subject}
      more={<>
        {position.of > 1 && <span className="mail-step">
          <button type="button" className="mail-icon-button" aria-label="Newer conversation" title="Newer" disabled={!position.prev} onClick={() => position.prev && onStep(position.prev)}><IconChevronLeft /></button>
          <span>{position.at + 1} of {position.of}</span>
          <button type="button" className="mail-icon-button" aria-label="Older conversation" title="Older" disabled={!position.next} onClick={() => position.next && onStep(position.next)}><IconChevronRight /></button>
        </span>}
        <MoreMenu label="Conversation actions" items={[
          { label: "Reply", icon: <IconReply />, disabled: held, onSelect: () => reply(latest) },
          { label: "Forward", icon: <IconForward />, disabled: held, onSelect: () => void forward(latest) },
        ]} />
      </>}
    />
    {(pkg || pickMsg) && <p className="mail-reading-tags">
      {pkg && <span className="register-chip" title="Discipline">{pkg}</span>}
      {pickMsg && <span className="register-chip" data-band="amber">Possible {NOTICE_WORDS[pickMsg.notice!] ?? "notice"} · to check</span>}
    </p>}
    {notice && <p className="reg-notice" role="status">{notice}</p>}
    <div className="mail-cards">
      {thread.messages.map(m => unfolded.has(m.id)
        ? <MessageCard key={m.id} projectId={projectId} message={m} subject={subject} acts={acts} onFold={m.id === latest.id ? undefined : () => toggle(m.id)} onReply={() => reply(m)} />
        : <FoldedCard key={m.id} message={m} onOpen={() => toggle(m.id)} />)}
    </div>
    {!held && <p className="mail-answer">
      <button type="button" className="btn mail-answer-button" onClick={() => reply(latest)}><IconReply /> Reply</button>
      <button type="button" className="btn mail-answer-button" onClick={() => void forward(latest)}><IconForward /> Forward</button>
    </p>}
    {latest.direction === "in" && latest.status === "filed" && <PrepareResponse projectId={projectId} subject={{ message: latest.id }} />}
    <div ref={slot} className="mail-compose-slot" />
  </section>;
}

function Avatar({ label, out }: { label: string; out: boolean }) {
  return <span className="mail-avatar" data-out={out || undefined} aria-hidden="true">{initial(label)}</span>;
}

function FoldedCard({ message: m, onOpen }: { message: MailMessage; onOpen: () => void }) {
  const who = senderLabel(m);
  return <button type="button" id={`mail-card-${m.id}`} className="mail-card mail-card-folded" onClick={onOpen} aria-label={`Open the message from ${who}, ${fullDate(m.received_at)}`}>
    <Avatar label={who} out={m.direction === "out"} />
    <span className="mail-folded-who">{who}</span>
    <span className="mail-folded-text">{m.snippet || m.subject}</span>
    <span className="mail-folded-date">{listDate(m.received_at)}</span>
  </button>;
}

/** "PDF", "DOCX", "MD": a file's type as its tile shows it. */
function fileType(p: MailPart): string {
  const ext = /\.([a-z0-9]{1,5})$/i.exec(p.filename)?.[1];
  if (ext) return ext.toUpperCase();
  return (p.content_type.split("/")[1] ?? "FILE").toUpperCase().slice(0, 5);
}

function MessageCard({ projectId, message, subject, acts, onFold, onReply }: {
  projectId: string; message: MailMessage; subject: string; acts: MessageActs; onFold?: () => void; onReply: () => void;
}) {
  const [m, setM] = useState<MailMessage>(message);
  // An attachment pressed before its document has filed: said on its tile.
  const [filing, setFiling] = useState<number | null>(null);
  useEffect(() => { setM(message); readMessage(projectId, message.id).then(setM).catch(() => undefined); }, [projectId, message.id, message.version, message.send_status, message.status]);
  // The list's copy carries the latest state; the read adds the body.
  const view: MailMessage = { ...m, ...message, body: m.body, parts: m.parts.length ? m.parts : message.parts };
  const who = senderLabel(view);
  const files = filesOf(view);
  const received = view.direction === "in" && view.status === "filed";
  const action = view.notice ? chipAction(view.notice) : null;
  const raw = (p: MailPart) => `/api/projects/${projectId}/mail/${view.id}/parts/${p.n}`;
  const held = view.status === "held";
  // A filed attachment opens in the document viewer, as one from the
  // documents panel does; its breadcrumb and Esc come back to this message,
  // and its arrows step through this message's attachments.
  const attached = files.flatMap(p => p.document_id ? [p.document_id] : []);
  const open = (p: MailPart) => {
    if (!p.document_id) { window.open(raw(p)); return; }
    const opened = acts.onOpenDocument(p.document_id, { trail: "Messages", here: subject, ids: attached, noun: "attachment", returnTo: `mail-card-${view.id}`, onTrail: acts.toList });
    setFiling(opened ? null : p.n);
  };
  return <article id={`mail-card-${view.id}`} className="mail-card" data-held={view.status === "held" || undefined}>
    <header className="mail-card-head" onClick={onFold} data-folds={onFold ? true : undefined}>
      <Avatar label={who} out={view.direction === "out"} />
      <div className="mail-card-who">
        <p className="mail-from">
          {/* The team's own message: "me", as the list says. Its From is SiteWise's
              sending address, not the PM's, so it is not shown as theirs. */}
          {view.direction === "out" ? <>me</>
            // The address always; a name the sender wrote only beside it, as plain words (review LOW-3).
            : <>{view.sender}{view.sender_name ? <span className="mail-addr"> {view.sender_name}</span> : null}{view.firm ? <span className="mail-addr"> · {view.firm}</span> : null}</>}
        </p>
        <p className="mail-to">to {view.to || "(not shown)"}{view.cc ? ` · cc ${view.cc}` : ""}</p>
      </div>
      <div className="mail-card-when">
        {view.number ? <span className="mail-number">{transmittalNumber(view.number)}</span> : null}
        <span>{fullDate(view.received_at)}</span>
        {view.status === "filed" && <button type="button" className="mail-icon-button mail-reply" aria-label="Reply to this message" title="Reply" onClick={e => { e.stopPropagation(); onReply(); }}><IconReply /></button>}
      </div>
    </header>
    <pre className="mail-text">{view.body ?? view.snippet ?? ""}</pre>
    {files.length > 0 && <ul className="mail-tiles" aria-label="Files">{files.map(p => <li key={p.n}>
      {p.skipped && !p.document_id
        ? <span className="mail-tile" data-off="true"><span className="mail-tile-type">{fileType(p)}</span><span className="mail-tile-name">{p.filename}</span><span className="mail-tile-meta">{p.skipped === "listed" ? "listed, download from link" : "not kept"}</span></span>
        // Held: nothing of it is filed until the PM accepts the message, so
        // it does not open in the viewer; its bytes can still be looked at.
        : held && !p.document_id
        ? <span className="mail-tile" data-off="true">
          <span className="mail-tile-type">{fileType(p)}</span>
          <span className="mail-tile-name" title={p.filename}>{p.filename}</span>
          <span className="mail-tile-meta">Accept the message to open it</span>
          <a className="mail-tile-download" href={raw(p)} download aria-label={`Download ${p.filename}`} title="Download"><IconDownload /></a>
        </span>
        : <button type="button" className="mail-tile" onClick={() => open(p)} title={p.title || p.filename}>
          <span className="mail-tile-type">{fileType(p)}</span>
          <span className="mail-tile-name">{p.title || p.filename}</span>
          <span className="mail-tile-meta" role={filing === p.n ? "status" : undefined}>{filing === p.n ? "Still filing. It opens here once filed."
            : [p.number, p.revision ? `rev ${p.revision}` : "", p.skipped === "listed" ? "listed, download from link" : ""].filter(Boolean).join(" · ")}</span>
        </button>}
    </li>)}</ul>}
    {view.send_status === "failed" && <p className="send-error">Not sent: {view.send_error}{" "}
      <button type="button" className="cell-link" disabled={acts.busy} onClick={() => acts.retry(view)}><IconRetry /> Retry</button></p>}
    {view.status === "held" && <p className="mail-acts">
      <span className="mail-mark" data-tone="held">Held · {HELD_WORDS[view.reason] ?? view.reason}</span>
      <button type="button" className="btn btn-small" disabled={acts.busy || view.reason === "held_full"} onClick={() => acts.accept(view)}>Accept</button>
      <button type="button" className="btn btn-small" disabled={acts.busy} onClick={() => acts.discard(view)}>Discard</button>
    </p>}
    {received && <p className="mail-acts">
      {action && CHIP_ACTIONS[action] && <span className="mail-chip">
        Possible {NOTICE_WORDS[view.notice!] ?? "notice"} · to check{" "}
        <button type="button" className="btn btn-small" disabled={acts.busy} onClick={() => acts.chip(view)}>{view.notice === "eot_delay" ? "Record EOT claim" : CHIP_LABEL[action]}</button>
        {view.notice === "eot_delay" && <button type="button" className="cell-link" disabled={acts.busy} onClick={() => acts.register(view, "delay_notice")}>Notice of delay</button>}
        <button type="button" className="cell-link" disabled={acts.busy} onClick={() => acts.dismiss(view)}>Not one</button>
      </span>}
      <button type="button" className="cell-link" disabled={acts.busy} onClick={() => acts.register(view)}>Add to register</button>
      <button type="button" className="cell-link" disabled={acts.busy || !view.parts.some(p => p.n > 0 && p.document_id)} onClick={() => acts.chip(view, "claim")}>Read as progress claim…</button>
      <button type="button" className="cell-link" disabled={acts.busy} onClick={() => acts.chip(view, "variation")}>Add variation…</button>
    </p>}
    {/* The package, called Discipline as the documents and invoices call it.
        The PM's pick; Go fills it for a tender's own mail. */}
    {view.status === "filed" && <p className="mail-acts mail-discipline">
      <label className="mail-pkg-label" htmlFor={`mail-pkg-${view.id}`}>Discipline</label>
      <select id={`mail-pkg-${view.id}`} className="field-plain mail-pkg-select" aria-label={`Discipline of ${view.subject}`} disabled={acts.busy} value={view.package_id ?? ""}
        onChange={e => acts.package(view, e.target.value)}>
        <option value="">Not set</option>
        {acts.packages.map(p => <option key={p.id} value={p.id}>{p.title}</option>)}
      </select>
    </p>}
  </article>;
}

/** Picks the contract (and the line, or the attachment) for the claim and
 * variation actions. Nothing happens until the PM presses the button. */
function ContractPicker({ projectId, message, action, onClose, onDone }: {
  projectId: string; message: MailMessage; action: "claim" | "variation"; onClose: () => void; onDone: (words: string) => void;
}) {
  const [contracts, setContracts] = useState<Contract[] | null>(null);
  const [m, setM] = useState<MailMessage>(message);
  const [pkg, setPkg] = useState("");
  const [line, setLine] = useState("");
  const [file, setFile] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    invoiceApi.ledger(projectId).then(l => setContracts(l.contracts ?? [])).catch(() => setContracts([]));
    readMessage(projectId, message.id).then(setM).catch(() => undefined);
  }, [projectId, message.id]);
  const files = m.parts.filter(p => p.n > 0 && p.document_id);
  const contract = contracts?.find(c => c.package_id === pkg);
  const ready = !!pkg && (action === "claim" ? !!file : !!line || (contract?.lines.length ?? 0) === 1);
  const go = async () => {
    setBusy(true); setError("");
    try {
      if (action === "claim") {
        const part = files.find(p => p.document_id === file)!;
        await readAsProgressClaim(projectId, file, part.filename, pkg);
        onDone("Reading it as a progress claim.");
      } else {
        await addVariation(projectId, m, pkg, line || contract?.lines[0]?.id || "");
        onDone("Variation added.");
      }
    } catch (e) { setError(e instanceof ApiError ? e.message : "That could not be done."); }
    finally { setBusy(false); }
  };
  return (
    <ConfirmDialog tone="plain" title={action === "claim" ? "Read as progress claim" : "Add variation"}
      message={action === "claim" ? "The attachment is read as this contract's progress claim." : "The variation is added to this contract with the message linked."}
      confirmLabel={action === "claim" ? "Read" : "Add"} busy={busy} busyLabel="Working…" confirmDisabled={!ready} onConfirm={() => void go()} onCancel={onClose}>
      <div className="send-dialog">
        {contracts && contracts.length === 0 && <p className="send-error">There is no live contract to put it on.</p>}
        <label htmlFor="pick-contract">Contract</label>
        <select id="pick-contract" className="select" value={pkg} onChange={e => { setPkg(e.target.value); setLine(""); }}>
          <option value="" disabled>Choose…</option>
          {(contracts ?? []).map(c => <option key={c.package_id} value={c.package_id}>{c.title}{c.firm ? ` · ${c.firm}` : ""}</option>)}
        </select>
        {action === "variation" && contract && contract.lines.length > 1 && <>
          <label htmlFor="pick-line">Contract line</label>
          <select id="pick-line" className="select" value={line} onChange={e => setLine(e.target.value)}>
            <option value="" disabled>Choose…</option>
            {contract.lines.map(l => <option key={l.id} value={l.id}>{l.label}</option>)}
          </select>
        </>}
        {action === "claim" && <>
          <label htmlFor="pick-file">Attachment</label>
          <select id="pick-file" className="select" value={file} onChange={e => setFile(e.target.value)}>
            <option value="" disabled>Choose…</option>
            {files.map(p => <option key={p.n} value={p.document_id}>{p.filename}</option>)}
          </select>
        </>}
        {error && <p className="send-error" role="alert">{error}</p>}
      </div>
    </ConfirmDialog>
  );
}
