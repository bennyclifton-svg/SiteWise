// Undo and redo for one viewing of a document: create, delete, move and
// edit. Pure: a step names the mark by its local key (a re-made mark has a
// new id on the server, so the key, not the id, ties the steps together),
// and undoing or redoing a step gives the change to send.

import type { Colour, Kind, Shape } from "./geometry";

/** Everything about a mark that a step can put back. */
export interface Content {
  kind: Kind;
  page: number | null;
  shape: Shape | Record<string, never>;
  body: string;
  colour: Colour;
  report: boolean;
}

export type Step =
  | { type: "create"; key: string; after: Content }
  | { type: "delete"; key: string; before: Content }
  | { type: "update"; key: string; before: Content; after: Content };

/** What a step's undo or redo asks the record to do. */
export type Change =
  | { type: "create"; key: string; content: Content }
  | { type: "delete"; key: string }
  | { type: "update"; key: string; content: Content };

export interface History { done: Step[]; undone: Step[] }

export const emptyHistory: History = { done: [], undone: [] };

/** A session keeps this many steps; the oldest go first. */
const LIMIT = 200;

/** A new step: it can be undone, and whatever was undone can no longer be redone. */
export function record(h: History, step: Step): History {
  if (step.type === "update" && same(step.before, step.after)) return h;
  return { done: [...h.done, step].slice(-LIMIT), undone: [] };
}

export function undo(h: History): [History, Change | null] {
  const step = h.done[h.done.length - 1];
  if (!step) return [h, null];
  const change: Change = step.type === "create" ? { type: "delete", key: step.key }
    : step.type === "delete" ? { type: "create", key: step.key, content: step.before }
    : { type: "update", key: step.key, content: step.before };
  return [{ done: h.done.slice(0, -1), undone: [...h.undone, step] }, change];
}

export function redo(h: History): [History, Change | null] {
  const step = h.undone[h.undone.length - 1];
  if (!step) return [h, null];
  const change: Change = step.type === "create" ? { type: "create", key: step.key, content: step.after }
    : step.type === "delete" ? { type: "delete", key: step.key }
    : { type: "update", key: step.key, content: step.after };
  return [{ done: [...h.done, step], undone: h.undone.slice(0, -1) }, change];
}

/** Drops every step about a mark that can no longer change (sent, or
 * changed elsewhere), so undo never reaches for it. */
export function forget(h: History, key: string): History {
  return { done: h.done.filter(s => s.key !== key), undone: h.undone.filter(s => s.key !== key) };
}

function same(a: Content, b: Content): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}
