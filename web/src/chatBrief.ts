// The brief and the Projects page's strip (plan 2026-12-02, Slice 4): the
// pure parts. Go writes the brief and finds the project; this only carries
// the PM's own words from the Projects page into that project's chat, and
// words the strip's placeholder.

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

/** The strip's placeholder when something is overdue with the PM (Go's count), or "". */
export function needsPlaceholder(needs: number | undefined): string {
  if (!needs || needs < 1) return "";
  return `${needs} ${needs === 1 ? "thing needs" : "things need"} you. Say brief me.`;
}
