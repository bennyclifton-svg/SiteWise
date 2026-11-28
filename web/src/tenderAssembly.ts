// Tender assembly (docs/plans/2026-11-29-tender-assembly.md, 4.4 and 4.5):
// the pure parts of the Tenders tab and the Tender page. Every status, date
// and count is Go's; these only choose which of Go's words to show where.

import { shortDate, type PackageTender, type TenderParticulars, type TenderSheet } from "./tenderPeriodApi";

/** The status word alone, as the Tender page's chip reads it. */
export const STATUS_WORD: Record<PackageTender["status"], string> = { draft: "Draft", issued: "Ready", out_to_tender: "Out to tender", closed: "Closed", awarded: "Awarded" };

/**
 * The tender's own list, as the Documents band edits it: what a firm's
 * link will list, the own tender document (Go puts it first) included, so
 * a later write keeps it unless the PM takes it off. Release sends the own
 * document whether or not it is also in the list.
 */
export function draftList(p: TenderParticulars): string[] {
  return [...new Set(p.document_ids)];
}

/** A listed document's state as the Documents band shows it, beside its title; "" when filed. */
export function listedStateWords(status: string | undefined): string {
  switch (status) {
    case "pending": return "filing…";
    case "not_filed": return "not filed: sent as stored";
    case "split": return "split into sheets";
  }
  return "";
}

/**
 * Use its sheets: a drawing set split into sheets is replaced on the list,
 * in its place, by its sheets in page order (each once).
 */
export function withSheets(list: readonly string[], parent: string, documents: readonly { id: string; source_id?: string; sheet_page?: number }[]): string[] {
  const sheets = documents.filter(d => d.source_id === parent).sort((a, b) => (a.sheet_page ?? 0) - (b.sheet_page ?? 0)).map(d => d.id);
  const out: string[] = [];
  for (const id of list) for (const x of id === parent ? sheets : [id]) if (!out.includes(x)) out.push(x);
  return out;
}

/** The list with these ids added at the end, each once, in the order given. */
export function withDocuments(list: readonly string[], add: readonly string[]): string[] {
  const out = [...list];
  for (const id of add) if (!out.includes(id)) out.push(id);
  return out;
}

/** What a Release check line's action does on the page. */
export type BlockerAction = "document" | "finalise" | "documents" | "email" | "firm" | "";

/**
 * blockerAction reads which part of the page fixes one of Go's release
 * blockers (store.releaseCheck), by its words. A blocker the page cannot
 * fix (archived, awarded) has none.
 */
export function blockerAction(blocker: string): BlockerAction {
  if (/^Choose the tender document\.|^The tender document was removed/.test(blocker)) return "document";
  if (/^Finalise .+ first\.$|lists other documents\./.test(blocker)) return "finalise";
  if (/^Wait for .+ to finish filing\.|removed from Documents\. Take|commercial/i.test(blocker)) return "documents";
  if (/^Add an email for /.test(blocker)) return "email";
  if (/^Invite at least one firm/.test(blocker)) return "firm";
  return "";
}

/** "9 days", "tomorrow", "today" from Go's words ("Out to tender · closes in 9 days"); "" when Go gave none. */
export function closesIn(words: string): string {
  return /closes (in \d+ days|today|tomorrow)/.exec(words)?.[1]?.replace(/^in /, "") ?? "";
}

/** One box of the summary strip under the head, after Release. */
export interface SummaryItem { label: string; value: string }

/**
 * The summary strip (plan 4.5): Status, Released, Closes (days and the late
 * switch), Lodged n of m (sealed until closing), Queries and Addenda, each
 * from Go's counts. "acknowledged x of y" counts each tender that came after
 * an addendum against that addendum.
 */
export function summaryItems(s: TenderSheet): SummaryItem[] {
  const t = s.tender;
  const going = s.tenderers.filter(f => f.invited && !f.declined_at).length;
  const days = closesIn(t.words);
  const late = t.accept_late ? "late accepted" : "late not accepted";
  const pairs = s.tenderers.flatMap(f => f.addenda ?? []).filter(a => a.state === "acknowledged" || a.state === "to_check");
  const acknowledged = pairs.filter(a => a.state === "acknowledged").length;
  return [
    { label: "Status", value: STATUS_WORD[t.status] },
    { label: "Released", value: t.released_at ? shortDate(t.released_at) : "Not released" },
    { label: "Closes", value: t.closes_at ? [shortDate(t.closes_at), days, late].filter(Boolean).join(" · ") : `No closing date · ${late}` },
    { label: "Lodged", value: `${t.tenders} of ${going}${t.held ? " · sealed until closing" : ""}${t.late ? ` · ${t.late} late` : ""}` },
    { label: "Queries", value: `${t.queries}${t.queries_open ? ` · ${t.queries_open} to answer` : ""}` },
    { label: "Addenda", value: `${t.addenda}${pairs.length ? ` · acknowledged ${acknowledged} of ${pairs.length}` : ""}` },
  ];
}

/**
 * The Tenders tab's Firms cell, the firms and what they lodged in one
 * column so the table reads whole at a laptop's panel width: "2 invited"
 * before Release, "1 of 3 held" while held, "3 of 3 lodged · 1 late" after.
 */
export function firmsWords(t: PackageTender): string {
  if (!t.released_at) return t.firms ? `${t.firms} invited` : "—";
  if (t.held) return `${t.tenders} of ${t.firms} held`;
  return `${t.tenders} of ${t.firms} lodged${t.late ? ` · ${t.late} late` : ""}`;
}

/** The Tenders tab's Queries cell: "3 · 1 open", "2", or "—" with none. */
export function queriesWords(t: PackageTender): string {
  if (!t.queries) return "—";
  return `${t.queries}${t.queries_open ? ` · ${t.queries_open} open` : ""}`;
}

/** A package the Tenders tab lists: it has a tender row or a tender document. */
export function listsTender(t: PackageTender | undefined): t is PackageTender {
  return !!t && (t.has_tender || t.request_kind !== "");
}

/** The New tender dialog's choice: an existing package, a catalogue discipline, or the PM's own title. */
export type NewTenderChoice = { package_id: string } | { discipline_id: string } | { title: string; kind: "works" | "services" };

/** The dialog's select value ("p:<id>", "d:<id>" or "title") and typed title as the route's body; null while incomplete. */
export function newTenderBody(value: string, title: string, kind: "works" | "services"): NewTenderChoice | null {
  if (value.startsWith("p:") && value.length > 2) return { package_id: value.slice(2) };
  if (value.startsWith("d:") && value.length > 2) return { discipline_id: value.slice(2) };
  if (value === "title" && title.trim()) return { title: title.trim(), kind };
  return null;
}

/**
 * One at a time (review M5): each call starts when the one before it has
 * settled, whether it succeeded or not.
 */
export function oneAtATime<A extends unknown[], R>(run: (...args: A) => Promise<R>): (...args: A) => Promise<R> {
  let last: Promise<unknown> = Promise.resolve();
  return (...args: A) => {
    const next = last.then(() => run(...args));
    last = next.catch(() => undefined);
    return next;
  };
}

/** Sends once; on a conflict reads again and sends once more. */
export async function retryOnConflict<R>(send: () => Promise<R>, reread: () => Promise<void>, conflict: (e: unknown) => boolean): Promise<R> {
  try { return await send(); }
  catch (e) {
    if (!conflict(e)) throw e;
    await reread();
    return await send();
  }
}
