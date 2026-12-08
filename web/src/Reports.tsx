import { IconDownload, IconDraft, IconPrint, IconResponseForm } from "./icons";
import { BackButton, MoreMenu, UpdateButton } from "./PageActions";
import { PanelHead } from "./PanelHead";
import { RfpTransmittal, type TransmittalSelection } from "./RfpTransmittal";
import { Pending } from "./Activity";
// One report, full width, opened from a Procurement row. Sources open beside
// the value; edits stay visibly protected. Assembly and last-completed consent
// remain separate actions.
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError } from "./api";
import { reportApi, type ReportView, type ReportReference, type ReportBlock, type PageFit, type RfpControls, type RfpGroupMember } from "./reportApi";
import { submissionApi } from "./submissionApi";
import { registerDialog } from "./chatView";
import { RfpStages } from "./PackageStages";
import { ProjectPage, RfpReleaseDates, RfpIssue, RfpSectionEditor, SectionMarkers, blockerID, checkGo, controlSection, editableSections, type RfpFocus, type SettingChange, type Write } from "./RfpEditor";
import { motionAllowed } from "./ink";
import "./reports.css";
import { ConfirmDialog } from "./ConfirmDialog";
import { dialogOf } from "./chatView";
import { InlineText } from "./InlineText";
import { RfpScopePosition } from "./RfpScopePosition";
import { RfpScopeTable, scopeTable } from "./RfpScopeTable";
import { RfpAllowanceTable, allowanceTable } from "./RfpAllowanceTable";
import { AGREEMENT_BLOCK, RfpTermsTable } from "./RfpTerms";
import { ReportTable, type RowChange } from "./ReportTable";
import { RfpDraftedContext, TailorStrip, type DraftedState } from "./RfpDrafted";
import { refusalWords, runsApi, tailoringRun, type WorkRun } from "./runsApi";
import { useChatState } from "./chatBrief";

function localDate() { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,"0")}-${String(d.getDate()).padStart(2,"0")}`; }
const referenceNames = { E: "Evidence", U: "User input", C: "Calculation", A: "Assumption" };
export function Reports({ reportId, tick, onBack, onSignedOut, transmittal, backTo = "Procurement", onOpenProfile, onOpenCostPlan, onOpenTender }: { transmittal?: TransmittalSelection; reportId: string; tick: number; /** Absent when the report is a view of its own (the project report). */ onBack?: () => void; onSignedOut: () => void; backTo?: string; /** Where a check on a fact the RFP cannot set goes. */ onOpenProfile?: () => void; onOpenCostPlan?: () => void;
  /** Opens the package's Tender page: an RFP's transmittal, dates and send are the tender's (tender assembly 4.3). */ onOpenTender?: (pkg: string) => void }) {
  const [issueDate, setIssueDate] = useState(localDate);
  // null until the user ticks or clears it: a consultant RFP prints the
  // budget by default (owner decision, 13 October 2026); a tender to
  // contractors and the PMP do not.
  const [discloseChoice, setDiscloseBudget] = useState<boolean | null>(null);
  const [acceptStale, setAcceptStale] = useState(false);
  const [staleReason, setStaleReason] = useState("");
  const [issuing, setIssuing] = useState(false);
  const [issueVersion, setIssueVersion] = useState(0);
  useEffect(() => { setIssuing(false); setIssueVersion(0); setIssueDate(localDate()); setDiscloseBudget(null); setAcceptStale(false); setStaleReason(""); }, [reportId]);
  const [view, setView] = useState<ReportView | null>(null);
  const formatRefreshed = useRef("");
  // The transmittal is the tender's now (tender assembly 4.3), so opening an
  // RFP no longer selects its documents in the repository.
  const discloseBudget = () => discloseChoice ?? view?.report.kind === "rfp";
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  // The code of the error shown, when it has an action of its own (Open the tender).
  const [errorCode, setErrorCode] = useState("");
  const [editor, setEditor] = useState<{ target: string; text: string; version: number } | null>(null);
  const [editConflict, setEditConflict] = useState(false);
  const [latest, setLatest] = useState<ReportView | null>(null);
	const [resetTarget, setResetTarget] = useState<{ id: string; missing: boolean; version: number } | null>(null);
  const [reload, setReload] = useState(0);
  const [busyKey, setBusyKey] = useState("");
  // RFP sections whose controls are open under their heading, and a control
  // to focus once its section (or its stage in the scope table) has
  // rendered. n makes a second press of the same item a new request.
  const [openEdits, setOpenEdits] = useState<Set<string>>(new Set());
  const [focus, setFocus] = useState<RfpFocus | null>(null);
  // A blocking check whose control a jump did not find: the Issue list says where it is set.
  const [missed, setMissed] = useState("");
  const reader = useRef<HTMLDivElement>(null);
  useEffect(() => { setOpenEdits(new Set()); setFocus(null); setMissed(""); }, [reportId]);
  useEffect(() => {
    if (!focus) return;
    // The section, a scope stage or a <details> may open a frame or two
    // after the press, so look for a short while before giving up.
    let frame = 0, tries = 0;
    const find = () => {
      for (const key of [focus.key, focus.alt]) {
        const el = key ? reader.current?.querySelector<HTMLElement>(`[data-control="${CSS.escape(key)}"]`) : null;
        if (el) return el;
      }
      return null;
    };
    const step = () => {
      const target = find();
      if (!target && ++tries < 30) { frame = requestAnimationFrame(step); return; }
      const land = target ?? (focus.check ? document.getElementById(blockerID(focus.check)) : null);
      if (!target) setMissed(focus.check ?? "");
      // Done: a later remount of the scope table must not reopen its stage.
      setFocus(null);
      if (!land) return;
      for (let parent = land.parentElement; parent; parent = parent.parentElement) {
        if (parent instanceof HTMLDetailsElement) parent.open = true;
      }
      land.scrollIntoView({ block: "center", behavior: motionAllowed() ? "smooth" : "auto" });
      if (target) {
        const field = target.matches("input, select, textarea, button") ? target : target.querySelector<HTMLElement>("input:not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled])");
        // A row with nothing to type in (the agreement, chosen from the
        // repository) takes the focus itself, so the keyboard lands there.
        if (!field && !target.hasAttribute("tabindex")) target.setAttribute("tabindex", "-1");
        (field ?? target).focus({ preventScroll: true });
      }
      // A brief mark so the eye finds what the press moved to.
      land.setAttribute("data-focused", "true");
      window.setTimeout(() => land.removeAttribute("data-focused"), 2000);
    };
    frame = requestAnimationFrame(step);
    return () => cancelAnimationFrame(frame);
  }, [focus]);
  // The issue error names the open report's own page limit (consultant RFPs allow four).
  const pageLimit = useRef(2);
  const fail = useCallback((e: unknown) => {
    setErrorCode("");
    if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
    if (e instanceof ApiError) { try { const answer = JSON.parse(e.message); const code = answer.error; if (code === "rfp_drafted" && answer.message) { setError(answer.message); setErrorCode(code); return; } const messages: Record<string,string> = { report_overflow: `This report exceeds ${["", "one", "two", "three", "four"][pageLimit.current] ?? pageLimit.current} readable pages. Shorten the draft or reduce its scope before issuing; no PDF was issued.`, unreviewed_clauses: "SiteWise's wording for this discipline is still a draft until the owner marks it reviewed. To tender now, use your own document on the tender page.", moved_to_tender: "Set this on the tender.", rfp_open_checks: "Resolve the items marked in red first; no PDF was issued.", invalid_setting: "That value is not allowed for this setting.", report_stale: "Sources changed. Refresh the draft or record why you are issuing the saved state." }; if (messages[code]) { setError(messages[code]); setErrorCode(code); return; } } catch { /* Ordinary API error. */ } }
    setError(e instanceof ApiError && e.status === 409 ? "The saved draft or its source changed. Your wording is still here. Review the latest draft before saving again." : e instanceof ApiError && e.status === 404 ? "This report is no longer available." : "Could not load or save this report. Try again.");
  }, [onSignedOut]);
  useEffect(() => {
    if (!reportId || editor || busy) return;
    let stopped = false;
    // A read that started before a save can land after it; never replace a
    // draft with an older version of itself.
    reportApi.read(reportId).then(async next => {
      if (!stopped && !next.draft && next.issues.length === 0 && !next.stale.includes("package_retired")) {
        await reportApi.ensure(reportId);
        return reportApi.read(reportId);
      }
      // A draft made before its package moved to the RFP format (a trade
      // RFT, or a consultant with no discipline file) refreshes once into
      // it, keeping the user's wording (owner, 8 November 2026).
      if (!stopped && !next.rfp && next.draft && next.issues.length === 0 && (next.report.kind === "rfp" || next.report.kind === "rft") && next.stale.includes("template") && !next.stale.includes("package_retired") && formatRefreshed.current !== reportId) {
        formatRefreshed.current = reportId;
        await reportApi.refresh(reportId, true);
        return reportApi.read(reportId);
      }
      // Older drafts predate the structured transmittal. Refresh once to
      // populate it from saved documents, preserving report settings and wording.
      if (!stopped && next.rfp && next.draft && !next.stale.includes("package_retired") && !next.draft.sections.flatMap(s => s.blocks ?? []).find(b => b.id === "rfp:project:information")?.table) {
        await reportApi.refresh(reportId, true);
        return reportApi.read(reportId);
      }
      return next;
    }).then(next => { if (!stopped) setView(old => old?.draft && next.draft && old.draft.id === next.draft.id && next.draft.version < old.draft.version ? old : next); }).catch(e => { if (!stopped) fail(e); });
    return () => { stopped = true; };
  }, [reportId, tick, reload, editor, busy, fail]);
  async function refresh(lastCompleted = true) {
    setBusy(true); setError("");
    try { await reportApi.refresh(reportId, lastCompleted); setReload(n => n + 1); }
    catch (e) { fail(e); }
    finally { setBusy(false); }
  }
  async function save() {
    if (!editor) return;
    setBusy(true); setError("");
    try { const saved = await reportApi.edit(reportId, editor.target, editor.text, editor.version); setView(current => current ? { ...current, draft: saved } : current); setEditor(null); setReload(n => n + 1); }
    catch (e) { if (e instanceof ApiError && e.status === 409) setEditConflict(true); fail(e); } finally { setBusy(false); }
  }
  async function reviewLatest() {
    setBusy(true);
    try { setLatest(await reportApi.read(reportId)); } catch (e) { fail(e); } finally { setBusy(false); }
  }
	async function resetEdit() {
	  if (!resetTarget) return;
	  setBusy(true); setError("");
	  try { const saved = await reportApi.reset(reportId, resetTarget.id, resetTarget.version); setView(current => current ? { ...current, draft: saved } : current); setReload(n => n + 1); }
	  catch (e) { fail(e); }
	  finally { setBusy(false); setResetTarget(null); }
	}
  // One RFP choice at a time: only the control being saved is disabled, and
  // the returned view replaces the draft so the change shows at once. A
  // project fact (fact:<name>) saves to Profile instead of this RFP.
  async function writeSetting(key: string, value: unknown | null) {
    if (!view?.draft) return;
    setBusyKey(key); setError("");
    try {
      const fact = key.startsWith("fact:") ? key.slice(5) : "";
      const next = fact ? await reportApi.fact(reportId, fact, value === null ? null : String(value), view.draft.version)
        : value === null ? await reportApi.clearSetting(reportId, key, view.draft.version) : await reportApi.setting(reportId, key, value, view.draft.version);
      setView(next);
    } catch (e) { fail(e); } finally { setBusyKey(""); }
  }
  // Several choices in one write, such as scope lines deleted together.
  async function writeSettings(changes: SettingChange[]) {
    if (!view?.draft || !changes.length) return;
    setBusyKey("settings"); setError("");
    try { setView(await reportApi.settings(reportId, changes, view.draft.version)); }
    catch (e) { fail(e); } finally { setBusyKey(""); }
  }
  const ownWrite: Write = Object.assign(writeSetting, { many: writeSettings });
  // SiteWise's tailoring: keep or take off what it wrote (null keys: all of
  // it). show names a combined engagement when a member's are kept.
  async function drafted(keep: boolean, keys: string[] | null, target = reportId, version = view?.draft?.version ?? 0, show?: string) {
    if (!view?.draft) return;
    setBusyKey("drafted"); setError("");
    try { setView(await (keep ? reportApi.keepDrafted : reportApi.clearDrafted)(target, keys, version, show)); }
    catch (e) { fail(e); } finally { setBusyKey(""); }
  }
  const draftedState = (marks: RfpControls["drafted"], target = reportId, version?: number, show?: string): DraftedState =>
    ({ marks: marks ?? {}, busy: busy || !!busyKey || !!editor, keep: keys => void drafted(true, keys, target, version, show) });
  // A Tailor run on this RFP: queued from the three dots, shown as
  // "Tailoring…" until the run list says it finished. The list is read again
  // when the org's stream says a run moved (tick) and, while a run is live,
  // every 10 seconds in case a wake was missed.
  const project = view?.report.project_id ?? "";
  const tailorable = !!view?.rfp && !!view.draft && !view.rfp_group;
  const [runs, setRuns] = useState<WorkRun[]>([]);
  const [runsRead, setRunsRead] = useState(0);
  const live = tailoringRun(runs, reportId);
  useEffect(() => {
    if (!project || !tailorable) return;
    let stopped = false;
    runsApi.list(project).then(r => { if (!stopped) setRuns(r); }).catch(() => { /* The list is a hint; the RFP itself still shows. */ });
    return () => { stopped = true; };
  }, [project, tailorable, tick, runsRead]);
  const wasLive = useRef(false);
  useEffect(() => {
    // A run that just finished wrote settings: read the RFP again.
    if (wasLive.current && !live) setReload(n => n + 1);
    wasLive.current = !!live;
    if (!live) return;
    const t = window.setTimeout(() => setRunsRead(n => n + 1), 10000);
    return () => window.clearTimeout(t);
  }, [live, runs]);
  const model = useChatState();
  async function tailor() {
    if (!project) return;
    setError("");
    try {
      const out = await runsApi.tailor(project, reportId);
      setRuns(r => [out.run, ...r.filter(x => x.id !== out.run.id)]);
      // Refused at the ask (the month's limit): SiteWise's own words.
      if (!out.started && out.note) setError(out.note);
    }
    catch (e) {
      if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; }
      // The model switched off since the page loaded, or work runs not set
      // up on this server: the server says which.
      setError(refusalWords(e) || "Could not start tailoring. Try again.");
    }
  }
  // The project report's tables, row by row: each write answers with the
  // draft, which replaces the one on screen.
  async function writeRow(change: RowChange) {
    if (!view?.draft) return;
    setBusy(true); setError("");
    try { const out = await reportApi.row(reportId, change as Record<string, unknown>, view.draft.version); setView(v => v && { ...v, draft: out.draft }); }
    catch (e) { fail(e); } finally { setBusy(false); }
  }
  async function deleteRow(row: string) {
    if (!view?.draft) return;
    setBusy(true); setError("");
    try { const out = await reportApi.deleteRow(reportId, row, view.draft.version); setView(v => v && { ...v, draft: out.draft }); }
    catch (e) { fail(e); } finally { setBusy(false); }
  }
  async function savePeriod(period: { from: string; to: string; label: string }) {
    if (!view?.draft) return;
    setBusy(true); setError("");
    try { const d = await reportApi.period(reportId, period, view.draft.version); setView(v => v && { ...v, draft: d }); }
    catch (e) { fail(e); } finally { setBusy(false); }
  }
  // A combined engagement: a choice in one discipline's part is written to
  // that member's own report, and the server returns this report's view,
  // recomposed in the same transaction.
  const group = view?.rfp_group;
  function writeMember(member: RfpGroupMember): Write {
    const one = async (key: string, value: unknown | null) => {
      if (!member.report_id || !member.draft_version) return;
      setBusyKey(key); setError("");
      try {
        const next = value === null ? await reportApi.clearSetting(member.report_id, key, member.draft_version, reportId) : await reportApi.setting(member.report_id, key, value, member.draft_version, reportId);
        setView(next);
      } catch (e) { fail(e); } finally { setBusyKey(""); }
    };
    const many = async (changes: SettingChange[]) => {
      if (!member.report_id || !member.draft_version || !changes.length) return;
      setBusyKey("settings"); setError("");
      try { setView(await reportApi.settings(member.report_id, changes, member.draft_version, reportId)); }
      catch (e) { fail(e); } finally { setBusyKey(""); }
    };
    return Object.assign(one, { many });
  }
  function toggleEdit(section: string) {
    setOpenEdits(old => { const next = new Set(old); if (next.has(section)) next.delete(section); else next.add(section); return next; });
  }
  // A check's action: a fact the RFP cannot set opens Profile (or the
  // Cost Plan); any other opens the section that holds its control and
  // focuses it. A scope fact is found on its own row, or failing that on
  // the service or stage it changes.
  function jump(key?: string) {
    if (!key || !view?.rfp) return;
    const rfp = view.rfp;
    const check = rfp.decisions.find(c => c.control === key) ?? rfp.checks.find(c => c.control === key);
    const go = check ? checkGo(rfp, check) : "jump";
    if (go === "profile" && onOpenProfile) { onOpenProfile(); return; }
    if (go === "costs" && onOpenCostPlan) { onOpenCostPlan(); return; }
    let alt: string | undefined;
    if (key.startsWith("fact:")) {
      alt = rfp.groups.flatMap(g => g.controls).find(c => (c.key.startsWith("position:") || c.key.startsWith("stage:")) && check?.changes?.includes(c.label))?.key;
    }
    const sections = [controlSection(rfp, key), alt ? controlSection(rfp, alt) : ""].filter(Boolean);
    if (sections.length) setOpenEdits(old => new Set([...old, ...sections]));
    setMissed("");
    setFocus({ key, alt, check: check?.blocking ? check.id : undefined, n: Date.now() });
  }
  async function confirmDiscipline() {
    const suggestion = view?.rfp_suggestion;
    if (!suggestion || !view) return;
    const projectId = view.report.project_id;
    setBusy(true); setError("");
    try {
      // The package version is read on this one click only, so the report
      // view needs no package list of its own.
      const pkg = (await reportApi.packages(projectId)).items.find(p => p.id === view.report.package_id);
      if (!pkg) { setError("This report's package is no longer available."); return; }
      await reportApi.confirmDiscipline(projectId, pkg.id, suggestion.discipline_id, pkg.version);
      await reportApi.refresh(reportId, true);
      setReload(n => n + 1);
    } catch (e) { fail(e); } finally { setBusy(false); }
  }
  // An RFP's issue form is always open at its end, so it issues the version
  // on screen; other reports issue the version their opened form saw.
  async function issue(version = issueVersion) {
    if (!view?.draft) return;
    setBusy(true); setError("");
    try { await reportApi.issue(reportId, { version, reporting_date: view.rfp ? String(view.rfp.groups.find(g => g.id === "issue")?.controls.find(c => c.key === "field:issued")?.value ?? "") : issueDate, budget_disclosed: discloseBudget(), accept_stale: acceptStale, stale_reason: staleReason }); setIssuing(false); setAcceptStale(false); setStaleReason(""); setReload(n => n + 1); }
    catch (e) { fail(e); } finally { setBusy(false); }
  }
  // Chat opens this report's issue form filled in; the PM presses Issue.
  // Opening it changes nothing.
  const openIssue = useRef<() => void>(() => undefined);
  openIssue.current = () => { const d = view?.draft; if (!d || view?.rfp || editor) return; setIssuing(true); setIssueVersion(d.version); setAcceptStale(false); setStaleReason(""); setDiscloseBudget(false); };
  const ready = !!view?.draft && !view?.rfp;
  useEffect(() => ready ? registerDialog(`report-issue:${reportId}`, { open: () => openIssue.current() }) : undefined, [reportId, ready]);
  const tenderOpener = onOpenTender && view?.report.package_id ? () => onOpenTender(view.report.package_id) : undefined;
  const latestBlock = latest?.draft?.sections.flatMap(section => section.blocks).find(block => block.id === editor?.target);
  const draft = view?.draft;
  pageLimit.current = view?.page_fit?.limit ?? 2;
  const editable = view?.rfp ? editableSections(view.rfp) : new Set<string>();
  // One saved block as the reader sees it, with protected-wording edits.
  // A report table whose name is its section's (07 Site activity) needs no
  // second heading under the band.
  const sectionTitles = (draft?.sections ?? []).map(s => s.title.toLowerCase());
  const repeats = (block: ReportBlock) => !!block.table?.meta && sectionTitles.some(t => t.endsWith(block.label.toLowerCase()));
  const blockView = (block: ReportBlock, controls: RfpControls | undefined = view?.rfp, onWrite: Write = ownWrite) => draft && <article className="report-block" key={block.id}>
            <div className="report-block-heading">{block.label && !repeats(block) && <h4>{block.label}</h4>}{block.provisional && !view?.rfp && <span>Provisional</span>}{block.edited && <span>Protected wording</span>}</div>
            {block.conflict && <p className="report-conflict">{block.source_missing ? "The source is no longer present. Your wording has been kept for review." : "The source changed. Review your protected wording against its updated source."}</p>}
            {(() => {
              const editing = editor?.target === block.id;
              const cancel = () => { setEditor(null); setLatest(null); setEditConflict(false); setError(""); };
              const start = () => setEditor({ target: block.id, text: block.text, version: draft.version });
              const inline = <InlineText text={block.text} label="Report wording" editing={editing} value={editing ? editor.text : block.text} disabled={busy || !!editor || block.source_missing} busy={busy} saveDisabled={editConflict}
                onStart={start} onChange={text => setEditor(current => current && { ...current, text })} onSave={() => void save()} onCancel={cancel} actions={allowanceTable(block) || view?.report.kind === "monthly" ? undefined : <button type="button" className="btn btn-small" aria-label={`Edit wording: ${block.label}`} disabled={busy || !!editor || block.source_missing} onClick={() => setEditor({ target: block.id, text: block.text, version: draft.version })}>Edit wording</button>} />;
              // Tables edit as their wording; plain wording edits where it reads.
              // Terms read and edit row by row in the terms table above. Wording
              // protected as one list before 10 Nov 2026 still shows, to restore.
              if (!editing && controls && block.id === "rfp:terms" && !block.edited) return null;
              if (!editing && block.table?.meta && !block.text) return null;
              if (editing || !((controls && scopeTable(block)) || block.id === "rfp:positions")) return inline;
              return <>{controls && scopeTable(block) ? <RfpScopeTable block={block} controls={controls} busy={busy || !!busyKey || !!editor} onWrite={onWrite} reveal={focus} /> : <RfpScopePosition block={block} />}{<button type="button" className="btn btn-small" aria-label={`Edit wording: ${block.label}`} disabled={busy || !!editor || block.source_missing} onClick={() => setEditor({ target: block.id, text: block.text, version: draft.version })}>Edit wording</button>}</>;
            })()}
            {controls && allowanceTable(block) && editor?.target !== block.id && <RfpAllowanceTable block={block} controls={controls} busy={busy || !!busyKey || !!editor} onWrite={onWrite} />}
            {block.table?.meta && block.table.id && <ReportTable reportId={reportId} table={{ ...block.table, id: block.table.id, meta: block.table.meta }} label={block.label} busy={busy || !!editor} onWrite={writeRow} onDelete={deleteRow} />}
            {block.table && !block.table.meta && !(controls && (scopeTable(block) || allowanceTable(block)) && editor?.target !== block.id) && <div className="report-table-scroll"><table className="report-table">{block.table.display !== "document" && <caption>Saved source comparison{block.edited ? " — independent of edited wording" : ""}</caption>}<thead><tr>{block.table.columns.map((column,i) => <th key={i} scope="col">{column}</th>)}</tr></thead><tbody>{block.table.rows.map((row,i) => <tr key={i}>{row.map((cell,j) => <td key={j}>{cell}</td>)}</tr>)}</tbody></table></div>}
            <BlockReferences block={block} references={draft.references} hideCalculations={!!view?.rfp || view?.report.kind === "monthly"} />
            {block.edited && !block.source_missing && block.generated_text === undefined && <p>Refresh this draft before restoring its saved source wording.</p>}{block.edited && (block.source_missing || block.generated_text !== undefined) && <button type="button" className="btn btn-small" disabled={busy || !!editor} onClick={() => setResetTarget({ id: block.id, missing: block.source_missing, version: draft.version })}>{block.source_missing ? "Remove orphaned wording" : "Restore saved source wording"}</button>}
          </article>;
  // The issue form: in a toggled notice for most reports, always open in an
  // RFP's closing Issue section, where it waits for the blocking checks.
  const issueForm = (version: number, blocked = false) => draft && view && <form className={view.rfp ? "report-issue-form rfp-issue-form" : "report-notice report-issue-form"} onSubmit={e => { e.preventDefault(); void issue(version); }}>
    {!view.rfp && <h3>Issue saved report</h3>}
    <p>{view.rfp ? "Finalising freezes this revision's wording and PDF. Send it from the tender page." : "Issuing freezes the wording, sources and PDF. Later changes belong to a new draft."}</p>
    {!view.rfp && <><label htmlFor="issue-date">Reporting date</label><input id="issue-date" type="date" required value={issueDate} onChange={e => setIssueDate(e.target.value)} disabled={busy} /></>}
    {view.report.kind !== "pmp" && view.report.kind !== "monthly" && <label><input type="checkbox" checked={discloseBudget()} onChange={e => setDiscloseBudget(e.target.checked)} disabled={busy} /> Include internal budget amounts in this external report</label>}
    {!!view.stale.length && <><label><input type="checkbox" checked={acceptStale} onChange={e => setAcceptStale(e.target.checked)} disabled={busy} /> Issue the saved state despite changed or incomplete sources</label>{acceptStale && <><label htmlFor="issue-reason">Reason for using saved state</label><textarea id="issue-reason" required maxLength={1000} value={staleReason} onChange={e => setStaleReason(e.target.value)} disabled={busy} /></>}</>}
    {version !== draft.version && <p role="alert">The draft changed while this issue form was open. Cancel and reopen it to review the current version.</p>}
    <button className="btn" disabled={busy || blocked || version !== draft.version || (!!view.stale.length && (!acceptStale || !staleReason.trim()))}>{busy ? <Pending delayed>{view.rfp ? "Finalising…" : "Issuing…"}</Pending> : view.rfp ? "Finalise revision" : "Freeze and issue PDF"}</button>
  </form>;
  return <section className={`reports report-view${view?.report.kind === "monthly" ? " report-monthly" : ""}`} aria-label="Report" aria-busy={busy}>
    <div className="report-reader" ref={reader}>
      {/* The heading every view wears (PanelHead): the breadcrumb when drilled
          in, the title, Update as the one primary action, the three dots. */}
      <div className="report-head" data-version={draft?.version}>
        <PanelHead
          crumbs={onBack && <BackButton to={backTo} here={view?.report.title.replace(/^(RF[PT])\s*[—–-]\s*/, "$1 ")} disabled={!!editor} title={editor ? "Save or cancel your wording first" : undefined} onClick={onBack} />}
          title={!view ? "Report" : view.rfp ? view.report.title.replace(/^(RF[PT])\s*[—–-]\s*/, "$1 ") : view.report.kind === "monthly" && draft ? `${view.report.title} No. ${draft.number}` : view.report.title}
          action={view && <UpdateButton title={busy ? "Saving…" : view.stale.includes("package_retired") ? "This package is retired" : draft ? "Rebuild this draft from the project" : "Assemble the draft"} busy={busy} disabled={busy || !!editor || view.stale.includes("package_retired")} onClick={() => void refresh()} />}
          more={view && <MoreMenu label="Report actions" items={[
            // Word and PDF are laid out as the screen shows the draft (owner, 8 Nov 2026).
            ...(draft ? [{ label: "Download PDF", icon: <IconDownload />, href: reportApi.exportURL(view.report.id, "pdf"), download: true },
              { label: "Download Word", icon: <IconDownload />, href: reportApi.exportURL(view.report.id, "docx"), download: true }] : []),
            ...(view.rfp && draft ? [{ label: "Download Excel response form", icon: <IconResponseForm />, href: submissionApi.responseFormURL(view.report.id), download: true }] : []),
            { label: "Print", icon: <IconPrint />, onSelect: () => window.print() },
            // Tailor queues a work run; the model reads the project there,
            // never in this screen's request. Off, the item says how to switch it on.
            ...(tailorable ? model === "off" ? [
              { label: "Tailor to this project", icon: <IconDraft />, disabled: true, note: "Needs the model, which is off" },
              { label: "Switch the model on in Account", icon: <span />, onSelect: () => window.dispatchEvent(new CustomEvent("sitewise:navigate", { detail: "/account" })) },
            ] : [{ label: live ? "Tailoring…" : "Tailor to this project", icon: <IconDraft />, disabled: !!live || busy || !!editor, onSelect: () => void tailor() }] : []),
          ]} />}
        >
          {view && !view.rfp && <><span className="report-muted">Draft — not for issue · {draft ? `Version ${draft.version} · ${draft.reporting_date}` : "Not yet assembled"}</span>{view.page_fit && <PageFitNote fit={view.page_fit} />}</>}
          {draft?.period_to && <PeriodEditor key={`${draft.period_from}:${draft.period_to}:${draft.period_label}`} from={draft.period_from ?? ""} to={draft.period_to} label={draft.period_label ?? ""} busy={busy || !!editor} onSave={p => void savePeriod(p)} />}
        </PanelHead>
      </div>
      {error && <div className="banner" role="alert"><p>{error}</p>{(errorCode === "unreviewed_clauses" || errorCode === "moved_to_tender") && onOpenTender && view?.report.package_id ? <button type="button" className="btn btn-small" onClick={() => onOpenTender(view.report.package_id)}>Open the tender</button> : editConflict && editor ? <button type="button" className="btn btn-small" disabled={busy} onClick={() => void reviewLatest()}>Review latest draft</button> : <button type="button" className="btn btn-small" disabled={busy || !!editor} onClick={() => { setError(""); setReload(n => n + 1); }}>Retry loading</button>}</div>}
      {latest && editor && <section className="report-notice" aria-label="Review concurrent edit"><h3>Latest saved wording</h3><p className="report-wording">{latestBlock?.text ?? "This source is no longer in the saved draft. Your unsaved text remains in the editor below."}</p><p>Compare this with your unsaved wording below before choosing which to keep.</p>{latestBlock && !latestBlock.source_missing && latest.draft && <button type="button" className="btn" disabled={busy} onClick={() => { setView(latest); setEditor({ ...editor, version: latest.draft!.version }); setLatest(null); setEditConflict(false); setError(""); }}>Keep my wording against this version</button>}</section>}
      {!view ? !error && <p role="status"><Pending delayed>Opening report…</Pending></p> : <>
        {view.rfp_suggestion && <div className="report-notice" role="status"><strong>This package looks like {view.rfp_suggestion.title.toLowerCase()}</strong><p>Use the {view.rfp_suggestion.title.toLowerCase()} RFP, built from the reviewed golden set, instead of the generic one? This records the package's discipline; the package title alone never changes the scope.</p><div className="report-actions"><button type="button" className="btn btn-small" disabled={busy || !!editor} onClick={() => void confirmDiscipline()}>Use the {view.rfp_suggestion.title.toLowerCase()} RFP</button></div></div>}
        {group && group.left.length > 0 && <div className="report-notice" role="status"><strong>{group.left.join(", ")} {group.left.length === 1 ? "has" : "have"} left this engagement.</strong><p>{group.left.length === 1 ? "Its part is" : "Their parts are"} dropped when you refresh the draft.</p></div>}
        {/* Program stage sync is for consultant stages; a trade RFT prices parts of the building. */}
        {view.rfp && view.rfp.kind !== "works" && <RfpStages reportId={reportId} tick={tick} onChanged={() => setReload(n => n + 1)} onSignedOut={onSignedOut} />}
        {!!view.issues?.length && <section className="report-notice" aria-label="Issued reports"><h3>Issued reports <button type="button" className="btn btn-small" onClick={() => dialogOf("share")?.open({ kind: "report", report: reportId, title: view.report.title })}>Share…</button></h3><ul>{view.issues.map(item => <li key={item.id}><a href={`/api/reports/${reportId}/versions/${item.id}/file`}>Download issue {item.number} — {item.reporting_date}</a>{" "}
            {/* Send issue N…: the frozen PDF goes as issued. */}
            <button type="button" className="cell-link" onClick={() => dialogOf("send")?.open({ issue: item.id, subject: `${view.report.title} issue ${item.number}` })}>Send issue {item.number}…</button></li>)}</ul><p>Issued PDFs retain their saved sources and wording.</p></section>}
        {!!view.changes_since_issue?.length && <details className="report-notice"><summary>Changes since last issue ({view.changes_since_issue.length})</summary><ul>{view.changes_since_issue.map(change => <li key={change.target_id}><strong>{change.kind}</strong>: {change.after || change.before}</li>)}</ul></details>}
        {draft && <div>
          <RfpDraftedContext.Provider value={draftedState(view.rfp?.drafted)}>
          {view.rfp && <TailorStrip tailor={view.rfp_tailor} running={!!live} busy={busy || !!busyKey || !!editor} onKeepAll={() => void drafted(true, null)} onUndoAll={() => void drafted(false, null)} />}
          <div className="rfp-draft">
          {!view.rfp && <div className="report-actions"><button type="button" className="btn" disabled={busy || !!editor} onClick={() => { setIssuing(!issuing); setIssueVersion(draft.version); if (!issuing) { setAcceptStale(false); setStaleReason(""); setDiscloseBudget(false); } }}>{issuing ? "Cancel issue" : "Issue report"}</button></div>}
          {!view.rfp && issuing && issueForm(issueVersion)}
          {!!draft.material_assumptions?.length && <section className="report-notice" aria-label="Material assumptions"><h3>Material assumptions</h3>{draft.material_assumptions.map(ref => <Citation key={ref.citation_id} reference={ref} />)}</section>}
          {!view.rfp && draft.sections.filter(section => section.internal && section.blocks?.length).map(section => <details className="report-notice report-review" key={section.id}><summary><strong>{section.title} ({section.blocks.length})</strong> — kept out of the issued report</summary><ul>{section.blocks.map(block => <li key={block.id}><strong>{block.label}:</strong> {block.text}</li>)}</ul></details>)}
          {draft.sections.filter(section => !section.internal && section.id !== "issue_dates").map(section => view.rfp && section.id === "project"
            ? <section className="report-section rfp-project" key={section.id} aria-label="Project">
              {/* No "1. Project" title on screen (owner, 8 Nov 2026): the grid's blue head row opens the page. */}
              {/* No banner on page one: a value that blocks issue is marked in place (owner, 2026-11-06). */}
              {/* A combined engagement's page one names it and its disciplines. */}
              {section.blocks?.filter(b => b.id === "rfp:group:engagement").map(b => <p key={b.id} className="report-wording rfp-engagement">{b.text}</p>)}
              <ProjectPage blocks={section.blocks ?? []} controls={view.rfp} busyKey={busyKey} onWrite={writeSetting} onOpenTender={tenderOpener} />
            </section>
            : group && section.id.startsWith("part:") && group.members.some(m => m.section === section.id)
            ? <RfpDraftedContext.Provider key={section.id} value={((m: RfpGroupMember) => draftedState(m.controls?.drafted, m.report_id, m.draft_version, reportId))(group.members.find(m => m.section === section.id)!)}><MemberPart section={section} member={group.members.find(m => m.section === section.id)!} onWrite={writeMember(group.members.find(m => m.section === section.id)!)} blockView={blockView} /></RfpDraftedContext.Provider>
            : view.rfp && section.id === "transmittal"
            ? <section className="report-section" key={section.id}>
              <div className="report-section-head section-band"><h3 id={`rs-${section.id}`}>{screenTitle(section.title)}</h3></div>
              <RfpTransmittal block={section.blocks?.find(b => b.id === "rfp:project:information")} busy={!!busyKey} onChangeOnTender={tenderOpener} />
            </section>
            : <section className="report-section" key={section.id}>
            {view.rfp && editable.has(section.id) ? <div className="report-section-head section-band"><h3 id={`rs-${section.id}`}>{screenTitle(section.title)}</h3><button type="button" className="btn btn-small" aria-expanded={openEdits.has(section.id)} aria-controls={`rfp-edit-${section.id}`} aria-label={`${openEdits.has(section.id) ? "Done editing" : "Edit"} ${section.title}`} disabled={!!editor} onClick={() => toggleEdit(section.id)}>{openEdits.has(section.id) ? "Done" : "Edit"}</button></div> : view.rfp || view.report.kind === "monthly" ? <div className="report-section-head section-band"><h3 id={`rs-${section.id}`}>{screenTitle(section.title)}</h3></div> : <h3>{section.title}</h3>}
            {view.rfp && <SectionMarkers controls={view.rfp} section={section.id} busyKey={busyKey} onWrite={writeSetting} onJump={jump} />}
            {view.rfp && editable.has(section.id) && openEdits.has(section.id) && <div id={`rfp-edit-${section.id}`}><RfpSectionEditor controls={view.rfp} section={section.id} busyKey={busyKey} onWrite={writeSetting} /></div>}
            {view.rfp && section.id === "terms" && <RfpTermsTable controls={view.rfp} block={section.blocks?.find(b => b.id === "rfp:terms")} selection={transmittal} busy={busy || !!busyKey || !!editor} onWrite={ownWrite} />}
            {(section.blocks ?? []).filter(b => !(view.rfp && (b.id === OLD_TEAM_BLOCK || b.id === AGREEMENT_BLOCK))).map(b => blockView(b))}</section>)}
          {view.rfp && <RfpIssue controls={view.rfp} busyKey={busyKey} onWrite={writeSetting} onJump={jump} missed={missed} onOpenTender={tenderOpener}>
            {draft.sections.find(s => s.id === "issue_dates")?.blocks.filter(b => b.edited || b.source_missing).map(b => blockView(b))}
            <RfpReleaseDates controls={view.rfp} busyKey={busy || !!busyKey || !!editor ? "busy" : ""} onWrite={writeSetting} />
            {issueForm(draft.version, view.rfp.decisions.length > 0 || (view.rfp_tailor?.drafted ?? 0) > 0)}
          </RfpIssue>}
          </div>
          </RfpDraftedContext.Provider>
        </div>}
      </>}
    </div>
	{resetTarget && <ConfirmDialog title={resetTarget.missing ? "Remove orphaned wording?" : "Restore saved source wording?"} message={resetTarget.missing ? "This source no longer appears in the draft. Removing its protected wording cannot be undone. Copy any text you need before continuing." : "Your protected wording will be removed and replaced with the source wording saved in this draft. Copy any edits you need before continuing."} confirmLabel={resetTarget.missing ? "Remove wording" : "Restore wording"} busy={busy} busyLabel="Saving…" onConfirm={() => void resetEdit()} onCancel={() => setResetTarget(null)} />}
  </section>;
}

type Section = { id: string; title: string; blocks: ReportBlock[] };

/**
 * An RFP section title as the screen shows it: without its print number
 * ("2. Scope of services" reads "Scope of services"). The issued PDF keeps
 * the numbers, since the wording cites sections by number (owner, 8 Nov 2026).
 */
function screenTitle(title: string): string {
  return title.replace(/^\d+\.\s+/, "");
}

/** Drafts saved before 7 Nov 2026 still hold the removed Design team table; refresh drops it. */
const OLD_TEAM_BLOCK = "rfp:role:team";

/**
 * One discipline's part of a combined engagement's RFP, edited exactly as
 * that discipline's own RFP: its scope table and allowances use its own
 * controls, and every write goes to its own report.
 */
function MemberPart({ section, member, onWrite, blockView }: { section: Section; member: RfpGroupMember; onWrite: Write; blockView: (b: ReportBlock, c?: RfpControls, w?: Write) => ReactNode }) {
  const controls = member.controls;
  // A blank quantity is marked on its row in the allowance table instead.
  const decisions = (controls?.decisions ?? []).filter(d => !d.control?.startsWith("allowance:"));
  return <section className="report-section" aria-label={section.title} data-member={member.package_id}>
    <div className="report-section-head section-band"><h3 id={`rs-${section.id}`}>{screenTitle(section.title)}</h3>
    </div>
    {decisions.length > 0 && <ul className="rfp-markers" aria-label={`Blocks issue for ${member.title}`}>{decisions.map(d => <li key={d.id}><strong>{d.label}.</strong> {d.text}</li>)}</ul>}
    {section.blocks.map(b => blockView(b, controls, onWrite))}
  </section>;
}

function PageFitNote({ fit }: { fit: PageFit }) {
  if (fit.error) return <p className="report-page-fit report-page-fit-over">Page count unavailable: {fit.error}</p>;
  const over = !fit.fits;
  return <p className={over ? "report-page-fit report-page-fit-over" : "report-page-fit"}>Issued length: {fit.pages} {fit.pages === 1 ? "page" : "pages"} of {fit.limit} allowed (target {fit.target === 1.5 ? "1½" : fit.target}){over ? " — shorten before issue" : ""}</p>;
}
function BlockReferences({ block, references, hideCalculations }: { block: ReportBlock; references: ReportReference[]; hideCalculations: boolean }) {
  // Keep calculation provenance in the saved report for future auditing;
  // its internal metadata does not belong in the everyday RFP view.
  const visible = (block.citation_ids ?? []).map(id => ({ id, ref: (references ?? []).find(r => r.citation_id === id) }))
    .filter(({ ref }) => !hideCalculations || ref?.label !== "C");
  if (!visible.length) return null;
  return <div className="report-references">{visible.map(({ id, ref }) => ref ? <Citation key={id} reference={ref} /> : <span key={id}>Source unavailable: {id}</span>)}</div>;
}
function Citation({ reference }: { reference: ReportReference }) {
  return <details className="report-citation" data-label={reference.label}><summary><span>{reference.citation_id}</span> {referenceNames[reference.label]}</summary><p>{reference.basis.text}</p></details>;
}

/** The period a project report's draft reports on: Go proposes it at the
 * first Update; the PM types over any of the three. */
function PeriodEditor({ from, to, label, busy, onSave }: { from: string; to: string; label: string; busy: boolean; onSave: (p: { from: string; to: string; label: string }) => void }) {
  const [p, setP] = useState({ from, to, label });
  const changed = p.from !== from || p.to !== to || p.label !== label;
  return <form className="report-period" aria-label="Reporting period" onSubmit={e => { e.preventDefault(); if (changed) onSave(p); }}>
    <span className="report-muted">Period</span>
    <input type="date" aria-label="Period from" value={p.from} disabled={busy} onChange={e => setP({ ...p, from: e.target.value })} />
    <span className="report-muted">to</span>
    <input type="date" aria-label="Period to" required value={p.to} disabled={busy} onChange={e => setP({ ...p, to: e.target.value })} />
    <input className="field-plain" aria-label="Period label" value={p.label} placeholder="Named from the dates" maxLength={80} disabled={busy} onChange={e => setP({ ...p, label: e.target.value })} />
    {changed && <button type="submit" className="btn btn-small" disabled={busy || !p.to}>Save period</button>}
  </form>;
}
