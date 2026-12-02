// A plan card's steps and where each stands (plan 2026-12-02, Slice 2).
// Go sends the plan once, with the turn ("plan" event), and a "step" event as
// each step is pressed; a reload sends where each prepared change stands. The
// strip works out the rest here: a step after a refused one did not run, and
// the card's head and button follow from the steps.

export interface PlanStep { prepared_id: string; line: string; act?: string; final?: boolean }
export interface Plan { steps: PlanStep[]; say: string }

/** Where one step stands. open: it still waits on the server, so it can be pressed. */
export interface StepStatus {
  state: "waiting" | "done" | "refused" | "dismissed";
  open: boolean;
  /** Go's words for what was done, or the refusal in the route's own words. */
  lines?: string[];
  note?: string;
  /** A done step that can be undone: its change id and kind, and whether it was. */
  change_id?: string;
  undo?: string;
  undone?: boolean;
  /** Done while the PM watched: its tick draws, where one read back stays still. */
  fresh?: boolean;
}

export type StepShown = StepStatus["state"] | "not_run";
export interface StepView { step: PlanStep; n: number; shown: StepShown; status: StepStatus }

export const WAITING: StepStatus = { state: "waiting", open: true };

/** Each step as the card shows it: a waiting step after a refused one did not run. */
export function stepViews(plan: Plan, status: Record<string, StepStatus>): StepView[] {
  let stopped = false;
  return plan.steps.map((step, i) => {
    const s = status[step.prepared_id] ?? WAITING;
    const shown: StepShown = stopped && s.state === "waiting" ? "not_run" : s.state;
    if (s.state === "refused") stopped = true;
    return { step, n: i + 1, shown, status: s };
  });
}

/** The steps a press would still run, in order. */
export const openSteps = (views: StepView[]) => views.filter(v => v.status.open);

/** The card's head, in plain words; busy while a press runs. */
export function planHead(views: StepView[], busy = false): string {
  if (busy) return "Working…";
  const refused = views.find(v => v.shown === "refused");
  if (refused) return `Stopped at step ${refused.n}`;
  if (views.every(v => v.shown === "done")) return "Done";
  if (views.every(v => v.shown === "dismissed")) return "Dismissed";
  const open = openSteps(views).length;
  return open === views.length ? `${open} steps ready` : `${open} of ${views.length} steps still to do`;
}

/** A step event as Go sends it while a plan is pressed. */
export interface StepEvent { prepared_id: string; state: "done" | "refused"; card?: DoneCard; note?: string; open?: boolean }
interface DoneCard { lines?: string[] | null; change_id?: string; undo?: string }

/** The status a step event gives its step. */
export function eventStatus(e: StepEvent): StepStatus {
  if (e.state === "done") return { state: "done", open: false, lines: e.card?.lines ?? undefined, change_id: e.card?.change_id, undo: e.card?.undo };
  return { state: "refused", open: !!e.open, note: e.note };
}

/** The status a stored prepared change gives a step on reload. */
export function storedStatus(state: string, result?: { card?: DoneCard; refused?: string }): StepStatus {
  if (state === "applied") return eventStatus({ prepared_id: "", state: "done", card: result?.card });
  if (result?.refused) return { state: "refused", open: state === "waiting", note: result.refused };
  return state === "dismissed" ? { state: "dismissed", open: false } : WAITING;
}
