import { PageActionsContext } from "./PageActions";
import { createContext, useCallback, useEffect, useRef, useState, type DragEvent, type KeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";
import { IconDocumentsPanel } from "./icons";
import { ProjectName } from "./ProjectName";
import { nextNavMode, readDocumentsShown, readNavMode, shellKey, storeDocumentsShown, storeNavMode, typingIn, type NavMode } from "./shellPrefs";

/** The left nav's width choice, for the nav itself (icons only draws no words). */
export const ShellContext = createContext<{ navMode: NavMode; setNavMode: (mode: NavMode) => void }>({ navMode: "full", setNavMode: () => undefined });
interface Props {
  nav: ReactNode;
  actionSurface?: string;
  title: string;
  onRename?: (name: string) => Promise<void>;
  subtitle: string;
  children: ReactNode;
  repository: ReactNode;
  wideWorkspace?: boolean;
  repositoryOpenRequest?: number;
  profileFeedbackRef?: (element: HTMLDivElement | null) => void;
  showProfileFeedback?: boolean;
  /** The chat strip, at the foot of the middle panel. */
  chat?: ReactNode;
  /** The tab row under the header: the section, then the open work. */
  tabs?: ReactNode;
  onDragEnter?: (e: DragEvent) => void;
  onDragOver?: (e: DragEvent) => void;
  onDragOverCapture?: (e: DragEvent) => void;
  onDropCapture?: (e: DragEvent) => void;
  onDragEndCapture?: (e: DragEvent) => void;
  onDragLeave?: () => void;
  onDrop?: (e: DragEvent) => void;
}

// Chosen width of the document rail. Null until the user drags it, so a
// window resize can still pick a width that fits the screen.
const REPO_WIDTH_KEY = "sitewise.cockpit.repoWidth.v1";
const REPO_MIN = 280;
// Wide enough for every register column; the working view keeps the rest.
const REPO_PREFERRED = 540;
const REPO_ABS_MAX = 920;
const MAIN_FLOOR = 200;
const MAIN_DEFAULT = 420;
const WIDE_SHELL = "(min-width: 1101px)";
// The left nav, about 15% narrower than its old 236px; icons only is one
// icon wide; hidden takes no room at all.
const NAV_WIDTH = 200;
const NAV_ICONS = 60;
const NAV_COLUMN: Record<NavMode, string> = { full: `minmax(170px, ${NAV_WIDTH}px)`, icons: `${NAV_ICONS}px`, hidden: "0px" };
const NAV_PX: Record<NavMode, number> = { full: NAV_WIDTH, icons: NAV_ICONS, hidden: 0 };

function repoMax(viewport: number, nav = NAV_WIDTH) {
  // The rail can be dragged until the working view is about 200px, which is
  // wide enough to open every document column.
  return Math.max(REPO_MIN, Math.min(REPO_ABS_MAX, viewport - nav - MAIN_FLOOR - 56));
}

function repoDefault(viewport: number, nav = NAV_WIDTH) {
  const room = viewport - nav - MAIN_DEFAULT - 56;
  return Math.min(repoMax(viewport, nav), Math.max(REPO_MIN, Math.min(REPO_PREFERRED, room)));
}

function clampRepo(px: number, viewport: number, nav = NAV_WIDTH) {
  return Math.round(Math.min(repoMax(viewport, nav), Math.max(REPO_MIN, px)));
}

function readRepoWidth(): number | null {
  try {
    const raw = localStorage.getItem(REPO_WIDTH_KEY);
    if (!raw) return null;
    const n = Number(raw);
    return Number.isFinite(n) ? n : null;
  } catch {
    return null;
  }
}

function storeRepoWidth(px: number) {
  try {
    localStorage.setItem(REPO_WIDTH_KEY, String(px));
  } catch {
    // A private window can refuse storage. The width still applies for this visit.
  }
}

// The project page is three columns on a wide screen: navigation, the working
// view, and the document repository. The repository stays up on every view.
// Its width is dragged from the left edge; columns fold in cockpit.css when
// the rail is too narrow to read them.
export function CockpitFrame({ actionSurface = "", nav, title, onRename, subtitle, children, repository, wideWorkspace=false, repositoryOpenRequest=0, profileFeedbackRef, showProfileFeedback=false, chat, tabs, onDragEnter, onDragOver, onDragLeave, onDrop, onDragOverCapture, onDropCapture, onDragEndCapture }: Props) {
  // Both panel choices are kept in this browser (Ctrl+B, Ctrl+Alt+B).
  const [showDocuments, setShowDocuments] = useState(readDocumentsShown);
  const [navMode, setNavMode] = useState<NavMode>(readNavMode);
  useEffect(() => storeDocumentsShown(showDocuments), [showDocuments]);
  useEffect(() => storeNavMode(navMode), [navMode]);
  useEffect(() => { if (repositoryOpenRequest) setShowDocuments(true); }, [repositoryOpenRequest]);
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      const which = shellKey(e);
      if ((which !== "nav" && which !== "documents") || e.defaultPrevented || typingIn(e.target)) return;
      e.preventDefault();
      if (which === "nav") setNavMode(nextNavMode);
      else setShowDocuments(open => !open);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  const focusWorkspace=!showDocuments;
  const [wide, setWide] = useState(() => window.matchMedia(WIDE_SHELL).matches);
  const [viewport, setViewport] = useState(() => window.innerWidth);
  const [chosen, setChosen] = useState<number | null>(readRepoWidth);
  const [dragging, setDragging] = useState(false);
  const drag = useRef<{ x: number; w: number } | null>(null);
  const navPx = NAV_PX[navMode];
  const width = clampRepo(chosen ?? repoDefault(viewport, navPx), viewport, navPx);
  const max = repoMax(viewport, navPx);

  useEffect(() => {
    const mq = window.matchMedia(WIDE_SHELL);
    const onChange = () => {
      setWide(mq.matches);
      setViewport(window.innerWidth);
    };
    onChange();
    mq.addEventListener("change", onChange);
    window.addEventListener("resize", onChange);
    return () => {
      mq.removeEventListener("change", onChange);
      window.removeEventListener("resize", onChange);
    };
  }, []);

  function setWidth(next: number) {
    const px = clampRepo(next, window.innerWidth, navPx);
    setChosen(px);
    storeRepoWidth(px);
  }

  function onResizeDown(e: ReactPointerEvent<HTMLDivElement>) {
    if (e.button !== 0) return;
    e.preventDefault();
    drag.current = { x: e.clientX, w: width };
    setDragging(true);
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // Capture fails if the pointer is already gone. Moves still update the width.
    }
  }

  function onResizeMove(e: ReactPointerEvent<HTMLDivElement>) {
    if (!drag.current) return;
    setWidth(drag.current.w - (e.clientX - drag.current.x));
  }

  function onResizeUp(e: ReactPointerEvent<HTMLDivElement>) {
    if (!drag.current) return;
    setWidth(drag.current.w - (e.clientX - drag.current.x));
    drag.current = null;
    setDragging(false);
  }

  function onResizeKey(e: KeyboardEvent<HTMLDivElement>) {
    const step = e.shiftKey ? 48 : 16;
    if (e.key === "ArrowLeft") {
      e.preventDefault();
      setWidth(width + step);
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      setWidth(width - step);
    } else if (e.key === "Home") {
      e.preventDefault();
      setWidth(REPO_MIN);
    } else if (e.key === "End") {
      e.preventDefault();
      setWidth(max);
    }
  }

  // The perspex band covers the header rows. Its height is the space the
  // working view leaves at its top, so scrolled content passes under it.
  const shell = useRef<HTMLDivElement>(null);
  const paper = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = paper.current, host = shell.current;
    if (!el || !host || typeof ResizeObserver === "undefined") return;
    const sync = () => host.style.setProperty("--trace-top", `${Math.round(el.getBoundingClientRect().height)}px`);
    sync();
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const [sideTarget, setSideTarget] = useState<HTMLDivElement | null>(null);
  const openSide = useCallback(() => setShowDocuments(true), []);
  const navNext = nextNavMode(navMode);
  const navWords = navNext === "icons" ? "Show navigation as icons" : navNext === "hidden" ? "Hide navigation" : "Show navigation";
  const columns = `${NAV_COLUMN[navMode]} minmax(0, 1fr)${focusWorkspace ? "" : ` ${width}px`}`;
  return (
    <PageActionsContext.Provider value={{ surface: actionSurface, sideTarget, openSide }}>
    <ShellContext.Provider value={{ navMode: wide ? navMode : "full", setNavMode }}>
    <div className={`cockpit-page${wideWorkspace?" specification-page":""}`}>
      <div
        ref={shell}
        className={dragging ? "cockpit-shell is-resizing" : "cockpit-shell"}
        data-nav={navMode}
        data-documents={showDocuments ? "shown" : "hidden"}
        style={wide ? { gridTemplateColumns: columns } : undefined}
        onDragEnter={onDragEnter}
        onDragOver={onDragOver}
        onDragOverCapture={onDragOverCapture}
        onDropCapture={onDropCapture}
        onDragEndCapture={onDragEndCapture}
        onDragLeave={onDragLeave}
        onDrop={onDrop}
      >
        {nav}
        <div className="trace-sheet" aria-hidden="true" />
        <div className="trace-paper" ref={paper} aria-hidden="true">
          <div className="trace-paper-sheet perspex" />
        </div>
        {/* The header sits over the middle column only: the nav's toggle at
            its left end, the documents' at its right, mirror images. */}
        <div className="cockpit-head">
          <header className="cockpit-shell-header">
            <button
              type="button"
              className="shell-toggle nav-toggle"
              data-mode={navMode}
              aria-label={navWords}
              title={`${navWords} (Ctrl+B)`}
              onClick={() => setNavMode(navNext)}
            >
              <IconNavPanel />
            </button>
            <div className="cockpit-title-block">
              {onRename ? <ProjectName name={title} onSave={onRename} /> : <h1 className="cockpit-title">{title}</h1>}
              <p className="cockpit-address" title={subtitle}>{subtitle}</p>
            </div>
            <div className="cockpit-header-actions">
              <button
                type="button"
                className="shell-toggle documents-toggle"
                aria-expanded={showDocuments}
                aria-controls="project-documents"
                aria-label={showDocuments ? "Hide documents" : "Show documents"}
                title={`${showDocuments ? "Hide documents" : "Show documents"} (Ctrl+Alt+B)`}
                onClick={() => setShowDocuments(open => !open)}
              >
                <IconDocumentsPanel />
              </button>
            </div>
          </header>
          {tabs}
        </div>
        <main className="project-main-panel" id="main">
          <div className="cockpit-scroll">
            {/* Each view's own heading (PanelHead) holds its actions. */}
            {children}
          </div>
          <div ref={profileFeedbackRef} hidden={!showProfileFeedback} className="profile-feedback-slot" />
          {chat}
        </main>
        <aside id="project-documents" className="project-side-panel" aria-label="Document register" style={focusWorkspace?{display:"none"}:undefined}>
          {wide && (
            <div
              className="repo-resize"
              role="separator"
              aria-orientation="vertical"
              aria-label="Resize documents panel"
              aria-valuemin={REPO_MIN}
              aria-valuemax={max}
              aria-valuenow={width}
              tabIndex={0}
              onPointerDown={onResizeDown}
              onPointerMove={onResizeMove}
              onPointerUp={onResizeUp}
              onPointerCancel={onResizeUp}
              onKeyDown={onResizeKey}
            />
          )}
          <div className="side-panel-slot" ref={setSideTarget} />
          {repository}
        </aside>
      </div>
    </div>
    </ShellContext.Provider>
    </PageActionsContext.Provider>
  );
}

/** The left nav's toggle: the documents panel's icon in mirror image, the rule on the left. */
function IconNavPanel() {
  return (
    <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="square" strokeLinejoin="miter" aria-hidden="true" focusable="false">
      <rect x="2.5" y="2.5" width="11" height="11" rx="1.5" />
      <path d="M7 2.5v11M4.2 5.5h1M4.2 8h1M4.2 10.5h1" />
    </svg>
  );
}
