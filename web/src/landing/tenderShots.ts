// The two tender pictures. Their covers are measured from the live screens
// with the pictures (scripts/make-landing-shots.mjs); this file only says
// when each comes off.
//
// Procurement: every firm's quote lands on its row, in a different order each
// time round; a row that has its three can be evaluated. The evaluation's own
// times are fixed in shots.json, in the order a PM reads the table: who
// tendered, each line across the firms, the sums, the gap one firm left, the
// amount added to close it, like for like, and the award.
import type { Shot } from "./shotMotion";
import shots from "./shots.json";

type ProcurementShot = Shot & {
  quotes: { row: number; glint: number; write: number }[];
  evals: { row: number; box: number }[];
};
const procurement = shots.procurement as unknown as ProcurementShot;

export const PROCUREMENT: Shot = procurement;
export const TENDER = shots.tender as unknown as Shot;
export const QUOTE_COUNT = procurement.quotes.length;

const STEP = 210; // one quote lands, then the next
/** When each procurement cover comes off, for quotes landing in this order. */
export function procurementTimes(order: number[]): number[] {
  const times = procurement.boxes.map(b => b[5]);
  const landed: Record<number, number> = {};
  procurement.quotes.forEach((q, i) => {
    const at = 250 + order.indexOf(i) * STEP;
    times[q.glint] = at;
    times[q.write] = at + 220;
    landed[q.row] = Math.max(landed[q.row] ?? 0, at + 220);
  });
  for (const e of procurement.evals) times[e.box] = (landed[e.row] ?? 0) + 420;
  return times;
}
/** When the last quote of a run has landed and its row can be evaluated. */
export const PROCUREMENT_END = 250 + QUOTE_COUNT * STEP + 900;
