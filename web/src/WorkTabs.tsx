// The tab row under the header (docs/plans/2026-12-06-workbench-tabs.md):
// the section chosen in the left nav first, never closed, then one tab per
// document, register item, payment schedule or conversation opened. The
// state is workTabState.ts; this file draws the row and lets a section draw a
// work tab's page (a payment schedule, a conversation) where the open work
// shows, while the section itself stays mounted and hidden behind it.

import { createContext, useContext, useEffect, useRef, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { ViewIcon, viewLabel, type WorkbenchView } from "./LeftNav";
import { tabKey, type WorkKind, type WorkTab } from "./workTabState";
import "./work-tabs.css";

/** Where a work tab's way back lands: a section, or Correspondence's Messages. */
export type ShowPlace = WorkbenchView | "messages";

export interface WorkTabsApi {
  /** The work tab showing; null while the section shows. */
  active: WorkTab | null;
  /** Where the showing work tab's page is drawn. */
  host: HTMLElement | null;
  open: (tab: WorkTab) => void;
  /** Puts another record in a tab's place: stepping to the next conversation. */
  replace: (key: string, tab: WorkTab) => void;
  /** Closes a tab; with `then`, shows that place instead of the tab to its left. */
  close: (key: string, then?: ShowPlace) => void;
  relabel: (key: string, label: string) => void;
}

export const WorkTabsContext = createContext<WorkTabsApi>({ active: null, host: null, open: () => undefined, replace: () => undefined, close: () => undefined, relabel: () => undefined });
export const useWorkTabs = () => useContext(WorkTabsContext);

/** Draws a work tab's page in the work area while that tab is the one showing. */
export function WorkPage({ kind, id, children }: { kind: WorkKind; id: string; children: ReactNode }) {
  const { active, host } = useWorkTabs();
  if (!host || !active || active.kind !== kind || active.id !== id) return null;
  return createPortal(children, host);
}

interface RowProps {
  view: WorkbenchView;
  /** The section's sub-view, grey after its name (Claims / Invoices, Messages). */
  sub?: string;
  tabs: WorkTab[];
  active: string | null;
  labelOf: (t: WorkTab) => string;
  /** Why a tab wears the amber dot (comments not sent), if it does. */
  dotOf: (t: WorkTab) => string | undefined;
  onSection: () => void;
  onShow: (key: string) => void;
  onClose: (key: string) => void;
}

export function WorkTabRow({ view, sub, tabs, active, labelOf, dotOf, onSection, onShow, onClose }: RowProps) {
  const row = useRef<HTMLDivElement>(null);
  // The tab showing stays in sight when the row scrolls sideways.
  useEffect(() => {
    row.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [active, tabs.length]);
  const keys = [null, ...tabs.map(tabKey)];
  const step = (e: KeyboardEvent, by: number) => {
    e.preventDefault();
    const at = Math.max(0, keys.indexOf(active));
    const next = keys[(at + by + keys.length) % keys.length];
    if (next === null) onSection(); else onShow(next);
    requestAnimationFrame(() => row.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus());
  };
  const arrows = (e: KeyboardEvent) => { if (e.key === "ArrowRight") step(e, 1); else if (e.key === "ArrowLeft") step(e, -1); };
  const section = viewLabel(view);
  return (
    <div className="work-tabs" ref={row} role="tablist" aria-label="Open work">
      <button type="button" role="tab" className="work-tab work-tab-section" aria-selected={active === null} tabIndex={active === null ? 0 : -1}
        // Named by the section alone, so it is never taken for the page's own Register or Cost Plan switch.
        aria-label={section} title={sub ? `${section} · ${sub}` : section} onClick={onSection} onKeyDown={arrows}>
        <ViewIcon view={view} />
        <span className="work-tab-name">{section}</span>
        {sub && <span className="work-tab-sub">· {sub}</span>}
      </button>
      {tabs.map(t => {
        const key = tabKey(t), label = labelOf(t), dot = dotOf(t), on = key === active;
        return (
          <div key={key} className="work-tab-slot" data-active={on || undefined} data-kind={t.kind}>
            <button type="button" role="tab" className="work-tab" aria-selected={on} tabIndex={on ? 0 : -1} title={dot ? `${label} · ${dot}` : label}
              onClick={() => onShow(key)} onKeyDown={arrows}
              onAuxClick={e => { if (e.button === 1) { e.preventDefault(); onClose(key); } }}>
              <span className="work-tab-name">{label}</span>
              {dot && <span className="work-tab-dot"><span className="sr-only">{dot}</span></span>}
            </button>
            <button type="button" className="work-tab-close" aria-label={`Close ${label}`} title={on ? "Close (Alt+W)" : "Close"} tabIndex={-1} onClick={() => onClose(key)}>
              <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" /></svg>
            </button>
          </div>
        );
      })}
    </div>
  );
}
