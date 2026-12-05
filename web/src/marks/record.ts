// A document's marks as the server keeps them (internal/store/document_marks.go),
// and the few rules the screen needs about them: their numbers, the order the
// comments column lists them in, and how the words are measured.

import { request } from "../api";
import type { Colour, Kind, Measure, Shape } from "./geometry";
import type { Content } from "./history";

/** One mark as the server sends it. Page is null for a general comment. */
export interface ServerMark {
  id: string;
  document_id: string;
  page: number | null;
  kind: Kind;
  shape: Shape | Record<string, never>;
  body: string;
  colour: Colour;
  number: number | null;
  report_at?: string;
  sent_message_id?: string;
  sent_at?: string;
  /** The transmittal number of the message it went on. */
  sent_number?: number;
  /** A sent comment a later revision answered, ticked closed. */
  closed_at?: string;
  created_at: string;
  version: number;
}

/** A mark on the screen. Its key never changes while the viewer is open,
 * even when undo makes it again under a new id. */
export interface Mark extends Content {
  key: string;
  /** Absent until the server has it. */
  id?: string;
  version: number;
  number: number | null;
  sentAt?: string;
  sentMessage?: string;
  sentNumber?: number;
  /** Closed: a sent comment a later revision answered. */
  closedAt?: string;
  createdAt: string;
  /** saving: on its way; failed: not saved, the PM can retry. */
  state: "saved" | "saving" | "failed";
  /** For a failed delete: the mark is back, and Retry removes it. */
  failedDelete?: boolean;
}

const path = (project: string, doc: string) => `/projects/${project}/documents/${doc}/marks`;

export const marksApi = {
  /** reply_to: where the document came from, for Send's To while it has unsent comments. */
  list: (project: string, doc: string) => request<{ marks: ServerMark[]; reply_to?: string }>("GET", path(project, doc)),
  create: (project: string, doc: string, c: Content) =>
    request<ServerMark>("POST", path(project, doc), { kind: c.kind, page: c.page, shape: c.shape, body: c.body, colour: c.colour, report: c.report }),
  edit: (project: string, doc: string, id: string, version: number, c: Content) =>
    request<ServerMark>("PATCH", `${path(project, doc)}/${id}`, { version, body: c.body, shape: c.shape, colour: c.colour, report: c.report }),
  /** A sent mark takes only its report flag, so a flag alone sends nothing else. */
  flag: (project: string, doc: string, id: string, version: number, report: boolean) =>
    request<ServerMark>("PATCH", `${path(project, doc)}/${id}`, { version, report }),
  remove: (project: string, doc: string, id: string, version: number) =>
    request<void>("DELETE", `${path(project, doc)}/${id}?version=${version}`),
  /** Closes a sent comment, or reopens it. */
  close: (project: string, doc: string, id: string, version: number, closed: boolean) =>
    request<ServerMark>("PATCH", `${path(project, doc)}/${id}`, { version, closed }),
};

export function fromServer(m: ServerMark, key = m.id): Mark {
  return {
    key, id: m.id, version: m.version, kind: m.kind, page: m.page, shape: m.shape, body: m.body, colour: m.colour,
    report: !!m.report_at, number: m.number, sentAt: m.sent_message_id ? m.sent_at ?? m.created_at : undefined,
    sentMessage: m.sent_message_id || undefined, sentNumber: m.sent_number, closedAt: m.closed_at, createdAt: m.created_at, state: "saved",
  };
}

/** The sent comments a later revision lists under "From Rev A", by number. */
export function sentComments(marks: Mark[]): Mark[] {
  return marks.filter(m => isSent(m) && hasWords(m)).sort((a, b) => (a.number ?? Infinity) - (b.number ?? Infinity) || a.createdAt.localeCompare(b.createdAt));
}

export const contentOf = (m: Mark): Content => ({ kind: m.kind, page: m.page, shape: m.shape, body: m.body, colour: m.colour, report: m.report });

export const isSent = (m: Mark) => !!m.sentMessage;
export const hasWords = (m: Mark) => m.body.trim() !== "";
/** Drawn on a page, so Send carries it (the server's DocumentMark.Drawn): a
 * shape, or a comment with a place. A comment with no place is the PM's own
 * note on the document and is never sent. */
export const isDrawn = (m: Mark) => m.page !== null && Object.keys(m.shape).length > 0;

/** The number a new comment will most likely get: one past the highest the
 * document has shown. The server's own number replaces it when it answers;
 * a number is never reused, so one deleted elsewhere can make it one more. */
export function nextNumber(marks: Mark[], highestSeen: number): number {
  return Math.max(highestSeen, ...marks.map(m => m.number ?? 0)) + 1;
}

/** The comments column: unsent comments by number (one still on its way
 * last), then each send's comments under it, oldest send first. */
export function listed(marks: Mark[]): { unsent: Mark[]; sends: { at: string; message: string; number?: number; marks: Mark[] }[] } {
  const byNumber = (a: Mark, b: Mark) => (a.number ?? Infinity) - (b.number ?? Infinity) || a.createdAt.localeCompare(b.createdAt);
  const words = marks.filter(hasWords);
  const unsent = words.filter(m => !isSent(m)).sort(byNumber);
  const groups = new Map<string, Mark[]>();
  for (const m of words.filter(isSent)) groups.set(m.sentMessage!, [...(groups.get(m.sentMessage!) ?? []), m]);
  const sends = [...groups.entries()].map(([message, ms]) => ({ message, at: ms[0].sentAt!, number: ms[0].sentNumber, marks: ms.sort(byNumber) }))
    .sort((a, b) => a.at.localeCompare(b.at));
  return { unsent, sends };
}

/** The marks are set in the app's own text type on screen. The copy sets
 * them in its own (Go Regular) and sizes each block to its own measure, so a
 * block can be a little wider or narrower there; that is accepted. */
export const MARK_FONT = "var(--sans)";

let context: CanvasRenderingContext2D | null = null;
const widths = new Map<string, number>();
// Widths taken before the web font arrived are taken again after.
if (typeof document !== "undefined") document.fonts?.addEventListener?.("loadingdone", () => widths.clear());

/** Measures words in the marks' type with the browser's own text metrics. */
export const measureText: Measure = (text, size) => {
  if (!text) return 0;
  let w = widths.get(text);
  if (w === undefined) {
    context ??= document.createElement("canvas").getContext("2d");
    if (!context) return text.length * 0.55 * size;
    const family = getComputedStyle(document.documentElement).getPropertyValue("--sans").trim() || "sans-serif";
    context.font = `100px ${family}`;
    w = context.measureText(text).width / 100;
    if (widths.size > 4000) widths.clear();
    widths.set(text, w);
  }
  return w * size;
};

/** The marks' type's ascent and descent as fractions of its size, so the
 * words being typed sit on the baseline they will be drawn on. */
export function fontMetrics(): { ascent: number; descent: number } {
  measureText("x", 1);
  const m = context?.measureText("Hg");
  return m && m.fontBoundingBoxAscent ? { ascent: m.fontBoundingBoxAscent / 100, descent: m.fontBoundingBoxDescent / 100 } : { ascent: 0.9, descent: 0.22 };
}
