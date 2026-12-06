// Left navigation: wordmark, project switcher, and the working views.
// Accessible names stay the short labels the tests and existing calls use
// ("Profile", "Costs"); the visible labels match the Clerk shell.

import { useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { AccountMenu } from "./AccountMenu";
import { ShellContext } from "./CockpitFrame";
import { requestCostSettings } from "./costSettingsRequest";
import { Wordmark } from "./Wordmark";

// "specifications" is off the nav until it is ready (owner, 25 November
// 2026) but its screen stays reachable from links; "register" is an old
// link's name for Correspondence.
export type WorkbenchView = "profile" | "specifications" | "procurement" | "costs" | "program" | "correspondence" | "report" | "register";

interface Props {
  projects: { id: string; name: string; archived?: boolean }[] | null;
  currentId: string;
  navigate: (path: string) => void;
  view: WorkbenchView;
  onView: (view: WorkbenchView) => void;
  /** A small mark after a view's name: the profile reading, or a count it left for that view. */
  marks?: Partial<Record<WorkbenchView, ReactNode>>;
  /** The project's chats (ChatThreads), under the views. */
  chats?: ReactNode;
}

// Each view is drawn as a small architectural line drawing in one of two
// drawing colours, brass or blue (green and rose are kept for status). The
// solid part of each drawing takes a pale wash; the page's tables share it.
type NavIcon = { line: string; wash?: string };
const VIEWS: { id: WorkbenchView; label: string; name?: string; icon: NavIcon; tone: string; idle?: boolean }[] = [
  // An elevation: gable, door and ground line.
  { id: "profile", label: "Project Profile", name: "Profile", tone: "blue", icon: { line: "M2.5 20h19M5 20V10.5L12 5l7 5.5V20M10 20v-5h4v5", wash: "M5 20V10.5L12 5l7 5.5V20z" } },
  // Elemental cost bars on a baseline.
  { id: "costs", label: "Cost Plan", name: "Costs", tone: "brass", icon: { line: "M3 20h18M6 20v-6h3v6M10.5 20V9h3v11M15 20V5h3v15", wash: "M15 20V5h3v15z" } },
  // A Gantt chart: three bars off a time axis.
  { id: "program", label: "Program", tone: "blue", icon: { line: "M4 3.5v17M6.5 5.5h7v3h-7zM9.5 10.5h9v3h-9zM12.5 15.5h6v3h-6z", wash: "M9.5 10.5h9v3h-9z" } },
  // A document set going out: two sheets and a tick.
  { id: "procurement", label: "Procurement", tone: "brass", icon: { line: "M9 3.5h10v13M5 7.5h10v13H5zM7.5 14l2 2 3.5-4", wash: "M5 7.5h10v13H5z" } },
  // A letter in its envelope: the register and the project's mail
  // (owner, 25 November 2026; the right-hand panel is documents only).
  { id: "correspondence", label: "Correspondence", tone: "blue", icon: { line: "M3.5 6h17v12.5h-17zM3.5 6.5l8.5 6.5 8.5-6.5", wash: "M3.5 6h17l-8.5 6.5z" } },
  // A report sheet with a folded corner and its lines.
  { id: "report", label: "Report", tone: "brass", icon: { line: "M6 3.5h8.5L18 7v13.5H6zM14.5 3.5V7H18M9 11.5h6M9 14.5h6M9 17.5h3.5", wash: "M14.5 3.5V7H18z" } },
];

/** A view's name as the nav shows it, for a Back button that returns to it. */
export const viewLabel = (view: WorkbenchView): string => VIEWS.find(v => v.id === view)?.label ?? (view === "register" ? "Correspondence" : view === "specifications" ? "Specifications" : "");

/** A view's line drawing, as the nav draws it; the section tab wears it too. */
export function ViewIcon({ view }: { view: WorkbenchView }) {
  const item = VIEWS.find(v => v.id === (view === "register" ? "correspondence" : view));
  if (!item) return null;
  return (
    <svg className="nav-icon" data-tone={item.tone} viewBox="0 0 24 24" aria-hidden="true">
      {item.icon.wash && <path className="nav-icon-wash" d={item.icon.wash} />}
      <path d={item.icon.line} fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

export function LeftNav({ projects, currentId, navigate, view, onView, marks, chats }: Props) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [mobileOpen, setMobileOpen] = useState(false);
  const menuButton = useRef<HTMLButtonElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const current = projects?.find((p) => p.id === currentId);
  // Icons only: the views' drawings with their counts as dots, a chat icon
  // that opens the nav full on the chats list, and the account.
  const { navMode, setNavMode } = useContext(ShellContext);
  const icons = navMode === "icons";

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (box.current && !box.current.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [open]);

  const go = (path: string) => {
    setOpen(false);
    navigate(path);
  };

  return (
    <nav className="leftnav" aria-label="Projects" data-mode={navMode} data-mobile-open={mobileOpen || undefined} onKeyDown={e => { if (e.key === "Escape" && !open) { setMobileOpen(false); menuButton.current?.focus(); } }}>
      <button ref={menuButton} type="button" className="btn mobile-nav-toggle" aria-expanded={mobileOpen} aria-controls="project-navigation" onClick={() => setMobileOpen(value => !value)}>Project navigation</button>
      <div id="project-navigation" className="navigation-content">
      <a
        className="leftnav-logo"
        href="/"
        aria-label="SiteWise, all projects"
        onClick={(e) => {
          e.preventDefault();
          go("/");
        }}
      >
        <Wordmark height={32} />
      </a>
      <div className="switcher" ref={box} onKeyDown={(e) => {
        if (e.key === "Escape" && open) {
          e.stopPropagation(); setOpen(false);
          box.current?.querySelector<HTMLButtonElement>(".switcher-button")?.focus();
        }
      }}>
        <span className="switcher-label">Project</span>
        <button
          type="button"
          className="switcher-button"
          aria-controls="project-switcher"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          title={current?.name}
        >
          <FolderIcon />
          <span className="switcher-name">{current?.name ?? "Project"}</span>
          <span aria-hidden="true">▾</span>
        </button>
        {open && (
          <div id="project-switcher" className="switcher-list" aria-label="Switch project">
            <input className="input" aria-label="Find project" placeholder="Find project" value={query} onChange={e => setQuery(e.target.value)} />
            <ul className="switcher-results">
              {/* Archived projects stay off the switcher unless open. */}
              {(projects ?? []).filter(p => (!p.archived || p.id === currentId) && p.name.toLowerCase().includes(query.toLowerCase())).map(p => (
                <li key={p.id}>
                  <button type="button" onClick={() => go(`/projects/${p.id}`)} aria-current={p.id === currentId ? "true" : undefined} data-active={p.id === currentId || undefined} title={p.name}>{p.name}</button>
                </li>
              ))}
              {projects && !projects.some(p => p.name.toLowerCase().includes(query.toLowerCase())) && <li className="muted">No matching projects.</li>}
            </ul>
            <button type="button" className="switcher-home" onClick={() => go("/")}>All projects and new project…</button>
          </div>
        )}
      </div>
      <div className="nav-views" role="group" aria-label="Project views">
        {VIEWS.map((item) => {
          const active = !item.idle && item.id === view;
          // A mark never changes the item's name; it describes it.
          const mark = item.idle ? undefined : marks?.[item.id as WorkbenchView];
          return (
            <button
              key={item.id}
              type="button"
              className="nav-item"
              aria-current={active ? "page" : undefined}
              aria-label={item.name ?? (mark ? item.label : undefined)}
              aria-describedby={mark ? `nav-mark-${item.id}` : undefined}
              aria-disabled={item.idle || undefined}
              disabled={item.idle}
              title={item.idle ? "Not in this build yet" : icons ? item.label : undefined}
              onClick={() => {
                if (!item.idle) {
                  onView(item.id as WorkbenchView); setMobileOpen(false);
                  if (menuButton.current?.offsetParent) menuButton.current.focus();
                }
              }}
            >
              <ViewIcon view={item.id} />
              <span>{item.label}{item.idle && <small className="nav-planned">Planned</small>}</span>
              {mark && <span id={`nav-mark-${item.id}`} className="nav-mark">{mark}</span>}
            </button>
          );
        })}
      </div>
      {icons
        ? <button type="button" className="nav-item nav-chats-icon" aria-label="Chats" title="Chats" onClick={() => setNavMode("full")}><ChatIcon /></button>
        : chats}
      <div className="nav-spacer" />
      <AccountMenu onCostSettings={() => { onView("costs"); setMobileOpen(false); requestCostSettings(); }} />
      </div>
    </nav>
  );
}

function ChatIcon() {
  return (
    <svg className="nav-icon" viewBox="0 0 24 24" aria-hidden="true">
      <path d="M4 5.5h16v10H10l-4 3.5v-3.5H4z" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" />
    </svg>
  );
}

function FolderIcon() {
  return (
    <svg className="nav-icon" viewBox="0 0 24 24" aria-hidden="true">
      <path d="M3 7h6l2 2h10v9H3z" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinejoin="round" />
    </svg>
  );
}
