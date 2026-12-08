import { RfpTransmittal } from "./RfpTransmittal";
// A consultant RFP is one report edited in place. Page one is the project,
// always open, each value edited where it prints; the other sections open
// their own controls under their heading. A check that blocks issue sits
// beside what it concerns, and the RFP closes with its Issue section.
// Project facts save to Profile, the one home every RFP reads (owner
// decision); the rest belong to this RFP. Each control writes on change
// and shows where its value came from.
import { useContext, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { DraftedMark, RfpDraftedContext } from "./RfpDrafted";
import type { ReportBlock, RfpCheck, RfpChoice, RfpControl, RfpControls } from "./reportApi";

/** A request to show a control: its key, a row to fall back to, the blocking check it answers, and a press counter. */
export type RfpFocus = { key: string; alt?: string; check?: string; n: number };
export type SettingChange = { key: string; value: unknown | null };
/** Writes one RFP setting; `many` writes several in one round trip. */
export type Write = ((key: string, value: unknown | null) => Promise<void>) & { many?: (changes: SettingChange[]) => Promise<void> };

const sourceNames: Record<string, string> = {
  user: "You", profile: "Profile", package: "Package", derived: "Profile", cost_plan: "Cost plan",
  rule: "Rule", default: "Default", boundary: "Appointment", suggested: "Suggested", assumed: "Assumed",
  unknown: "Not known", conflict: "Sources disagree", none: "Not set",
};
const groupIntro: Record<string, string> = {
  stages: "In the base fee, priced as an option, left out, or already done by others.",
  elements: "Elements priced by stage in the R1 grid.",
  allowances: "Editable quantities every firm prices. Confirm blank quantities for stages included in this appointment.",
  positions: "I included · O optional, priced on its own · X excluded, done by the party named.",
  terms: "Printed in section 6. Terms can differ for each appointment.",
  weights: "How proposals are scored. The weights must total 100%.",
};

/** The report section a control is edited under ("" when none holds it). */
export function controlSection(controls: RfpControls, key: string): string {
  if (key === "boundary:range") return "stages";
  if (key === "scale") return "positions";
  return controls.groups.find(g => g.controls.some(c => c.key === key))?.section ?? "";
}

/** Sections opened by an Edit toggle. Page one is always open; Issue is the screen's own. */
export function editableSections(controls: RfpControls): Set<string> {
  const out = new Set(controls.groups.filter(g => g.controls.length > 0).map(g => g.section));
  out.add("stages");
  out.add("role");
  // Allowance quantities and terms are edited in their tables (owner, 8 Nov 2026).
  out.delete("role"); out.delete("stages"); out.delete("positions"); out.delete("allowances"); out.delete("terms");
  out.delete("project");
  out.delete("issue");
  out.delete("issue_dates");
  return out;
}

/** Control keys a blocking check names, so their values show red where they print. */
export function blockedKeys(controls: RfpControls): Set<string> {
  const all = controls.groups.flatMap(g => g.controls);
  const out = new Set<string>();
  for (const d of controls.decisions) {
    if (d.control) out.add(d.control);
    for (const c of all) if (d.changes?.includes(c.label)) out.add(c.key);
  }
  return out;
}

/** Blocking checks listed under a section's heading; "" lists those no section holds. */
export function SectionMarkers({ controls, section, busyKey, onWrite, onJump }: { controls: RfpControls; section: string; busyKey: string; onWrite: Write; onJump: (key?: string) => void }) {
  // Allowances and terms mark a missing value on its own row, not in a banner.
  if (section === "positions" || section === "stages" || section === "allowances" || section === "terms") return null;
  const here = controls.decisions.filter(d => (d.control ? controlSection(controls, d.control) : "") === section);
  if (!here.length) return null;
  return <ul className="rfp-markers" aria-label="Blocks issue">
    {here.map(d => <li key={d.id}><strong>{d.label}.</strong> {d.text} <CheckAction check={d} controls={controls} busyKey={busyKey} onWrite={onWrite} onJump={onJump} /></li>)}
  </ul>;
}

/**
 * What a check's action does: remove a setting the rules no longer hold,
 * open Profile (a fact the RFP cannot set) or the Cost Plan (the budget),
 * or jump to the control on this page. "" when the check names no control.
 */
export type CheckGo = "remove" | "profile" | "costs" | "jump" | "";
export function checkGo(controls: RfpControls, check: RfpCheck): CheckGo {
  const key = check.control;
  if (!key) return "";
  if (check.id.startsWith("orphan:")) return "remove";
  const control = controls.groups.flatMap(g => g.controls).find(c => c.key === key);
  if (control?.home === "cost_plan") return "costs";
  if (control?.home === "link" || control?.home === "derived") return "profile";
  if (key.startsWith("fact:") && (!control || control.locked)) return "profile";
  return "jump";
}

/** Where a check's control is set, in words, for when it is not on screen. */
export function checkWhere(controls: RfpControls, check: RfpCheck): string {
  const go = checkGo(controls, check);
  if (go === "profile") return "Set it in Project Profile.";
  if (go === "costs") return "Set it in the Cost Plan.";
  const group = controls.groups.find(g => g.controls.some(c => c.key === check.control));
  return group ? `Set it under ${group.title}.` : "Set it in this RFP.";
}

/** The Issue list's id for a blocking check, so a missed jump can land on it. */
export const blockerID = (check: string) => `rfp-blocker-${check.replace(/[^a-z0-9_-]+/gi, "-")}`;

// A setting the rules no longer hold has no control to show; it is removed
// once reviewed. A fact the RFP cannot set opens Profile; any other check
// jumps to its control (Reports.tsx jump), never a dead button.
function CheckAction({ check, controls, busyKey, onWrite, onJump, label }: { check: RfpCheck; controls: RfpControls; busyKey: string; onWrite: Write; onJump: (key?: string) => void; label?: string }) {
  const go = checkGo(controls, check);
  if (!go) return null;
  if (go === "remove") return <button type="button" className="cell-link" disabled={busyKey === check.control} onClick={() => void onWrite(check.control!, null)}>Remove the old setting</button>;
  const text = go === "profile" ? "Set in Profile" : go === "costs" ? "Set in Cost Plan" : "Show";
  return <button type="button" className="cell-link" onClick={() => onJump(check.control)}>{label ?? text}</button>;
}

export function RfpSectionEditor({ controls, section, busyKey, onWrite }: { controls: RfpControls; section: string; busyKey: string; onWrite: Write }) {
  const groups = controls.groups.filter(g => g.section === section && g.controls.length > 0 && g.id !== "positions");
  return <div className="rfp-edit" role="group" aria-label={`Edit ${section}`}>
    {section === "role" && <div className="rfp-rows"><Boundary controls={controls} busy={busyKey === "boundary:range"} onWrite={onWrite} /></div>}
    {section === "stages" && <div className="rfp-rows"><Scale controls={controls} busy={busyKey === "scale"} onWrite={onWrite} /></div>}
    {groups.map(g => <div key={g.id} className="rfp-edit-group">
      {(groups.length > 1 || section === "stages" || section === "role") && <h5 className="rfp-edit-title">{g.title}{g.id === "weights" && <WeightTotal controls={g.controls} />}</h5>}
      {groups.length === 1 && g.id === "weights" && <p className="rfp-group-intro"><WeightTotal controls={g.controls} /></p>}
      {groupIntro[g.id] && <p className="rfp-group-intro">{g.id === "terms" ? "Terms for this appointment." : groupIntro[g.id]}</p>}
      <Rows controls={g.controls} busyKey={busyKey} onWrite={onWrite} />
    </div>)}
  </div>;
}

type GridCellData = { key: string; label: string; text: string; control?: string; empty?: boolean };
type GridColumnData = { title: string; cells: GridCellData[] };

/**
 * Page one: the project, as it prints, laid out like the Profile card
 * (.pf-card columns). Each value opens its control in place; a change saves
 * to Profile and every RFP that reads it.
 */
export function ProjectPage({ blocks, controls, busyKey, onWrite, onOpenTender }: { blocks: ReportBlock[]; controls: RfpControls; busyKey: string; onWrite: Write; /** The transmittal is the tender's: it changes there. */ onOpenTender?: () => void }) {
  const byKey = new Map(controls.groups.flatMap(g => g.controls).map(c => [c.key, c]));
  const project = controls.groups.find(g => g.id === "project")?.controls ?? [];
  const blocked = blockedKeys(controls);
  const block = (id: string) => blocks.find(b => b.id === id);
  const budget = block("rfp:budget");
  const sourceColumns = (block("rfp:project:grid")?.basis?.grid ?? []) as GridColumnData[];
  // A draft saved before the heads were renamed (owner, 29 Nov 2026) still
  // carries the old titles; it shows under the new ones until refreshed.
  const renamed: Record<string, string> = { "Site and planning": "Site", "The building": "Building" };
  const columns = ["Site", "Building", "Delivery"].flatMap(title => sourceColumns.filter(c => (renamed[c.title] ?? c.title) === title).map(c => ({ ...c, title })));
  // Project conditions have one answer for every consultant, so they are set
  // in Project Profile. Only a condition that blocks issue stays here, so the
  // RFP can still be finished in place. The printed RFP lists them all.
  const conditions = project.filter(c => c.key.startsWith("fact:flag.") && blocked.has(c.key));
  const parts = byKey.get("parts:affected");
  return <div className="rfp-page-one">
    <div className="pf-card pf-titleblock pf-paired rfp-grid">
      {columns.map(col => <GridColumn key={col.title} column={col.title === "Delivery" ? { ...col, cells: [...col.cells, { key: "budget", label: "Construction budget", text: budget?.text || "—", control: "fact:budget" }] } : col} byKey={byKey} busyKey={busyKey} blocked={blocked} onWrite={onWrite} />)}
    </div>
    {parts && <ControlRow control={parts} busy={busyKey === parts.key} blocked={blocked.has(parts.key)} showSource={false} onWrite={onWrite} />}
    {conditions.length > 0 && <div className="rfp-conditions" role="group" aria-label="Project conditions">
      <h4>Project conditions</h4>
      <p className="rfp-conditions-help">Needed before issue. Changes save to Project Profile, where the other conditions are set, and apply to every RFP.</p>
      <div className="rfp-conditions-grid">{conditions.map(c => <ControlRow key={c.key} control={c} busy={busyKey === c.key} blocked={blocked.has(c.key)} showSource={false} onWrite={onWrite} />)}</div>
    </div>}
    {/* Drafts saved before the transmittal had its own section keep it here until refreshed. */}
    {block("rfp:project:information") && <RfpTransmittal block={block("rfp:project:information")} busy={!!busyKey} onChangeOnTender={onOpenTender} />}
  </div>;
}

function GridColumn({ column, byKey, busyKey, blocked, onWrite }: { column: GridColumnData; byKey: Map<string, RfpControl>; busyKey: string; blocked: Set<string>; onWrite: Write }) {
  // The Profile's title-block column and head, so the two cannot drift.
  return <div className="pf-tb-col" role="group" aria-label={column.title}>
    <h4 className="pf-tb-head">{column.title}</h4>
    {column.cells.map(c => <GridValue key={c.key} label={c.label} text={c.empty ? "—" : c.text} control={c.control ? byKey.get(c.control) : undefined} busy={!!c.control && busyKey === c.control} blocked={!!c.control && blocked.has(c.control)} onWrite={onWrite} />)}
  </div>;
}

// Grid values with a unit print it after the field, as Profile does.
const gridUnits: Record<string, string> = { "fact:site_area": "m²", "fact:gfa": "m²" };

/**
 * A value cell that edits as Profile and Cost Plan cells do (owner, 8 Nov
 * 2026): the field is always in place, so clicking it changes the style and
 * never the cell's size. A value with no home the RFP can write (building,
 * budget, storeys) is plain text; its tooltip says where it changes.
 */
function GridValue({ label, text, control, busy, blocked, onWrite }: { label: string; text: string; control?: RfpControl; busy: boolean; blocked: boolean; onWrite: Write }) {
  const editable = !!control && !control.locked && ["choice", "text", "number"].includes(control.kind);
  const id = `rfp-cell-${(control?.key ?? label).replace(/[^a-z0-9]+/gi, "-")}`;
  const where = control?.help || (editable ? "" : "Change this in Project Profile.");
  return <div className="pf-row rfp-cell-row" data-control={control?.key} data-blocked={blocked || undefined} aria-busy={busy || undefined}>
    {editable ? <label className="pf-label" htmlFor={id}>{label}</label> : <span className="pf-label">{label}</span>}
    <div className="pf-value" title={where || undefined}>
      {editable ? <GridField control={control!} id={id} busy={busy} onWrite={onWrite} /> : <span className="rfp-cell-text">{text}</span>}
    </div>
  </div>;
}

function GridField({ control: c, id, busy, onWrite }: { control: RfpControl; id: string; busy: boolean; onWrite: Write }) {
  const value = c.value === null || c.value === undefined ? "" : String(c.value);
  const [draft, setDraft] = useState(value);
  useEffect(() => setDraft(value), [value]);
  if (c.kind === "choice") {
    return <select id={id} className="select pf-control" value={value} disabled={busy} onChange={e => void onWrite(c.key, e.target.value || "unknown")}>
      <option value="">—</option>
      {(c.options ?? []).map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
    </select>;
  }
  // Typed text commits on blur or Enter, so a half-typed value is never saved.
  const commit = (e?: FormEvent) => { e?.preventDefault(); if (draft.trim() !== value) void onWrite(c.key, draft.trim() === "" ? null : draft.trim()); };
  const unit = gridUnits[c.key];
  return <form className="pf-inline" onSubmit={commit}>
    <input id={id} className="input pf-control" inputMode={c.kind === "number" ? "decimal" : undefined} value={draft} placeholder="—" disabled={busy} onChange={e => setDraft(e.target.value)} onBlur={() => commit()} />
    {unit && <span className="pf-unit">{unit}</span>}
  </form>;
}

/**
 * The RFP's closing section, on screen only: what still blocks issue, the
 * issue details, the advisory checks and the issue form itself.
 */
export function RfpIssue({ controls, busyKey, onWrite, onJump, missed, children, onOpenTender }: { controls: RfpControls; busyKey: string; onWrite: Write; onJump: (key?: string) => void; /** A blocking check whose control a jump did not find on the page. */ missed?: string; children: ReactNode;
  /** The package's Tender page, where it is sent (and where an own document tenders it now). */ onOpenTender?: () => void }) {
  const n = controls.decisions.length;
  const draftRules = controls.status !== "reviewed";
  const issue: RfpControl[] = [];
  const blocked = blockedKeys(controls);
  const advisory = controls.checks.filter(c => !c.blocking);
  return <section className="report-section rfp-issue" aria-labelledby="rs-issue">
    <div className="report-section-head section-band">
      <h3 id="rs-issue">Finalise</h3>
      <p className="rfp-status" role="status">{n ? `${n} ${n === 1 ? "item blocks" : "items block"} finalising` : draftRules ? "Choices complete" : "Ready to finalise"}
        {n > 0 && checkGo(controls, controls.decisions[0]) && <> · <CheckAction check={controls.decisions[0]} controls={controls} busyKey={busyKey} onWrite={onWrite} onJump={onJump} label={checkGo(controls, controls.decisions[0]) === "jump" ? "Show first" : undefined} /></>}</p>
    </div>
    {draftRules && <p className="rfp-rules-note">The {controls.title.toLowerCase()} rules are a draft. You can prepare and edit this RFP; finalising stays blocked until the owner marks the rules reviewed. To tender now, use your own document on the tender page.{onOpenTender && <> <button type="button" className="cell-link" onClick={onOpenTender}>Open the tender</button></>}</p>}
    {/* Every blocking item, wherever its control sits, each with an action
        that goes there (owner, 28 Nov 2026: the count alone hid them). */}
    {n > 0 && <ul className="rfp-markers rfp-blockers" aria-label="Blocks issue">
      {controls.decisions.map(d => <li key={d.id} id={blockerID(d.id)} data-check={d.id} data-missed={missed === d.id || undefined}>
        <strong>{d.label}.</strong> {d.text} <CheckAction check={d} controls={controls} busyKey={busyKey} onWrite={onWrite} onJump={onJump} />
        {missed === d.id && <span className="rfp-why" role="status">Not shown on this page. {checkWhere(controls, d)}</span>}
      </li>)}
    </ul>}
    {issue.length > 0 && <div className="rfp-issue-grid" role="group" aria-label="Issue details">
      {issue.map(c => <ControlRow key={c.key} control={c} busy={busyKey === c.key} blocked={blocked.has(c.key)} onWrite={onWrite} />)}
    </div>}
    {advisory.length > 0 && <details className="rfp-advisory">
      <summary><strong>Other checks</strong> <span className="rfp-count">{advisory.length}</span></summary>
      <p className="rfp-group-intro">Issue is not blocked by these; review them before you send.</p>
      <ul>{advisory.map(c => <li key={c.id}><strong>{c.label}.</strong> {c.text} <CheckAction check={c} controls={controls} busyKey={busyKey} onWrite={onWrite} onJump={onJump} /></li>)}</ul>
    </details>}
    {children}
  </section>;
}

export function RfpReleaseDates({ controls, busyKey, onWrite }: { controls: RfpControls; busyKey: string; onWrite: Write }) {
  const dates = controls.groups.find(g => g.id === "issue")?.controls ?? [];
  return <div className="rfp-release-dates" role="group" aria-label={controls.kind === "works" ? "Tender dates" : "Proposal dates"}>
    {dates.map(c => <ControlRow key={c.key} control={c} busy={!!busyKey} onWrite={onWrite} />)}
  </div>;
}


function Boundary({ controls, busy, onWrite }: { controls: RfpControls; busy: boolean; onWrite: Write }) {
  const b = controls.boundary;
  const [start, setStart] = useState(b.start);
  const [end, setEnd] = useState(b.end);
  useEffect(() => { setStart(b.start); setEnd(b.end); }, [b.start, b.end]);
  const order = (key: string) => b.stages.findIndex(s => s.value === key);
  const changed = start !== b.start || end !== b.end;
  const valid = order(start) <= order(end);
  const drafted = !!useContext(RfpDraftedContext).marks["boundary:range"];
  return <div className="rfp-row rfp-boundary" data-control="boundary:range" data-drafted={drafted || undefined}>
    <span className="rfp-label">This appointment buys</span>
    <div className="rfp-value">
      <label className="sr-only" htmlFor="rfp-boundary-start">First stage</label>
      <select id="rfp-boundary-start" className="select rfp-control" value={start} disabled={busy} onChange={e => setStart(e.target.value)}>{b.stages.map(s => <option key={s.value} value={s.value}>{s.label}</option>)}</select>
      <span className="muted">to</span>
      <label className="sr-only" htmlFor="rfp-boundary-end">Last stage</label>
      <select id="rfp-boundary-end" className="select rfp-control" value={end} disabled={busy} onChange={e => setEnd(e.target.value)}>{b.stages.map(s => <option key={s.value} value={s.value}>{s.label}</option>)}</select>
      {(changed || !b.confirmed) && <button type="button" className="btn btn-small btn-primary" disabled={busy || !valid} onClick={() => void onWrite("boundary:range", { start, end })}>{b.confirmed ? "Save" : "Confirm"}</button>}
      <Source source={b.confirmed ? "user" : "suggested"} />
      {b.set && !changed && <button type="button" className="cell-link" disabled={busy} onClick={() => void onWrite("boundary:range", null)}>Reset</button>}
      {!valid && <span className="rfp-why rfp-invalid">The first stage must come before the last.</span>}
      <span className="rfp-why">Stages after the last one that apply are priced as options.</span>
      <DraftedMark keys={["boundary:range"]} />
    </div>
  </div>;
}

export function Scale({ controls, busy, onWrite }: { controls: RfpControls; busy: boolean; onWrite: Write }) {
  const s = controls.scale;
  const drafted = !!useContext(RfpDraftedContext).marks.scale;
  return <div className="rfp-row" data-control="scale" data-drafted={drafted || undefined}>
    <span className="rfp-label" id="rfp-scale-label">Service level</span>
    <div className="rfp-value">
      <Segment name="scale" labelledBy="rfp-scale-label" value={s.value} disabled={busy} options={[{ value: "simple", label: "Simple" }, { value: "complex", label: "Complex" }]} onChange={v => void onWrite("scale", v)} />
      <Source source={s.set ? "user" : s.source} />
      {s.set && <button type="button" className="cell-link" disabled={busy} onClick={() => void onWrite("scale", null)}>Reset</button>}
      <span className="rfp-why">{s.why}. Sets renders, model detail and similar service levels; technical scope follows the project's facts.</span>
      <DraftedMark keys={["scale"]} />
    </div>
  </div>;
}

function Rows({ controls, busyKey, onWrite }: { controls: RfpControl[]; busyKey: string; onWrite: Write }) {
  if (!controls.length) return <p className="rfp-group-intro">Nothing to set for this RFP.</p>;
  return <div className="rfp-rows">{controls.map(c => <ControlRow key={c.key} control={c} busy={busyKey === c.key} onWrite={onWrite} />)}</div>;
}

export function ControlRow({ control: c, busy, blocked, onWrite, showSource = true }: { control: RfpControl; busy: boolean; blocked?: boolean; onWrite: Write; showSource?: boolean }) {
  const id = `rfp-${c.key.replace(/[^a-z0-9]+/gi, "-")}`;
  const labelID = `${id}-label`;
  const drafted = !!useContext(RfpDraftedContext).marks[c.key];
  return <div className="rfp-row" data-control={c.key} data-kind={c.kind} data-blocked={blocked || undefined} data-drafted={drafted || undefined} aria-busy={busy || undefined}>
    {c.kind === "tristate" || c.kind === "position" || c.kind === "parts"
      ? <span className="rfp-label" id={labelID}>{c.label}</span>
      : <label className="rfp-label" htmlFor={id}>{c.label}</label>}
    <div className="rfp-value">
      <Control control={c} id={id} labelID={labelID} busy={busy || (!!c.locked && c.kind !== "stage")} onWrite={onWrite} />
      {showSource && <Source source={c.set ? "user" : c.source} />}
      {c.set && <button type="button" className="cell-link" disabled={busy} onClick={() => void onWrite(c.key, null)}>Reset</button>}
      {c.kind === "position" && c.value === "X" && c.party && <span className="rfp-why">Done by {c.party}.</span>}
      {c.why && c.kind !== "position" && <span className="rfp-why">{c.why}</span>}
      {c.why && c.kind === "position" && c.value !== "X" && <span className="rfp-why">{c.why}</span>}
      {c.kind === "count" && c.owner === "consultant" && <span className="rfp-why">The consultant proposes this one in R2.</span>}
      {c.help && <span className="rfp-why">{c.help}</span>}
      <DraftedMark keys={[c.key]} />
    </div>
  </div>;
}

function Control({ control: c, id, labelID, busy, onWrite }: { control: RfpControl; id: string; labelID: string; busy: boolean; onWrite: Write }) {
  const value = c.value === null || c.value === undefined ? "" : String(c.value);
  switch (c.kind) {
    case "choice":
      return <select id={id} className="select rfp-control" value={value} disabled={busy} onChange={e => e.target.value ? void onWrite(c.key, e.target.value) : void onWrite(c.key, "unknown")}>
        {c.key !== "scale" && <option value="">Not established</option>}
        {(c.options ?? []).map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>;
    case "stage":
    case "element":
      return <select id={id} className="select rfp-control" value={value} disabled={busy || c.locked} onChange={e => void onWrite(c.key, e.target.value)}>
        {value === "ask" && <option value="ask" disabled>To confirm</option>}
        {(c.options ?? []).map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>;
    case "tristate":
      return <Segment name={id} labelledBy={labelID} value={value || (c.source === "conflict" ? "" : "unknown")} disabled={busy} options={c.options ?? []} onChange={v => void onWrite(c.key, v)} />;
    case "position":
      return <Segment name={id} labelledBy={labelID} value={value} disabled={busy} options={(c.options ?? []).map(o => ({ value: o.value, label: o.value, title: `${c.label}: ${o.label.toLowerCase()}` }))} onChange={v => void onWrite(c.key, v)} />;
    case "parts":
      return <Parts control={c} labelID={labelID} busy={busy} onWrite={onWrite} />;
    case "weight":
      return <Typed id={id} value={value} busy={busy} inputMode="numeric" width="narrow" pattern="[0-9]*" onCommit={v => void onWrite(c.key, Number(v))} />;
    case "count":
      return <Typed id={id} value={value} busy={busy} inputMode="numeric" width="narrow" pattern="[0-9]*" onCommit={v => v === "" ? (c.set ? void onWrite(c.key, null) : undefined) : void onWrite(c.key, v)} />;
    case "date":
      return <Typed id={id} value={value} busy={busy} type="date" onCommit={v => void onWrite(c.key, v === "" ? null : v)} />;
    case "number":
    case "money":
      return <Typed id={id} value={value} busy={busy} inputMode="decimal" onCommit={v => void onWrite(c.key, v === "" ? null : v)} />;
    default:
      return <Typed id={id} value={value} busy={busy} onCommit={v => void onWrite(c.key, v === "" ? null : v)} />;
  }
}

// Typed text commits on blur or Enter, so a half-typed value is never saved.
function Typed({ id, value, busy, type = "text", inputMode, pattern, width, onCommit }: { id: string; value: string; busy: boolean; type?: string; inputMode?: "numeric" | "decimal"; pattern?: string; width?: "narrow"; onCommit: (v: string) => void }) {
  const [draft, setDraft] = useState(value);
  useEffect(() => setDraft(value), [value]);
  const commit = (e?: FormEvent) => { e?.preventDefault(); if (draft.trim() !== value) onCommit(draft.trim()); };
  return <form className="rfp-inline" onSubmit={commit}>
    <input id={id} className={`input rfp-control${width === "narrow" ? " rfp-narrow" : ""}`} type={type} inputMode={inputMode} pattern={pattern} value={draft} disabled={busy} onChange={e => setDraft(e.target.value)} onBlur={() => commit()} />
  </form>;
}

// The choice shows at once while it saves; the saved view then confirms it,
// or a failed save puts the previous choice back.
function Segment({ name, labelledBy, value, disabled, options, onChange }: { name: string; labelledBy: string; value: string; disabled: boolean; options: (RfpChoice & { title?: string })[]; onChange: (v: string) => void }) {
  const [pending, setPending] = useState<string | null>(null);
  useEffect(() => setPending(null), [value]);
  useEffect(() => { if (!disabled) setPending(null); }, [disabled]);
  const shown = pending ?? value;
  return <div className="rfp-segment" role="radiogroup" aria-labelledby={labelledBy}>
    {options.map(o => <label key={o.value} className="rfp-segment-option" title={o.title}>
      <input type="radio" name={name} value={o.value} checked={shown === o.value} disabled={disabled} onChange={() => { setPending(o.value); onChange(o.value); }} aria-label={o.title} />
      <span>{o.label}</span>
    </label>)}
  </div>;
}

function Parts({ control: c, labelID, busy, onWrite }: { control: RfpControl; labelID: string; busy: boolean; onWrite: Write }) {
  const selected = Array.isArray(c.value) ? c.value as string[] : [];
  const toggle = (id: string, on: boolean) => {
    const next = on ? [...selected, id] : selected.filter(s => s !== id);
    if (next.length) void onWrite(c.key, next);
  };
  return <fieldset className="rfp-parts" aria-labelledby={labelID}>
    {(c.options ?? []).map(o => <label key={o.value}><input type="checkbox" checked={selected.includes(o.value)} disabled={busy || (selected.length === 1 && selected.includes(o.value))} onChange={e => toggle(o.value, e.target.checked)} /> {o.label}</label>)}
  </fieldset>;
}

function Source({ source }: { source: string }) {
  return <span className="rfp-source" data-source={source}>{sourceNames[source] ?? source}</span>;
}

function WeightTotal({ controls }: { controls: RfpControl[] }) {
  const total = controls.filter(c => c.kind === "weight").reduce((sum, c) => sum + Number(c.value ?? 0), 0);
  return <span className={total === 100 ? "rfp-count" : "rfp-count rfp-count-alert"}>Weights {total}%</span>;
}
