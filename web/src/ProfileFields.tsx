// One profile value on one line: label, control, then how it was decided
// (mark, sources, conflict picks, reset). The Project card and every system
// pane use the same row so a value reads the same wherever it sits.

import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { IconCheck, IconConfirmed, IconNotChecked, IconYou } from "./icons";
import type { Cell, Profile, ProfileField } from "./profileApi";
import { PendingCount, RevisionMark } from "./RunMarks";

export type Setter = (key: string, body: { part_id?: string; value?: string | null; note?: string; reset?: boolean }) => void;

const ASSERTIONS: Record<string, string> = {
  stated: "Stated",
  required: "Required",
  allowance: "Allowance",
};

const REASONS: Record<string, string> = {
  unreviewed: "Awaiting owner review of the rule and table",
  pending: "Pending: table not verified",
  missing_evidence: "Needs stated inputs",
  conflict: "Inputs disagree",
  mixed_scope: "Inputs belong to different parts",
  no_row: "No table row for these inputs",
  not_built: "Not built yet",
};

export function Mark({ cell }: { cell: Cell }) {
  switch (cell.band) {
    case "user":
      return (
        <span className="pf-mark" data-band="user" title="Set by you">
          <IconYou />
          <span className="sr-only">Set by you</span>
        </span>
      );
    case "green":
      return (
        <span className="pf-mark" data-band="green" title="From the documents">
          <IconConfirmed />
          <span className="sr-only">From the documents</span>
        </span>
      );
    case "amber":
      // A Jev reading shows only its source count: the owner found the
      // check mark added friction without an action to take.
      return null;
    case "red":
      return (
        <span className="pf-mark" data-band="red" title={cell.tenders === "differ" ? "Tenderers differ" : "Sources differ"}>
          <IconCheck />
          <span className="pf-mark-text">{cell.tenders === "differ" ? "Tenderers differ" : "Sources differ"}</span>
        </span>
      );
    case "suggested":
      return (
        <span className="pf-mark" data-band="suggested" title="Typical for this building type; not read from a document">
          <span className="pf-mark-text">Typical</span>
        </span>
      );
    case "unchecked":
      return (
        <span className="pf-mark" data-band="unchecked" title="Not checked: Jev didn't answer in time">
          <IconNotChecked />
          <span className="sr-only">Not checked</span>
        </span>
      );
    case "blank":
      return cell.sources.length > 0 ? (
        <span className="pf-mark" data-band="blank" title="Read, but not sure enough to fill in">
          <span className="pf-mark-text">Not sure</span>
        </span>
      ) : null;
    default:
      return null;
  }
}

/** How a value was decided, in words: a card row's tooltip now that its marks are gone. */
export function originWords(cell: Cell): string {
  const said: Record<string, string> = {
    user: "Set by you",
    estimate: "Estimate from chat, to check: edit it, or confirm it from the line's menu",
    green: "From the documents",
    amber: "Picked by Jev from the documents",
    red: cell.tenders === "differ" ? "Tenderers differ" : "Sources differ",
    suggested: "Typical for this building",
    unchecked: "Not checked: Jev didn't answer in time",
    blank: "Read, but not sure enough to fill in",
  };
  const how = said[cell.band] ?? "";
  const n = cell.sources.length;
  const count = n > 0 ? `${n} source${n === 1 ? "" : "s"}` : "";
  return [how, count].filter(Boolean).join(" · ");
}

/** A popup in a <details>: clicking anywhere outside it, or Escape, closes it. */
function useDismiss() {
  const ref = useRef<HTMLDetailsElement>(null);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    const close = () => {
      if (ref.current) ref.current.open = false;
    };
    const onDown = (e: PointerEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) close();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);
  return { ref, onToggle: (e: { currentTarget: HTMLDetailsElement }) => setOpen(e.currentTarget.open) };
}

export function Sources({ cell, onJump }: { cell: Cell; onJump: (id: string) => void }) {
  const { ref, onToggle } = useDismiss();
  if (cell.sources.length === 0) return null;
  return (
    <details className="pf-sources" ref={ref} onToggle={onToggle}>
      <summary title={`${cell.sources.length} source passage${cell.sources.length === 1 ? "" : "s"}`} aria-label={`${cell.sources.length} source${cell.sources.length === 1 ? "" : "s"}`}>
        {cell.sources.length}
      </summary>
      <ul>
        {cell.sources.map((s, i) => (
          <li key={i}>
            {s.excerpt ? <q>{s.excerpt}</q> : <span className="muted">No excerpt</span>}{" "}
            <button type="button" className="cell-link" onClick={() => onJump(s.document_id)}>
              Show in register
            </button>
          </li>
        ))}
      </ul>
    </details>
  );
}

export function Conflict({ cell, onPick }: { cell: Cell; onPick: (v: string) => void }) {
  // Amber with alternatives: a lopsided choice settled on its leader; the
  // dissenting values stay one click away.
  if ((cell.band !== "red" && cell.band !== "amber") || cell.alternatives.length === 0) return null;
  return (
    <span className="pf-alts">
      {cell.alternatives.map((a) => (
        <button type="button" className="btn btn-small" key={a.value} onClick={() => onPick(a.value)}>
          Use {a.value} ({a.sources.length})
        </button>
      ))}
    </span>
  );
}

/**
 * The same picks folded behind a small "+n" beside the sources, so a card row
 * keeps one height (owner direction, 7 Nov 2026). A click anywhere else
 * closes it (owner, 29 Nov 2026).
 */
export function ConflictPop({ cell, onPick }: { cell: Cell; onPick: (v: string) => void }) {
  const { ref, onToggle } = useDismiss();
  if ((cell.band !== "red" && cell.band !== "amber") || cell.alternatives.length === 0) return null;
  const n = cell.alternatives.length;
  return (
    <details className="pf-alts-pop" ref={ref} onToggle={onToggle}>
      <summary title={`${n} other reading${n === 1 ? "" : "s"}`} aria-label={`${n} other reading${n === 1 ? "" : "s"}`}>+{n}</summary>
      <span className="pf-alts">
        {cell.alternatives.map((a) => (
          <button type="button" className="btn btn-small" key={a.value} onClick={() => { if (ref.current) ref.current.open = false; onPick(a.value); }}>
            Use {a.value} ({a.sources.length})
          </button>
        ))}
      </span>
    </details>
  );
}

/** Hands a value back to the documents; an icon so the row stays one line. */
export function ResetButton({ onClick }: { onClick: () => void }) {
  return (
    <button type="button" className="pf-reset" aria-label="Reset" title="Reset: use what the documents say" onClick={onClick}>
      ↺
    </button>
  );
}

export function FieldRow({
  field,
  onSet,
  onJump,
  parts,
  compact,
  stacked,
  paired,
  changed,
  pending,
}: {
  field: ProfileField;
  onSet: Setter;
  onJump: (id: string) => void;
  parts?: Profile["parts"];
  /** A card cell: no "usually in" hint beside the value. */
  compact?: boolean;
  /** Label above the value, how it was decided at the label's end. */
  stacked?: boolean;
  /** Label | value | how it was decided, on one line as RFP page one reads. */
  paired?: boolean;
  /** What the last update changed here: the revision mark's tooltip. */
  changed?: string;
  /** Passages read for this field during an update, not yet committed. */
  pending?: number;
}) {
  const [draft, setDraft] = useState(field.value);
  const dirty = useRef(false);
  useEffect(() => {
    // A streamed reading must not discard a correction being typed or retried.
    if (!dirty.current || field.value === draft) {
      dirty.current = false;
      setDraft(field.value);
    }
  }, [field.value, draft]);
  const id = `pf-${field.key}-${field.part_id}`;
  const part = parts && parts.length > 1 ? parts.find((p) => p.id === field.part_id) : undefined;
  const label = part && part.kind !== "whole" ? `${field.label} · ${part.label}` : field.label;
  const write = (value: string) =>
    value === "" ? onSet(field.key, { part_id: field.part_id, reset: true }) : onSet(field.key, { part_id: field.part_id, value });
  const derived = field.derived;
  const hint = !field.value && !derived && field.band !== "user" && field.stated_in && field.stated_in.length > 0
    ? `Usually in: ${field.stated_in.join(", ")}` : "";

  let control;
  if (derived) {
    control = (
      <span className="pf-derived">
        {field.value ? `${field.value}${field.unit ? ` ${field.unit}` : ""}` : REASONS[derived.reason ?? ""] ?? "Unknown"}
      </span>
    );
  } else if (field.kind === "choice" && field.options && field.options.length > 0) {
    control = (
      <select id={id} className="select pf-control" value={field.value} onChange={(e) => write(e.target.value)} title={compact ? hint || undefined : undefined}>
        <option value="">{stacked ? "Unknown" : "—"}</option>
        {field.options.map((o) => (
          <option key={o.id} value={o.id}>
            {o.label}
          </option>
        ))}
      </select>
    );
  } else {
    const commit = (e?: FormEvent) => {
      e?.preventDefault();
      if (draft.trim() !== field.value) write(draft.trim());
    };
    control = (
      <form onSubmit={commit} className="pf-inline">
        <input
          id={id}
          className="input pf-control"
          inputMode={field.kind === "number" ? "decimal" : undefined}
          value={draft}
          placeholder={field.kind === "multi" ? "e.g. 2, 6" : field.typical && !field.value ? field.typical : compact && hint ? hint : undefined}
          onChange={(e) => { dirty.current = true; setDraft(e.target.value); }}
          onBlur={() => commit()}
        />
        {field.unit && <span className="pf-unit">{field.unit === "m2" ? "m²" : field.unit}</span>}
      </form>
    );
  }

  const why = (
    <span className="pf-why">
      {field.assertion && ASSERTIONS[field.assertion] && (
        <span className="pf-assert" data-assertion={field.assertion}>
          {ASSERTIONS[field.assertion]}
        </span>
      )}
      <Mark cell={field} />
      <Sources cell={field} onJump={onJump} />
      {pending ? <PendingCount n={pending} /> : null}
      {field.band === "user" && <ResetButton onClick={() => onSet(field.key, { part_id: field.part_id, reset: true })} />}
    </span>
  );
  const pick = (v: string) => onSet(field.key, { part_id: field.part_id, value: v });
  // Every row variant: found by its key for the update's marks and motion.
  const tag = { "data-key": field.key, "data-part": field.part_id, "data-changed": changed ? "true" : undefined };
  const rev = changed ? <RevisionMark text={changed} /> : null;

  if (paired) {
    // A value cut short on one line reads in full on hover, with how it was
    // decided. The card shows no mark, pencil or reset (owner, 29 Nov 2026):
    // only "+n" stays in view, and the sources appear on hover. Clearing the
    // value hands it back to the documents.
    const shown = field.value ? `${field.options?.find((o) => o.id === field.value)?.label ?? field.value}${field.unit ? ` ${field.unit === "m2" ? "m²" : field.unit}` : ""}` : undefined;
    const origin = field.value ? originWords(field) : "";
    const tip = [shown, origin].filter(Boolean).join("\n") || undefined;
    return (
      <div className="pf-row pf-pair" data-band={field.band || undefined} {...tag}>
        {rev}
        <div className="pf-pair-head">
          <label htmlFor={derived ? undefined : id} className="pf-label" title={label}>
            {label}
          </label>
          <span className="pf-pair-why">
            <span className="pf-why">
              {field.assertion && ASSERTIONS[field.assertion] && (
                <span className="pf-assert" data-assertion={field.assertion}>
                  {ASSERTIONS[field.assertion]}
                </span>
              )}
              <Sources cell={field} onJump={onJump} />
              {pending ? <PendingCount n={pending} /> : null}
            </span>
            <ConflictPop cell={field} onPick={pick} />
          </span>
        </div>
        <div className="pf-value" title={tip}>
          {control}
        </div>
      </div>
    );
  }

  if (stacked) {
    return (
      <div className="pf-row pf-stack" data-band={field.band || undefined} {...tag}>
        {rev}
        <div className="pf-stack-head">
          <label htmlFor={derived ? undefined : id} className="pf-label">
            {label}
          </label>
          {why}
        </div>
        {control}
        <Conflict cell={field} onPick={pick} />
      </div>
    );
  }

  return (
    <div className="pf-row" data-band={field.band || undefined} {...tag}>
      {rev}
      <label htmlFor={derived ? undefined : id} className="pf-label">
        {label}
      </label>
      <div className="pf-value">
        <span className="pf-main">
          {control}
          {why}
        </span>
        <Conflict cell={field} onPick={pick} />
        {!compact && hint && <span className="pf-hint">{hint}</span>}
      </div>
    </div>
  );
}

/**
 * A choice with every option in view: chips for class and work type, a list
 * for subclass. Seeing what the project is not is part of reading what it is.
 * Native radios keep arrow-key movement; the chosen option carries the band.
 */
export function ChoiceGroup({
  field,
  variant,
  title,
  onSet,
  onJump,
}: {
  field: ProfileField;
  variant: "chips" | "list";
  title: string;
  onSet: Setter;
  onJump: (id: string) => void;
}) {
  const name = `pf-${field.key}-${field.part_id}`;
  return (
    <div className={`pf-choice pf-choice-${variant}`} data-band={field.band || undefined} role="radiogroup" aria-label={field.label}>
      <div className="pf-stack-head">
        <span className="pf-rule">{title}</span>
        <span className="pf-why">
          <Mark cell={field} />
          <Sources cell={field} onJump={onJump} />
          {field.band === "user" && <ResetButton onClick={() => onSet(field.key, { part_id: field.part_id, reset: true })} />}
        </span>
      </div>
      <div className="pf-options">
        {(field.options ?? []).map((o) => {
          const on = field.value === o.id;
          return (
            <label key={o.id} className="pf-option" data-on={on || undefined} data-band={on ? field.band || undefined : undefined}>
              <input type="radio" name={name} value={o.id} checked={on} onChange={() => onSet(field.key, { part_id: field.part_id, value: o.id })} />
              {on && <svg className="choice-check" viewBox="0 0 16 16" aria-hidden="true"><path d="m3 8 3 3 7-7" fill="none" stroke="currentColor" strokeWidth="2" /></svg>}
              <span>{o.label}</span>
            </label>
          );
        })}
      </div>
      <Conflict cell={field} onPick={(v) => onSet(field.key, { part_id: field.part_id, value: v })} />
    </div>
  );
}

/**
 * Fields with no answer, folded into one line. A long tail of unknowns stays
 * reachable without pushing the answered fields apart; a conflict is never
 * folded (callers pass only blank, non-red fields).
 */
export function NotYetKnown({ fields, render, className }: { fields: ProfileField[]; render: (f: ProfileField) => ReactNode; className?: string }) {
  const [open, setOpen] = useState(false);
  if (fields.length === 0) return null;
  return (
    <>
      {open && fields.map(render)}
      <button type="button" className={`cell-link pf-unknown-toggle ${className ?? ""}`} aria-expanded={open} onClick={() => setOpen(!open)}>
        {open ? "Hide those not yet known" : `${fields.length} not yet known`}
      </button>
    </>
  );
}

/** Blank and not in conflict: what NotYetKnown folds away. */
export const unanswered = (f: ProfileField) => f.value === "" && f.band !== "red" && !f.derived;
