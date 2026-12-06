// The brief and the Projects page's strip (plan 2026-12-02, Slice 4): the
// pure parts. Go writes the brief and finds the project; this only carries
// the PM's own words from the Projects page into that project's chat, and
// words the strip's placeholder.

import { useSyncExternalStore } from "react";

/** Words the Projects page hands to a project's chat, sent there as if typed. */
export interface HandOff { project: string; text: string; spoken: boolean }

let pending: HandOff | null = null;

/** Leaves the PM's words for the project's chat strip to send when it opens. */
export function handOffTo(project: string, text: string, spoken: boolean) {
  pending = text.trim() ? { project, text: text.trim(), spoken } : null;
}

/** The words left for this project, once; null when there are none. */
export function takeHandOff(project: string): HandOff | null {
  if (!pending || pending.project !== project) return null;
  const h = pending;
  pending = null;
  return h;
}

// askChat (plan 2026-12-05-document-comments, section 9): a screen asks the
// strip on the PM's behalf, with the PM's click. The words are the screen's
// own and fixed; the strip sends them as a typed message, or writes them in
// its input selected. One ask is delivered once, to the one strip there is:
// an ask made before the strip has loaded waits for it.

/**
 * One ask; done is called when its turn has ended, or at once when the words
 * were only written in. A quiet ask (the Describe bar) runs with the chat
 * folded, so the PM watches the draft land where they are writing; the chat
 * opens at the end only when the turn needs them.
 */
export interface Ask { text: string; fill: boolean; quiet: boolean; done: () => void }

let listener: ((ask: Ask) => void) | null = null;
let waiting: Ask | null = null;

/**
 * Asks the chat strip: it opens, and sends text as a typed message, or with
 * fill writes it in the input selected. The promise settles when the turn
 * ends (or at once for fill), so a caller can say "Drafting…" until then.
 */
export function askChat(text: string, opts: { fill?: boolean; quiet?: boolean } = {}): Promise<void> {
  return new Promise(resolve => {
    const words = text.trim();
    if (!words) { resolve(); return; }
    const ask: Ask = { text: words, fill: !!opts.fill, quiet: !!opts.quiet, done: resolve };
    if (listener) { listener(ask); return; }
    // Only the latest ask waits; an earlier one is let go, unsent.
    waiting?.done();
    waiting = ask;
  });
}

/** The strip takes asks from here on, starting with one that waited. Returns the stop. */
export function listenForAsks(take: (ask: Ask) => void): () => void {
  listener = take;
  const held = waiting;
  waiting = null;
  if (held) take(held);
  return () => { if (listener === take) listener = null; };
}

// Whether the strip has the model: its callers are shown only then.
let chatOn = false;
// Unknown until the strip has asked GET /chat: the Describe bar does not
// grey itself out before it knows.
let chatState: "unknown" | "on" | "off" = "unknown";
const watchers = new Set<() => void>();

/** The strip says whether the org's model answers it (GET /chat's available). */
export function setChatOn(on: boolean) {
  const next = on ? "on" : "off";
  if (on === chatOn && next === chatState) return;
  chatOn = on;
  chatState = next;
  for (const w of watchers) w();
}

const watchChatOn = (w: () => void) => { watchers.add(w); return () => { watchers.delete(w); }; };

/** True while the project's chat strip has the model; callers of askChat hide otherwise. */
export function useChatOn(): boolean {
  return useSyncExternalStore(watchChatOn, () => chatOn, () => false);
}

/** Whether the model answers: on, off, or not yet known (the strip has not loaded). */
export function useChatState(): "unknown" | "on" | "off" {
  return useSyncExternalStore(watchChatOn, () => chatState, () => "unknown");
}

/** The strip's placeholder when something is overdue with the PM (Go's count), or "". */
export function needsPlaceholder(needs: number | undefined): string {
  if (!needs || needs < 1) return "";
  return `${needs} ${needs === 1 ? "thing needs" : "things need"} you. Say brief me.`;
}
