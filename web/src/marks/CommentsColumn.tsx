// The comments column: one line per comment with words, a ghost line for a
// general comment, and Send comments… while any comment drawn on the page is
// unsent (a general comment is never sent: it goes in the PM's note). It takes the
// Filing column's slot (docs/plans/2026-12-05-document-comments.md, section 7).
// A sent comment carries a tick to close it, and the revision this one
// supersedes lists its sent comments under one fold (section 11).

import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactElement } from "react";
import { IconBin, IconChevronDown, IconChevronRight, IconConfirmed, IconFlag, IconLock } from "../icons";
import { transmittalNumber } from "../mailApi";
import type { Colour } from "./geometry";
import type { Content } from "./history";
import { contentOf, isDrawn, isSent, listed, type Mark } from "./record";
import type { MarksStore } from "./useMarks";

interface Props {
  id: string;
  store: MarksStore;
  /** More than one page: each line says its page. */
  paged: boolean;
  colour: Colour;
  selected: string | null;
  onGo: (key: string) => void;
  /** New words for a comment: the workspace re-sets its lines on the page. */
  onWords: (mark: Mark, words: string) => void;
  onSend: () => void;
  /** Opens the message a send went on, in Correspondence › Messages. */
  onOpenMessage?: (id: string) => void;
  /** The revision this one supersedes, when it has sent comments: listed
   * under one fold, each with a tick to close it (plan section 11). */
  earlier?: Earlier;
}

/** The earlier revision's sent comments, as the next revision lists them. */
export interface Earlier {
  /** "Rev A", or the earlier document's number. */
  label: string;
  marks: Mark[];
  onClose: (mark: Mark, closed: boolean) => void;
  /** Opens the earlier revision at the comment. */
  onOpen: (mark: Mark) => void;
  onRetry: (mark: Mark) => void;
}

const day = (iso: string) => new Date(iso).toLocaleDateString("en-AU", { day: "numeric", month: "short", year: "numeric" });

export function CommentsColumn({ id, store, paged, colour, selected, onGo, onWords, onSend, onOpenMessage, earlier }: Props) {
  const { unsent, sends } = listed(store.marks);
  const [editing, setEditing] = useState<string | null>(null);
  const empty = unsent.length === 0 && sends.length === 0;

  const row = (m: Mark) => {
    const sent = isSent(m);
    const on = selected === m.key;
    const go = () => { if (on && !sent) setEditing(m.key); else onGo(m.key); };
    return <li key={m.key} className="comment-row" data-selected={on || undefined} data-state={m.state === "saved" ? undefined : m.state} data-report={m.report || undefined} data-sent={sent || undefined} data-closed={m.closedAt ? "" : undefined}>
      {editing === m.key
        ? <div className="comment-line">
          <CommentNo mark={m} />
          {paged && m.page !== null && <span className="comment-page">p. {m.page}</span>}
          <WordsEditor initial={m.body} label={`Comment ${m.number ?? ""}`} onDone={words => { setEditing(null); if (words !== null && words.trim() && words.trim() !== m.body) onWords(m, words.trim()); }} />
        </div>
        : <button type="button" className="comment-line comment-go" aria-current={on || undefined} onClick={go} onDoubleClick={() => { if (!sent) setEditing(m.key); }}>
          <CommentNo mark={m} />
          {paged && m.page !== null && <span className="comment-page">p. {m.page}</span>}
          <span className="comment-words">{m.body}</span>
        </button>}
      {editing !== m.key && <span className="comment-actions">
        <button type="button" className="comment-act comment-flag" aria-label="For the report" title="For the report" aria-pressed={m.report}
          onClick={() => store.update(m.key, { ...contentOf(m), report: !m.report } satisfies Content)}><IconFlag /></button>
        {sent && <CloseTick mark={m} onClose={closed => store.close(m.key, closed)} />}
        {sent ? <span className="comment-act comment-lock" title="Sent: part of the record"><IconLock /><span className="sr-only">Sent</span></span>
          : <button type="button" className="comment-act" aria-label="Delete comment" title="Delete" onClick={() => store.remove(m.key)}><IconBin /></button>}
      </span>}
      {m.state === "failed" && <button type="button" className="comment-retry" onClick={() => store.retry(m.key)}>{m.failedDelete ? "Not removed" : "Not saved"} · Retry</button>}
    </li>;
  };

  // The line chosen on the page is brought into view here.
  const list = useRef<HTMLElement>(null);
  useEffect(() => {
    list.current?.querySelector<HTMLElement>(".comment-row[data-selected]")?.scrollIntoView({ block: "nearest" });
  }, [selected]);

  return <aside ref={list} className="document-comments" id={id} aria-label="Comments">
    <div className="section-band"><h3>Comments</h3></div>
    {store.status === "failed" && <p className="comments-note" role="alert">The comments could not be read. <button type="button" className="cell-link" onClick={store.reload}>Retry</button></p>}
    {empty && store.status !== "failed" && <p className="comments-note">Drag from a spot on the page to where your words should sit.</p>}
    {unsent.length > 0 && <ol className="comments-list">{unsent.map(row)}</ol>}
    <GhostLine onAdd={body => store.create({ kind: "comment", page: null, shape: {}, body, colour, report: false })} />
    {sends.map(s => <SentFold key={s.message} send={s} row={row} selected={selected} onOpenMessage={onOpenMessage} />)}
    {earlier && earlier.marks.length > 0 && <EarlierFold earlier={earlier} />}
    {unsent.some(isDrawn) && <div className="comments-foot"><button type="button" className="btn btn-small" onClick={onSend}>Send comments…</button></div>}
  </aside>;
}

/** One send, folded to its line ("Sent 5 Dec 2026 · TR-014 · 4 comments"):
 * open, its comments locked beneath and a link to the message. A comment
 * chosen on the page opens its send. */
function SentFold({ send, row, selected, onOpenMessage }: {
  send: { at: string; message: string; number?: number; marks: Mark[] };
  row: (m: Mark) => ReactElement;
  selected: string | null;
  onOpenMessage?: (id: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const holdsChosen = selected !== null && send.marks.some(m => m.key === selected);
  useEffect(() => { if (holdsChosen) setOpen(true); }, [holdsChosen]);
  const tr = transmittalNumber(send.number);
  const n = send.marks.length;
  const line = [`Sent ${day(send.at)}`, tr, `${n} ${n === 1 ? "comment" : "comments"}`].filter(Boolean).join(" · ");
  return <section className="comments-sent" aria-label={line}>
    <button type="button" className="comments-sent-line" aria-expanded={open} onClick={() => setOpen(o => !o)}>
      {open ? <IconChevronDown /> : <IconChevronRight />}{line}
    </button>
    {open && <>
      <ol className="comments-list">{send.marks.map(row)}</ol>
      {onOpenMessage && <p className="comments-sent-open"><button type="button" className="cell-link" onClick={() => onOpenMessage(send.message)}>Open {tr || "the message"} in Messages</button></p>}
    </>}
  </section>;
}

/** The tick on a sent comment: closed once a later revision answers it,
 * and the same tick reopens it. */
function CloseTick({ mark, onClose }: { mark: Mark; onClose: (closed: boolean) => void }) {
  const closed = !!mark.closedAt;
  const name = `comment ${mark.number ?? ""}`.trim();
  return <button type="button" className="comment-act comment-close" aria-pressed={closed}
    aria-label={closed ? `Reopen ${name}` : `Close ${name}`} title={closed ? "Closed · Reopen" : "Close"}
    disabled={mark.state === "saving"} onClick={() => onClose(!closed)}><IconConfirmed /></button>;
}

/** The revision this one supersedes: its sent comments under one fold,
 * open while any is still open. A line opens that revision at the comment;
 * nothing is copied onto this page. */
function EarlierFold({ earlier }: { earlier: Earlier }) {
  const open = earlier.marks.filter(m => !m.closedAt).length;
  const [shown, setShown] = useState(open > 0);
  const closed = earlier.marks.length - open;
  const line = [`From ${earlier.label}`, open > 0 && `${open} open`, closed > 0 && `${closed} closed`].filter(Boolean).join(" · ");
  const paged = earlier.marks.some(m => (m.page ?? 1) > 1);
  return <section className="comments-sent comments-earlier" aria-label={`From ${earlier.label}`}>
    <button type="button" className="comments-sent-line" aria-expanded={shown} onClick={() => setShown(s => !s)}>
      {shown ? <IconChevronDown /> : <IconChevronRight />}{line}
    </button>
    {shown && <ol className="comments-list">{earlier.marks.map(m => <li key={m.key} className="comment-row" data-sent="" data-closed={m.closedAt ? "" : undefined} data-state={m.state === "saved" ? undefined : m.state}>
      <button type="button" className="comment-line comment-go" title={`Open ${earlier.label} at this comment`} onClick={() => earlier.onOpen(m)}>
        <CommentNo mark={m} />
        {paged && m.page !== null && <span className="comment-page">p. {m.page}</span>}
        <span className="comment-words">{m.body}</span>
        {m.closedAt && <span className="sr-only"> (closed)</span>}
      </button>
      <span className="comment-actions"><CloseTick mark={m} onClose={c => earlier.onClose(m, c)} /></span>
      {m.state === "failed" && <button type="button" className="comment-retry" onClick={() => earlier.onRetry(m)}>Not saved · Retry</button>}
    </li>)}</ol>}
  </section>;
}

/** The comment's number in its square: filled for one on the page, open for a general one. */
function CommentNo({ mark }: { mark: Mark }) {
  return <span className="comment-no" data-colour={mark.colour} data-general={mark.page === null || undefined} aria-label={mark.number ? `Comment ${mark.number}` : "New comment"}>{mark.number ?? ""}</span>;
}

/** A textarea that grows with its words: Enter keeps them, Shift+Enter
 * breaks the line, Escape leaves them as they were. */
function WordsEditor({ initial, label, onDone }: { initial: string; label: string; onDone: (words: string | null) => void }) {
  const area = useRef<HTMLTextAreaElement>(null);
  const done = useRef(false);
  const finish = (words: string | null) => { if (done.current) return; done.current = true; onDone(words); };
  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
    grow(el);
  }, []);
  return <textarea ref={area} className="comment-edit field-plain" aria-label={label} defaultValue={initial} rows={1}
    onInput={e => grow(e.currentTarget)}
    onKeyDown={(e: KeyboardEvent<HTMLTextAreaElement>) => {
      if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); finish(e.currentTarget.value); }
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); finish(null); }
    }}
    onBlur={e => finish(e.currentTarget.value)} />;
}

function grow(el: HTMLTextAreaElement) {
  el.style.height = "auto";
  el.style.height = `${el.scrollHeight}px`;
}

/** The ghost line at the list's end: a general comment, typed in place. */
function GhostLine({ onAdd }: { onAdd: (body: string) => void }) {
  const area = useRef<HTMLTextAreaElement>(null);
  const add = () => {
    const el = area.current;
    if (!el || !el.value.trim()) return;
    onAdd(el.value.trim());
    el.value = "";
    grow(el);
  };
  return <div className="comment-ghost">
    <span className="comment-no" data-general aria-hidden="true" />
    <textarea ref={area} className="comment-edit field-plain" aria-label="Add a general comment" placeholder="Add a general comment" rows={1}
      onInput={e => grow(e.currentTarget)}
      onKeyDown={e => {
        if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); add(); }
        if (e.key === "Escape" && e.currentTarget.value) { e.preventDefault(); e.stopPropagation(); e.currentTarget.value = ""; grow(e.currentTarget); }
      }} />
  </div>;
}
