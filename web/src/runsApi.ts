// Work runs (docs/plans/2026-12-08-work-runs.md): a background job in which
// the model does one piece of work, such as tailoring an RFP or preparing a
// response, and leaves what it wrote orange for the PM to check. A screen
// only queues a run and reads the list; nothing here reaches the model.
import { useEffect, useSyncExternalStore } from "react";
import { ApiError, request } from "./api";

export type RunStatus = "queued" | "running" | "done" | "failed" | "stopped" | "skipped" | "refused" | string;
export interface WorkRun {
  id: string; kind: string; title: string; status: RunStatus; note?: string;
  conversation_id?: string; waiting?: number; created_at: string; finished_at?: string;
  subject?: Record<string, unknown>;
  /** The signed-in member asked for it, or switched on the work ahead that started it: its chat thread is theirs. */
  mine?: boolean;
}

/** A run that has not finished yet. */
export const runLive = (run: WorkRun) => run.status === "queued" || run.status === "running";

/** The live tailoring run for one RFP or RFT, if any. */
export function tailoringRun(runs: WorkRun[], report: string): WorkRun | undefined {
  return runs.find(r => r.kind === "rfp_tailor" && runLive(r) && r.subject?.report === report);
}

/** What a run is for: {message: id}, {item: id}, {document: id} or {report: id}. */
export type RunSubject = Record<string, string>;

/** The newest run of a kind for a subject, live or ended. */
export function latestRun(runs: WorkRun[], kind: string, subject: RunSubject): WorkRun | undefined {
  const [field, id] = Object.entries(subject)[0] ?? [];
  return runs.find(r => r.kind === kind && !!field && r.subject?.[field] === id);
}

/**
 * What asking for a run came to. started: it is queued. Not started: a run
 * for the same thing is already under way (run is that run), or SiteWise
 * refused it and note says why in its own words (the month's limit).
 */
export interface Asked { run: WorkRun; started: boolean; note: string }

/** The server's own words from a refusal's body, or "". */
export function refusalWords(e: unknown): string {
  if (!(e instanceof ApiError)) return "";
  try {
    const out = JSON.parse(e.message) as { error?: string; message?: string };
    return typeof out.error === "string" ? out.error : typeof out.message === "string" ? out.message : "";
  } catch { return ""; }
}

async function start(project: string, kind: string, subject: RunSubject): Promise<Asked> {
  try {
    const out = await request<{ run: WorkRun }>("POST", `/projects/${project}/runs`, { kind, subject });
    // 202 with a refused run: over the month's limit, in the run's own note.
    const refused = out.run.status === "refused";
    changed(project);
    return { run: out.run, started: !refused, note: refused ? out.run.note ?? "" : "" };
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) {
      try {
        const out = JSON.parse(e.message) as { run?: WorkRun };
        if (out.run) { changed(project); return { run: out.run, started: false, note: "" }; }
      } catch { /* Not the run's answer: rethrow below. */ }
    }
    throw e;
  }
}

export const runsApi = {
  list: (project: string) => request<{ runs: WorkRun[] }>("GET", `/projects/${project}/runs`).then(out => out.runs ?? []),
  /**
   * Queues "Tailor to this project". A run already live for this RFP answers
   * 409 with that run, which is what the screen shows: one run, not two.
   */
  tailor: (project: string, report: string) => start(project, "rfp_tailor", { report }),
  /** Queues "Prepare a response" for a message, a register item or a document. */
  respond: (project: string, subject: RunSubject) => start(project, "respond", subject),
  /** The project's switch for work ahead. */
  setAutoWork: (project: string, on: boolean) => request<{ on: boolean }>("PUT", `/projects/${project}/auto-work`, { on }).then(out => { changed(project); return out.on; }),
  notes: () => request<{ notes: string }>("GET", "/org/work-notes").then(out => out.notes ?? ""),
  setNotes: (notes: string) => request<{ notes: string }>("PUT", "/org/work-notes", { notes }).then(out => out.notes ?? ""),
};

// One shared read of a project's runs for every button and line that shows
// them: the "Prepare a response" buttons, the chat menu's switch and the
// chat strip's line. It is read when first used, again when the org's
// stream says a run moved (runsChanged, from the project's stream), and
// every ten seconds while a run is live, in case a wake was missed.

export interface ProjectRuns { runs: WorkRun[]; autoWork: boolean; loaded: boolean }

const none: ProjectRuns = { runs: [], autoWork: false, loaded: false };
const held = new Map<string, ProjectRuns>();
const watchers = new Map<string, Set<() => void>>();
const reading = new Set<string>();

function read(project: string) {
  if (reading.has(project)) return;
  reading.add(project);
  request<{ runs: WorkRun[]; auto_work?: boolean }>("GET", `/projects/${project}/runs`).then(out => {
    held.set(project, { runs: out.runs ?? [], autoWork: !!out.auto_work, loaded: true });
    for (const w of watchers.get(project) ?? []) w();
  }, () => { /* The list is a hint; the screens still work without it. */ }).finally(() => reading.delete(project));
}

function changed(project: string) {
  if (watchers.get(project)?.size) read(project);
}

/** The project's stream says a run was queued, moved or ended. */
export function runsChanged(project: string) { changed(project); }

/** The project's runs and its work-ahead switch, kept current. */
export function useRuns(project: string): ProjectRuns {
  const state = useSyncExternalStore(
    w => {
      const set = watchers.get(project) ?? new Set();
      watchers.set(project, set);
      set.add(w);
      return () => { set.delete(w); };
    },
    () => held.get(project) ?? none,
    () => none,
  );
  useEffect(() => { if (project) read(project); }, [project]);
  const live = state.runs.some(runLive);
  useEffect(() => {
    if (!project || !live) return;
    const t = window.setInterval(() => read(project), 10000);
    return () => window.clearInterval(t);
  }, [project, live]);
  return state;
}

/** Opens a run's chat thread in the project's chat strip. */
export function openRunThread(conversation: string) {
  window.dispatchEvent(new CustomEvent("sitewise:chat-thread", { detail: conversation }));
}
