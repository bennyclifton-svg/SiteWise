// Work runs (docs/plans/2026-12-08-work-runs.md): a background job in which
// the model does one piece of work, such as tailoring an RFP, and leaves
// what it wrote orange for the PM to check. The screen only queues a run
// and reads the list; nothing here reaches the model.
import { ApiError, request } from "./api";

export type RunStatus = "queued" | "running" | "done" | "failed" | "cancelled" | string;
export interface WorkRun {
  id: string; kind: string; title: string; status: RunStatus; note?: string;
  conversation_id?: string; waiting?: number; created_at: string; finished_at?: string;
  subject?: Record<string, unknown>;
}

/** A run that has not finished yet. */
export const runLive = (run: WorkRun) => run.status === "queued" || run.status === "running";

/** The live tailoring run for one RFP or RFT, if any. */
export function tailoringRun(runs: WorkRun[], report: string): WorkRun | undefined {
  return runs.find(r => r.kind === "rfp_tailor" && runLive(r) && r.subject?.report === report);
}

export const runsApi = {
  list: (project: string) => request<{ runs: WorkRun[] }>("GET", `/projects/${project}/runs`).then(out => out.runs ?? []),
  /**
   * Queues "Tailor to this project". A run already live for this RFP answers
   * 409 with that run, which is what the screen shows: one run, not two.
   */
  tailor: async (project: string, report: string): Promise<{ run: WorkRun; started: boolean }> => {
    try {
      const out = await request<{ run: WorkRun }>("POST", `/projects/${project}/runs`, { kind: "rfp_tailor", subject: { report } });
      return { run: out.run, started: true };
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        try {
          const out = JSON.parse(e.message) as { run?: WorkRun };
          if (out.run) return { run: out.run, started: false };
        } catch { /* Not the run's answer: rethrow below. */ }
      }
      throw e;
    }
  },
};
