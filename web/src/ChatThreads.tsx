// The project's chats in the left nav (owner, 5 December 2026), as an
// editor lists its agents: each chat named by its first message, the open
// one marked, + starts a new one. Each chat's three dots rename it or delete
// it. The list and both edits are Go's (/projects/{id}/chat/conversations);
// nothing here calls the model.

import { useEffect, useState } from "react";
import { request } from "./api";
import { ConfirmDialog } from "./ConfirmDialog";
import { IconBin, IconMore, IconOpen, IconRename } from "./icons";
import { RowMenu, type RowMenuAt } from "./table/RowMenu";

export interface ChatThread { id: string; topic: string; turns: number; waiting: number; last_at: string }

const SHOWN = 6;

/** How many days ago the chat was last used, by the calendar: "today", "1d", "12d". */
export function daysAgo(at: string, now = new Date()): string {
  const d = new Date(at);
  if (Number.isNaN(d.getTime())) return "";
  const day = (x: Date) => Date.UTC(x.getFullYear(), x.getMonth(), x.getDate());
  const n = Math.max(0, Math.round((day(now) - day(d)) / 86_400_000));
  return n === 0 ? "today" : `${n}d`;
}

export function ChatThreads({ projectId, active, tick, onPick }: {
  projectId: string;
  /** The conversation open in the chat panel; "" when a new one is being started. */
  active: string;
  /** Moves when a turn finishes, so a new chat or a new card shows. */
  tick: number;
  onPick: (id: string) => void;
}) {
  const [threads, setThreads] = useState<ChatThread[] | null>(null);
  const [all, setAll] = useState(false);
  const [renaming, setRenaming] = useState("");
  const [deleting, setDeleting] = useState<ChatThread | null>(null);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");
  const [menu, setMenu] = useState<(RowMenuAt & { thread: ChatThread }) | null>(null);
  const openMenu = (t: ChatThread, trigger: HTMLElement, x?: number, y?: number) => {
    const r = trigger.getBoundingClientRect();
    setMenu({ thread: t, trigger, x: x ?? r.left, y: y ?? r.bottom + 2 });
  };
  const url = (id: string) => `/projects/${projectId}/chat/conversations/${id}`;
  const rename = async (t: ChatThread, title: string) => {
    setRenaming("");
    const name = title.trim();
    if (name === t.topic) return;
    try {
      await request("PATCH", url(t.id), { title: name });
      const v = await request<{ conversations: ChatThread[] }>("GET", `/projects/${projectId}/chat/conversations`);
      setThreads(v.conversations); setNote("");
    } catch { setNote("The chat could not be renamed. Try again."); }
  };
  const remove = async (t: ChatThread) => {
    setBusy(true);
    try {
      await request("DELETE", url(t.id));
      setThreads(list => (list ?? []).filter(x => x.id !== t.id));
      if (t.id === active) onPick("");
      setDeleting(null); setNote("");
    } catch { setNote("The chat could not be deleted. Try again."); setDeleting(null); }
    finally { setBusy(false); }
  };
  useEffect(() => {
    let live = true;
    request<{ conversations: ChatThread[] }>("GET", `/projects/${projectId}/chat/conversations`)
      .then(v => { if (live) setThreads(v.conversations); }, () => { if (live) setThreads([]); });
    return () => { live = false; };
  }, [projectId, tick]);
  const list = threads ?? [];
  const shown = all ? list : list.slice(0, SHOWN);
  return <section className="nav-chats" aria-label="Chats">
    <div className="nav-chats-head">
      <span>Chats</span>
      <button type="button" className="nav-chats-new" aria-label="New chat" title="New chat" onClick={() => onPick("")}>
        <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><path d="M8 3v10M3 8h10" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" /></svg>
      </button>
    </div>
    {threads && list.length === 0 && <p className="nav-chats-empty">Ask about this project below; each chat is kept here.</p>}
    <ul className="nav-chats-list">
      {shown.map(t => <li key={t.id} className="nav-chat-row" aria-current={t.id === active ? "true" : undefined}
        data-menu={menu?.thread.id === t.id || undefined}
        onContextMenu={e => { e.preventDefault(); openMenu(t, e.currentTarget, e.clientX, e.clientY); }}>
        {renaming === t.id
          ? <input className="nav-chat-rename field-plain" defaultValue={t.topic} maxLength={120} autoFocus aria-label="Chat name"
            onKeyDown={e => { if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") setRenaming(""); }}
            onBlur={e => { if (renaming === t.id) void rename(t, e.target.value); }} />
          : <button type="button" className="nav-chat" title={t.topic} onClick={() => onPick(t.id)}>
            <span className="nav-chat-topic">{t.topic || "New chat"}</span>
          </button>}
        {/* One slot on the right: how long ago, or what waits, until the row
            is hovered or focused, when the three dots take its place. */}
        <span className="nav-chat-end">
          <span className="nav-chat-age" data-waiting={t.waiting > 0 || undefined}
            title={t.waiting > 0 ? `${t.waiting} ${t.waiting === 1 ? "change" : "changes"} waiting for you` : undefined}>
            {t.waiting > 0 ? `${t.waiting} waiting` : daysAgo(t.last_at)}
          </span>
          <button type="button" className="reg-more-btn nav-chat-more" aria-label={`Actions for chat ${t.topic || "New chat"}`} title="More actions"
            aria-haspopup="menu" aria-expanded={menu?.thread.id === t.id}
            onClick={e => { if (menu?.thread.id === t.id) setMenu(null); else openMenu(t, e.currentTarget); }}>
            <IconMore />
          </button>
        </span>
      </li>)}
    </ul>
    {note && <p className="nav-chats-empty" role="alert">{note}</p>}
    {menu && <RowMenu at={menu} label={`Actions for chat ${menu.thread.topic || "New chat"}`} onClose={restore => { const t = menu.trigger; setMenu(null); if (restore) t?.focus(); }}
      items={[
        { label: "Open", icon: <IconOpen />, onSelect: () => onPick(menu.thread.id) },
        { label: "Rename", icon: <IconRename />, onSelect: () => setRenaming(menu.thread.id) },
        "sep",
        { label: "Delete…", icon: <IconBin />, danger: true, onSelect: () => setDeleting(menu.thread) },
      ]} />}
    {deleting && <ConfirmDialog title="Delete this chat?" confirmLabel="Delete" busy={busy}
      message={`“${deleting.topic || "New chat"}” and everything said in it will be deleted. This cannot be undone. What it already changed on the project stays${deleting.waiting > 0 ? `, and the ${deleting.waiting === 1 ? "change" : `${deleting.waiting} changes`} still waiting for you in it will go` : ""}.`}
      onConfirm={() => void remove(deleting)} onCancel={() => setDeleting(null)} />}
    {list.length > SHOWN && <button type="button" className="nav-chats-all" aria-expanded={all} onClick={() => setAll(a => !a)}>{all ? "Fewer" : `All chats (${list.length})`}</button>}
  </section>;
}
