// The shell's two panel choices (docs/plans/2026-12-06-workbench-tabs.md):
// the left nav full, icons only or hidden, and the documents panel shown or
// hidden. Both are kept in this browser and changed from the header's
// buttons or the keys (Ctrl+B, Ctrl+Alt+B), never while typing.

export type NavMode = "full" | "icons" | "hidden";

const NAV_KEY = "sitewise.cockpit.nav.v1";
const DOCS_KEY = "sitewise.cockpit.documents.v1";
const MODES: readonly NavMode[] = ["full", "icons", "hidden"];

/** Full, then icons only, then hidden, then full again. */
export const nextNavMode = (mode: NavMode): NavMode => MODES[(MODES.indexOf(mode) + 1) % MODES.length];

export function readNavMode(): NavMode {
  try {
    const raw = localStorage.getItem(NAV_KEY);
    return MODES.includes(raw as NavMode) ? raw as NavMode : "full";
  } catch {
    return "full";
  }
}

export function readDocumentsShown(): boolean {
  try {
    return localStorage.getItem(DOCS_KEY) !== "hidden";
  } catch {
    return true;
  }
}

export function storeNavMode(mode: NavMode) {
  try { localStorage.setItem(NAV_KEY, mode); } catch { /* Storage is optional. */ }
}

export function storeDocumentsShown(shown: boolean) {
  try { localStorage.setItem(DOCS_KEY, shown ? "shown" : "hidden"); } catch { /* Storage is optional. */ }
}

/** True while focus is somewhere keys type into: a field, a list box, editable text. */
export function typingIn(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null;
  if (!el || typeof el.closest !== "function") return false;
  if (el.isContentEditable) return true;
  const field = el.closest("input, textarea, select, [contenteditable=''], [contenteditable='true'], [role=textbox], [role=combobox]");
  if (!field) return false;
  // A checkbox or a button-like input takes no typing.
  return !(field instanceof HTMLInputElement) || !["checkbox", "radio", "button", "submit", "reset", "range", "color", "file"].includes(field.type);
}

/** Which shell key a key press is, if any. */
export function shellKey(e: Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">): "nav" | "documents" | "close" | "previous" | "next" | null {
  const b = e.code === "KeyB" || e.key.toLowerCase() === "b";
  if (e.ctrlKey && !e.metaKey && !e.shiftKey && b) return e.altKey ? "documents" : "nav";
  if (e.altKey && !e.ctrlKey && !e.metaKey) {
    if (e.code === "KeyW" || e.key.toLowerCase() === "w") return "close";
    if (e.code === "BracketLeft" || e.key === "[") return "previous";
    if (e.code === "BracketRight" || e.key === "]") return "next";
  }
  return null;
}
