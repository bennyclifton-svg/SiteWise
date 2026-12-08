// SiteWise's tailoring on an RFP or RFT (docs/plans/2026-12-08-work-runs.md,
// section 7). A setting the model wrote is orange, the app's to-check colour,
// with where it came from, until the PM keeps it (the tick) or edits it (the
// ordinary edit, which the server records as the PM's). The strip above the
// RFP counts what is still orange; Keep all and Undo all act on all of it.
// Nothing here reaches the model: Tailor only queues a work run.
import { createContext, useContext, useState } from "react";
import type { RfpDraftMark, RfpTailor } from "./reportApi";
import { IconDraft } from "./icons";
import "./draft.css";

export interface DraftedState {
  /** Drafted settings by key, from the RFP's controls. */
  marks: Record<string, RfpDraftMark>;
  busy: boolean;
  /** Keeps the named settings as SiteWise wrote them. */
  keep: (keys: string[]) => void;
}

export const RfpDraftedContext = createContext<DraftedState>({ marks: {}, busy: false, keep: () => undefined });

/** The drafted keys among those given, and the first one's mark. */
export function draftedOf(marks: Record<string, RfpDraftMark> | undefined, keys: (string | undefined)[]): { keys: string[]; mark?: RfpDraftMark } {
  const found = keys.filter((k): k is string => !!k && !!marks?.[k]);
  return { keys: found, mark: found.length ? marks![found[0]] : undefined };
}

/**
 * Drafted keys a closed stage hides: a pattern ending in "." takes every key
 * under it (line:brief.), any other only itself (stage:brief, never
 * stage:brief_concept).
 */
export function draftedUnder(marks: Record<string, RfpDraftMark> | undefined, patterns: string[]): string[] {
  return Object.keys(marks ?? {}).filter(k => patterns.some(p => p.endsWith(".") ? k.startsWith(p) : k === p));
}

/** True when any of the keys is still SiteWise's draft: the row wears data-drafted. */
export function useDraftedKeys(...keys: (string | undefined)[]): string[] {
  return draftedOf(useContext(RfpDraftedContext).marks, keys).keys;
}

/**
 * The note under an orange value: SiteWise's source (in full on hover, or
 * opened by a click), a second reader's doubt when there is one, and the
 * keep tick. Nothing renders when none of the keys is drafted.
 */
export function DraftedMark({ keys, count }: { keys: (string | undefined)[]; /** A closed stage: how many of its changes wait. */ count?: number }) {
  const { marks, busy, keep } = useContext(RfpDraftedContext);
  const [open, setOpen] = useState(false);
  const { keys: found, mark } = draftedOf(marks, keys);
  if (!mark) return null;
  const source = mark.source || "SiteWise";
  const what = count && count > 1 ? `${count} changes` : "this change";
  return <span className="drafted-note rfp-drafted-note" data-open={open || undefined}
    title={`Tailored by SiteWise from: ${source}.${mark.doubt ? ` Second reader: ${mark.doubt}.` : ""} Keep it with the tick, or edit it.`}>
    <button type="button" className="drafted-from rfp-drafted-from" aria-expanded={open} onClick={e => { e.stopPropagation(); setOpen(o => !o); }}>
      {count && count > 1 ? `${count} changes to check · ` : ""}{source}
    </button>
    {mark.doubt && <span className="rfp-drafted-doubt">Second reader: {mark.doubt}</span>}
    <button type="button" className="drafted-ok" disabled={busy} aria-label={`Keep ${what} (${source})`} title="It's right: keep it"
      onClick={e => { e.stopPropagation(); keep(found); }}>✓</button>
  </span>;
}

/**
 * Above the RFP while SiteWise's tailoring waits to be checked, or while a
 * Tailor run is going. Keep all and Undo all act on every orange change.
 */
export function TailorStrip({ tailor, running, busy, onKeepAll, onUndoAll }: { tailor?: RfpTailor; running: boolean; busy: boolean; onKeepAll: () => void; onUndoAll: () => void }) {
  const n = tailor?.drafted ?? 0;
  if (!n && !running) return null;
  return <p className="drafted-strip rfp-tailor-strip" role="status" aria-busy={running || undefined}>
    <IconDraft />
    {n > 0
      ? <span>Tailored to this project: {n === 1 ? "1 change" : `${n} changes`} to check, marked in orange.{running ? " Still tailoring…" : ""}</span>
      : <span>Tailoring… SiteWise is reading the project and will mark its changes in orange.</span>}
    {n > 0 && <>
      <button type="button" className="cell-link" disabled={busy} onClick={onKeepAll}>Keep all</button>
      <button type="button" className="cell-link" disabled={busy} onClick={onUndoAll}>Undo all</button>
    </>}
  </p>;
}
