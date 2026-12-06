// The workbench's tab row (docs/plans/2026-12-06-workbench-tabs.md): the
// section tab first, then one work tab per thing opened. This file is the
// state alone, as pure functions, so the rules (at most ten, closing shows
// the tab to the left, the eleventh closes the oldest not showing) are
// tested without a browser. Nothing here makes a request.

/** What a work tab holds: a document in the viewer, a register item's sheet,
 * a claim's payment schedule, or a conversation from Messages. */
export type WorkKind = "doc" | "item" | "claim" | "mail";

export interface WorkTab {
  kind: WorkKind;
  /** The record's id: the document, the register item, the claim's invoice, the thread. */
  id: string;
  /** The tab's words when the record cannot name itself yet (after a reload). */
  label: string;
  /** The tab that opened this one (a sheet or a conversation), for the breadcrumb back. */
  from?: string;
  /** A register item's breadcrumb word, when it was not opened from Correspondence. */
  back?: string;
}

export interface TabsState {
  tabs: WorkTab[];
  /** The active work tab's key; null shows the section tab. */
  active: string | null;
}

export const MAX_WORK_TABS = 10;
export const NO_TABS: TabsState = { tabs: [], active: null };
export const KINDS: readonly WorkKind[] = ["doc", "item", "claim", "mail"];

export const tabKey = (t: { kind: WorkKind; id: string }) => `${t.kind}:${t.id}`;

/** The active work tab, or null when the section shows. */
export function activeTab(s: TabsState): WorkTab | null {
  return s.active ? s.tabs.find(t => tabKey(t) === s.active) ?? null : null;
}

/**
 * Opens a tab and shows it. One already open is shown, its words refreshed.
 * Past ten, the oldest tab that is not the one shown and that `keep` does
 * not hold (a document with unsent comments) closes; if every one is held,
 * the row runs over rather than drop someone's work.
 */
export function openTab(s: TabsState, tab: WorkTab, keep: (t: WorkTab) => boolean = () => false): TabsState {
  const key = tabKey(tab);
  if (s.tabs.some(t => tabKey(t) === key)) {
    return { tabs: s.tabs.map(t => tabKey(t) === key ? { ...t, label: tab.label || t.label, from: tab.from ?? t.from, back: tab.back ?? t.back } : t), active: key };
  }
  const tabs = [...s.tabs, tab];
  while (tabs.length > MAX_WORK_TABS) {
    const oldest = tabs.findIndex(t => tabKey(t) !== key && !keep(t));
    if (oldest < 0) break;
    tabs.splice(oldest, 1);
  }
  return { tabs, active: key };
}

/**
 * Puts another record in a tab's place (the viewer's previous and next).
 * If the record is already open in another tab, that tab goes: one record,
 * one tab.
 */
export function replaceTab(s: TabsState, key: string, tab: WorkTab): TabsState {
  const at = s.tabs.findIndex(t => tabKey(t) === key);
  if (at < 0) return openTab(s, tab);
  const next = tabKey(tab);
  const tabs = s.tabs.map((t, i) => i === at ? { ...tab, from: tab.from ?? t.from } : t).filter((t, i) => i === at || tabKey(t) !== next);
  return { tabs, active: s.active === key ? next : s.active };
}

/**
 * Closes a tab. If it was showing, `to` is shown when it is still open (the
 * tab it came from, or null for the section); otherwise the tab to its left,
 * the section tab last.
 */
export function closeTab(s: TabsState, key: string, to?: string | null): TabsState {
  const at = s.tabs.findIndex(t => tabKey(t) === key);
  if (at < 0) return s;
  const tabs = s.tabs.filter((_, i) => i !== at);
  if (s.active !== key) return { tabs, active: s.active };
  if (to === null) return { tabs, active: null };
  if (to && tabs.some(t => tabKey(t) === to)) return { tabs, active: to };
  return { tabs, active: at > 0 ? tabKey(tabs[at - 1]) : null };
}

/** Moves to the tab before (-1) or after (+1), the section tab included, round the row. */
export function stepTab(s: TabsState, by: number): TabsState {
  const keys: (string | null)[] = [null, ...s.tabs.map(tabKey)];
  const at = Math.max(0, keys.indexOf(s.active));
  return { ...s, active: keys[(at + by + keys.length) % keys.length] };
}

/** Shows the section tab; the work tabs stay open. */
export function showSection(s: TabsState): TabsState {
  return s.active === null ? s : { ...s, active: null };
}

/** Shows an open work tab by its key. */
export function showTab(s: TabsState, key: string): TabsState {
  return s.active === key || !s.tabs.some(t => tabKey(t) === key) ? s : { ...s, active: key };
}

/** Closes every tab whose record is gone, as closing each would. */
export function pruneTabs(s: TabsState, gone: (t: WorkTab) => boolean): TabsState {
  let next = s;
  for (const t of s.tabs) if (gone(t)) next = closeTab(next, tabKey(t));
  return next;
}

/** A tab's words, once its record names it. */
export function relabelTab(s: TabsState, key: string, label: string): TabsState {
  if (!label || !s.tabs.some(t => tabKey(t) === key && t.label !== label)) return s;
  return { ...s, tabs: s.tabs.map(t => tabKey(t) === key ? { ...t, label } : t) };
}

const storageKey = (projectId: string) => `sitewise.tabs.${projectId}.v1`;

/** The open tabs as this project last left them; nothing when unreadable. */
export function readTabs(projectId: string, storage: Pick<Storage, "getItem"> | undefined = safeStorage()): TabsState {
  try {
    const raw = storage?.getItem(storageKey(projectId));
    if (!raw) return NO_TABS;
    const parsed = JSON.parse(raw) as { tabs?: unknown; active?: unknown };
    const tabs = (Array.isArray(parsed.tabs) ? parsed.tabs : []).flatMap((t): WorkTab[] => {
      const r = t as Partial<WorkTab> | null;
      if (!r || typeof r.id !== "string" || !r.id || !KINDS.includes(r.kind as WorkKind)) return [];
      return [{ kind: r.kind as WorkKind, id: r.id, label: typeof r.label === "string" ? r.label : "",
        ...(typeof r.from === "string" ? { from: r.from } : {}), ...(typeof r.back === "string" ? { back: r.back } : {}) }];
    }).slice(-MAX_WORK_TABS);
    const unique = tabs.filter((t, i) => tabs.findIndex(o => tabKey(o) === tabKey(t)) === i);
    const active = typeof parsed.active === "string" && unique.some(t => tabKey(t) === parsed.active) ? parsed.active : null;
    return { tabs: unique, active };
  } catch {
    return NO_TABS;
  }
}

export function writeTabs(projectId: string, s: TabsState, storage: Pick<Storage, "setItem" | "removeItem"> | undefined = safeStorage()) {
  try {
    if (s.tabs.length === 0) storage?.removeItem(storageKey(projectId));
    else storage?.setItem(storageKey(projectId), JSON.stringify(s));
  } catch {
    // A private window can refuse storage; the tabs still work for this visit.
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === "undefined" ? undefined : localStorage;
  } catch {
    return undefined;
  }
}
