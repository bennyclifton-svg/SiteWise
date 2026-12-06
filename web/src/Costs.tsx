import { Pending } from "./Activity";
import { readLocationChoice, writeLocationChoice } from "./workbenchLocation";
import { useEffect, useRef, useState, type DragEvent } from "react";
import { ApiError } from "./api";
import { costApi, type CostPlan, type CostItem, type CostSettings, type CostValue, type CostTotals, type CostBulk } from "./costApi";
import { packageApi, type PackageRecord } from "./packageApi";
import { CentsContext, CostGrid, editContent } from "./CostGrid";
import { onCostSettingsRequest, takeCostSettingsRequest } from "./costSettingsRequest";
import { InvoicesTab } from "./Invoices";
import { VariationsTab } from "./Variations";
import { PaymentSchedule } from "./PaymentSchedule";
import { invoiceApi, type InvoiceFilter, type Ledger } from "./invoiceApi";
import { MoreMenu } from "./PageActions";
import { PanelHead } from "./PanelHead";
import { registerDialog, registerHost } from "./chatView";
import { useWorkTabs, WorkPage } from "./WorkTabs";
import { IconDecimals, IconDownload, IconEye, IconLock, IconPrint, IconQuantity, IconUndo, IconUpload } from "./icons";
import "./invoices.css";
import "./reports.css";
import "./costs.css";
// Budget is the one planning figure; estimate was retired (2026-10-10).
const metrics = ["budget", "commitment", "claimed_to_date"];
const metricLabel: Record<string, string> = { budget: "budget", commitment: "approved contract", claimed_to_date: "claimed to date" };
const words = (s: string) => s.replaceAll("_", " ");

const content = editContent;
const valueBlank = (): CostValue => ({ amount: null, low: null, high: null, value_state: "unknown", as_of: null, origin: "user", meaning: "allowance", rationale: "" });
export type CostTab = "plan" | "invoices" | "variations";
const NO_FILTER: InvoiceFilter = { supplier: "", month: "", line: "", status: "" };

type PlanMenu = { quantities: boolean; onQuantities: () => void; decimals: boolean; onDecimals: () => void; onFreeze?: () => void; canFreeze: boolean; baseline?: { viewing: boolean; onToggle: () => void; disabled: boolean } };

// The page's actions sit behind three dots on the right, just above the
// table. On the plan tab the view switches and the baseline live here too.
function CostMenu({ projectId, tab, filter, onUpload, plan }: { projectId: string; tab: CostTab; filter: InvoiceFilter; onUpload: () => void; plan: PlanMenu }) {
  const scoped = tab === "invoices" ? filter : NO_FILTER;
  return <MoreMenu label="Cost plan actions" items={[
    ...(tab === "invoices" ? [{ label: "Upload claims or invoices", icon: <IconUpload />, onSelect: onUpload }] : []),
    ...(tab === "plan" ? [
      { label: "Quantities", icon: <IconQuantity />, checked: plan.quantities, onSelect: plan.onQuantities },
      { label: "Decimals", icon: <IconDecimals />, checked: plan.decimals, onSelect: plan.onDecimals },
      ...(plan.onFreeze ? [{ label: "Freeze baseline", icon: <IconLock />, onSelect: plan.onFreeze, disabled: !plan.canFreeze }] : []),
      ...(plan.baseline ? [plan.baseline.viewing
        ? { label: "Return to current draft", icon: <IconUndo />, onSelect: plan.baseline.onToggle, disabled: plan.baseline.disabled }
        : { label: "View frozen baseline", icon: <IconEye />, onSelect: plan.baseline.onToggle, disabled: plan.baseline.disabled }] : []),
    ] : []),
    { label: "Export to Excel", icon: <IconDownload />, href: invoiceApi.exportURL(projectId, scoped), download: true },
    { label: "Cost plan CSV", icon: <IconDownload />, href: invoiceApi.exportURL(projectId, NO_FILTER, "csv", "cost_plan"), download: true },
    { label: "Invoices CSV", icon: <IconDownload />, href: invoiceApi.exportURL(projectId, scoped, "csv", "invoices"), download: true },
    { label: "Print", icon: <IconPrint />, onSelect: () => window.print() },
  ]} />;
}

export function Costs({ projectId, tick, invoiceTick = 0, onSignedOut, onTab }: { projectId: string; tick: number; invoiceTick?: number; onSignedOut: () => void;
  /** Tells the section tab which view is open (Claims / Invoices, Variations). */
  onTab?: (tab: CostTab) => void }) {
  const [tab, setActiveTab] = useState(() => readLocationChoice<CostTab>("costTab", ["plan", "invoices", "variations"], "plan"));
  function setTab(next: CostTab) {
    writeLocationChoice("costTab", next);
    setActiveTab(next);
  }
  useEffect(() => { onTab?.(tab); }, [tab, onTab]);
  const [ledger, setLedger] = useState<Ledger | null>(null), [ledgerReload, setLedgerReload] = useState(0), [ledgerError, setLedgerError] = useState(false);
  const [filter, setFilter] = useState<InvoiceFilter>(NO_FILTER), [invoice, setInvoice] = useState("");
  const [incoming, setIncoming] = useState<File[] | null>(null);
  const uploadInput = useRef<HTMLInputElement>(null);
  // A claim's payment schedule opens as a work tab (docs/plans/2026-12-06-
  // workbench-tabs.md) and is drawn from here, over the hidden Cost Plan.
  // Chat opens it filled in; the PM presses Issue there. The ledger read
  // carries the sheet of the schedule last shown, so moving between this
  // section and that tab reads nothing again.
  const work = useWorkTabs();
  const workRef = useRef(work);
  workRef.current = work;
  const shownClaim = work.active?.kind === "claim" ? work.active.id : "";
  const [sheetClaim, setSheetClaim] = useState(shownClaim);
  useEffect(() => { if (shownClaim && shownClaim !== sheetClaim) setSheetClaim(shownClaim); }, [shownClaim, sheetClaim]);
  const claimWords = (id: string, l: Ledger | null) => { const n = l?.claims?.find(c => c.invoice_id === id)?.display_number; return n ? `${n} payment schedule` : ""; };
  const ledgerRef = useRef<Ledger | null>(null);
  const setOpenClaim = (id: string) => {
    if (!id) return;
    workRef.current.open({ kind: "claim", id, label: claimWords(id, ledgerRef.current) || "Payment schedule" });
  };
  // One ledger feeds every tab, so a change in one shows in the others. With
  // a schedule open, the same read carries its sheet.
  useEffect(() => {
    let stop = false;
    const t = setTimeout(() => {
      invoiceApi.ledger(projectId, sheetClaim).then(l => { if (!stop) { setLedger(l); setLedgerError(false); } }).catch(e => {
        if (stop) return;
        if (e instanceof ApiError && e.status === 401) onSignedOut();
        // The claim is gone (removed, or its award undone): its tab closes.
        else if (e instanceof ApiError && e.status === 404 && sheetClaim) { workRef.current.close(`claim:${sheetClaim}`); setSheetClaim(""); }
        else setLedgerError(true);
      });
    }, ledger ? 120 : 0);
    return () => { stop = true; clearTimeout(t); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId, tick, invoiceTick, ledgerReload, sheetClaim]);
  ledgerRef.current = ledger;
  // The schedule's tab takes the claim's number once the ledger names it.
  useEffect(() => { const words = claimWords(shownClaim, ledger); if (words) work.relabel(`claim:${shownClaim}`, words); }, [shownClaim, ledger, work]);
  const [reveal, setReveal] = useState<{ id: string }>();
  function showCostLine(id: string) { setTab("plan"); setReveal({ id }); }
  // Chat naming cost lines brings the grid's tab forward first.
  useEffect(() => registerHost("cost_lines", () => setTab("plan")));
  useEffect(() => registerHost("variations", () => setTab("variations")));
  useEffect(() => registerHost("claims", () => setTab("invoices")));
  useEffect(() => registerHost("claim_rows", () => setTab("invoices")));
  useEffect(() => registerDialog("claim", { open: f => { if (f.claim) { setTab("invoices"); setOpenClaim(f.claim); } } }), []);
  function showInvoices(line: string) { setFilter({ ...NO_FILTER, line }); setInvoice(""); setTab("invoices"); }
  // Files dropped anywhere on the cost plan are invoices for the ledger.
  const dropFiles = {
    onDragEnter: (e: DragEvent) => { if (e.dataTransfer.types.includes("Files")) { e.preventDefault(); e.stopPropagation(); } },
    onDragOver: (e: DragEvent) => { if (e.dataTransfer.types.includes("Files")) { e.preventDefault(); e.stopPropagation(); e.dataTransfer.dropEffect = "copy"; } },
    onDragLeave: (e: DragEvent) => { e.stopPropagation(); },
    onDrop: (e: DragEvent) => { if (!e.dataTransfer.types.includes("Files")) return; e.preventDefault(); e.stopPropagation(); setIncoming(Array.from(e.dataTransfer.files)); setTab("invoices"); },
  };
  const saving = useRef(false);
  const loadSequence = useRef(0);
  const pendingLoad = useRef<Promise<void> | null>(null);
  const [quantities, setQuantities] = useState(() => {try {return localStorage.getItem("sitewise.costs.quantities") === "true";} catch {return false;}});
  // Whole dollars by default; cents only when asked for.
  const [decimals, setDecimals] = useState(() => {try {return localStorage.getItem("sitewise.costs.decimals") === "true";} catch {return false;}});
  const [wantSettings, setWantSettings] = useState(false);
  useEffect(() => {
    if (takeCostSettingsRequest()) setWantSettings(true);
    return onCostSettingsRequest(() => { takeCostSettingsRequest(); setWantSettings(true); });
  }, []);
  const [plan, setPlan] = useState<CostPlan | null>(null), [totals, setTotals] = useState<CostTotals | null>(null);
  const [packages, setPackages] = useState<PackageRecord[]>([]);
  const [selected, setSelected] = useState(""), [reload, setReload] = useState(0), [busy, setBusy] = useState(false), [error, setError] = useState("");
  const [settings, setSettings] = useState<{ input: CostSettings; base: CostPlan } | null>(null);
  const [split, setSplit] = useState<{ base: CostPlan; item: CostItem; names: string[]; amounts: string[]; metric: string; residual: string } | null>(null);
  const [baseline, setBaseline] = useState(false), [history, setHistory] = useState("");
  function fail(e: unknown) { if (e instanceof ApiError && e.status === 401) { onSignedOut(); return; } setError(e instanceof ApiError && e.status === 404 ? "That cost line is no longer available. Reload the cost plan to see the current scope." : e instanceof ApiError && e.status === 409 ? "The cost plan changed or is frozen. Your entries are kept. Reload and reopen the editor against the saved version." : e instanceof ApiError && e.status === 422 ? `Check the entries and assignments. ${e.message}` : "Could not save or load the cost plan. Your entries are kept; try again."); }
  // The ledger reloads after every save; packages and works only when the project changes.
  useEffect(() => {
    if (saving.current) return;
    let stop = false;
    const sequence = ++loadSequence.current;
    const previous = pendingLoad.current;
    // Coalesce refreshes into one follow-up after an in-flight read, so a source
    // event arriving during that read cannot leave the ledger on its old snapshot.
    const promise = previous ? previous.catch(() => null).then(() => {
      if (stop) return null;
      return load();
    }) : load();
    function load() {
      return history ? Promise.all([costApi.read(projectId, history), costApi.totals(projectId, "overall", history)]).then(([plan, totals]) => ({plan, totals})) : costApi.prepare(projectId);
    }
    const tracked = promise.then(result => {
      if (result && !stop && sequence === loadSequence.current) { setPlan(result.plan); setTotals(result.totals); }
    }).catch(e => { if (!stop && sequence === loadSequence.current) fail(e); throw e; });
    pendingLoad.current = tracked;
    void tracked.catch(() => {}).finally(() => { if (pendingLoad.current === tracked) pendingLoad.current = null; });
    return () => { stop = true; };
  }, [projectId, tick, reload, history]);
  useEffect(() => { let stop = false; packageApi.list(projectId).then(pk => { if (!stop) setPackages(pk.items); }).catch(e => { if (!stop) fail(e); }); return () => { stop = true; }; }, [projectId, tick]);
  const item = plan?.items.find(i => i.cost_item_id === selected), editing = !!settings || !!split;
  const frozen = !!plan && plan.status !== "draft" && plan.status !== "unavailable";
  const open = !!item || editing;
  function openSettings(p: CostPlan) { setSelected(""); setSplit(null); setSettings({ base: p, input: { currency: p.currency || "AUD", tax_basis: p.tax_basis || "ex_tax", tax_rate: p.tax_rate ?? null, price_date: p.price_date ?? null, coverage: p.coverage || "", funding_target: p.funding_target ?? null, funding_target_provenance: p.funding_target_provenance || {} } }); }
  // Cost settings live in the account menu. A frozen baseline being viewed
  // returns to the current draft first, since only a draft takes settings.
  useEffect(() => {
    if (!wantSettings || !plan || busy) return;
    if (tab !== "plan") { setTab("plan"); return; }
    if (frozen) { if (history) setHistory(""); else setWantSettings(false); return; }
    setWantSettings(false); openSettings(plan);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wantSettings, plan, busy, tab, frozen, history]);
  async function save(action: () => Promise<CostPlan>, close = true) {
    if (saving.current) return false;
    saving.current = true; ++loadSequence.current; setBusy(true); setError("");
    try {
      const p = await action();
      setPlan(p); setTotals(p.totals ?? null);
      setReload(n => n + 1);
      if (close) { setSettings(null); setSplit(null); }
      return true;
    } catch (e) { fail(e); if (e instanceof ApiError && e.status === 404) setReload(n => n + 1); return false; }
    finally { saving.current = false; setBusy(false); }
  }

  async function remove(target: CostItem) {
    if (!plan) return false;
    const ids = new Set([target.cost_item_id]);
    let changed = true;
    while (changed) { changed = false; for (const row of plan.items) { if (ids.has(row.parent_item_id) && !ids.has(row.cost_item_id)) { ids.add(row.cost_item_id); changed = true; } } }
    if (ids.size > 1 && !window.confirm(`Delete ${target.label} and its ${ids.size - 1} child lines?`)) return false;
    const ok = await save(() => costApi.remove(projectId, plan, target.cost_item_id), false);
    if (ok && ids.has(selected)) close();
    return ok;
  }
  // One action on the selected lines, in one write; the drawer closes when
  // its line goes.
  async function bulk(input: CostBulk) {
    if (!plan) return false;
    const ok = await save(() => costApi.bulk(projectId, plan, input), false);
    if (ok && input.op === "delete" && selected && input.ids.includes(selected)) close();
    return ok;
  }
  const stale = (p: CostPlan) => p.id !== plan?.id || p.version !== plan?.version;
  function close() { setSelected(""); setSettings(null); setSplit(null); }
  function choose(id: string) { setSelected(id); setSettings(null); setSplit(null); }
  useEffect(() => { if (!open) return; const onKey = (e: KeyboardEvent) => { if (e.key === "Escape" && !(e.target instanceof HTMLInputElement)) close(); }; window.addEventListener("keydown", onKey); return () => window.removeEventListener("keydown", onKey); }, [open]);
  function saveAmount(i: CostItem, metric: "budget" | "commitment", amount: string | null) {
    const current = i.values[metric];
    return save(() => costApi.value(projectId, plan!, i.cost_item_id, metric, { ...valueBlank(), ...current, amount, low: null, high: null, value_state: amount == null ? "unknown" : "known", origin: "user", meaning: current?.meaning || "allowance" }), false);
  }
  const status = plan?.status === "unavailable" ? "not started" : plan?.status;
  // The one banner: a payment schedule past due (red) or due soon, to check
  // or unknown (amber), from the claims the server worked out.
  const overdue = (ledger?.claims ?? []).filter(c => c.alert === "overdue"), due = (ledger?.claims ?? []).filter(c => c.alert === "soon" || c.alert === "check");
  const contractTitle = (pkg: string) => ledger?.contracts?.find(c => c.package_id === pkg)?.title ?? "";
  const schedule = shownClaim && <WorkPage kind="claim" id={shownClaim}><section className="costs" aria-label="Costs">
    <PaymentSchedule projectId={projectId} ledger={ledger} claimId={shownClaim} onClose={() => { work.close(`claim:${shownClaim}`, "costs"); setTab("invoices"); }} reload={() => setLedgerReload(n => n + 1)} onSignedOut={onSignedOut} />
  </section></WorkPage>;
  // The schedule sits outside the section, so the plan's file drop never reaches it.
  return <>{schedule}<section className="costs" aria-label="Costs" aria-busy={busy} {...(tab === "invoices" ? {} : dropFiles)}>
    <PanelHead<CostTab>
      title="Cost Plan"
      tabs={{ label: "Cost plan views", idPrefix: "cost", value: tab, onChange: setTab, items: [
        { id: "plan", label: "Cost Plan" },
        { id: "invoices", label: <>Claims / Invoices{overdue.length + due.length > 0 && <span className="nav-count" data-alert={overdue.length ? "overdue" : "due"}>{overdue.length + due.length}</span>}</>, name: "Claims / Invoices" },
        { id: "variations", label: "Variations" },
      ] }}
      more={<CostMenu projectId={projectId} tab={tab} filter={filter} onUpload={() => uploadInput.current?.click()} plan={{
          quantities, onQuantities: () => { const on = !quantities; setQuantities(on); try { localStorage.setItem("sitewise.costs.quantities", String(on)); } catch { /* Storage is optional. */ } },
          decimals, onDecimals: () => { const on = !decimals; setDecimals(on); try { localStorage.setItem("sitewise.costs.decimals", String(on)); } catch { /* Storage is optional. */ } },
          onFreeze: plan?.id ? () => setBaseline(true) : undefined, canFreeze: !busy && !editing && !frozen,
          baseline: plan?.baseline_version_id ? { viewing: !!history, disabled: busy || editing, onToggle: () => { close(); setHistory(history ? "" : plan.baseline_version_id!); } } : undefined,
        }} />}
    >
      <span role="status">{busy && <Pending delayed>Saving…</Pending>}</span>
      {tab === "plan" && history && <span className="costs-viewing">Viewing r{plan?.revision || 1} · {status}</span>}
    </PanelHead>
    {(overdue.length > 0 || due.length > 0) && <p className="claim-banner" role="alert" data-alert={overdue.length ? "overdue" : "due"}>
      {overdue.length > 0 ? `${overdue.map(c => `Claim ${c.number || ""} (${contractTitle(c.package_id)})`).join(", ")}: payment schedule past due and not served${overdue.some(c => c.late) ? "; the claimed amount counts" : ""}.` : `${due.length} payment ${due.length === 1 ? "schedule is" : "schedules are"} due within two business days or ${due.length === 1 ? "has a date" : "have dates"} to check.`}
      {" "}<button type="button" className="cell-link" onClick={() => { setTab("invoices"); setOpenClaim((overdue[0] ?? due[0]).invoice_id); }}>Open</button></p>}
    <input ref={uploadInput} type="file" multiple accept=".pdf,.docx,.xlsx,.md,.markdown,application/pdf" hidden data-testid="invoice-input" onChange={e => { if (e.target.files?.length) { setIncoming(Array.from(e.target.files)); setTab("invoices"); } e.target.value = ""; }} />
    {baseline && plan && <div className="report-notice"><p>Freeze this revision and continue in a new editable draft?</p><button className="btn" disabled={busy} onClick={() => { void save(async () => { const p = await costApi.baseline(projectId, plan); setBaseline(false); return p; }); }}>Confirm baseline</button><button className="btn" onClick={() => setBaseline(false)}>Cancel baseline</button></div>}
    {error && <div className="banner" role="alert"><p>{error}</p><button className="btn" disabled={busy} onClick={() => { setError(""); setReload(n => n + 1); }}>Reload cost plan</button></div>}
    <p className="print-only">{ledger?.project ?? ""} · {tab === "invoices" ? "Claims / Invoices" : tab === "variations" ? "Variations" : "Cost plan"} · printed {new Date().toLocaleString("en-AU", { timeZone: "Australia/Sydney", dateStyle: "long", timeStyle: "short" })} · filters: {tab === "invoices" && (filter.supplier || filter.month || filter.line || filter.status) ? [filter.supplier && `supplier ${ledger?.packages.find(p => p.id === filter.supplier)?.title ?? ""}`, filter.month && `month ${filter.month}`, filter.line && `line ${filter.line === "unallocated" ? "Unallocated" : ledger?.lines.find(l => l.id === filter.line)?.label ?? ""}`, filter.status && `status ${filter.status.replace("_", " ")}`].filter(Boolean).join("; ") : "none"}</p>
    {ledgerError && <div className="banner" role="alert"><p>Could not load the invoice ledger. The cost plan is unaffected.</p><button className="btn" onClick={() => setLedgerReload(n => n + 1)}>Reload invoices</button></div>}
    <div role="tabpanel" id="cost-panel-invoices" aria-labelledby="cost-tab-invoices" hidden={tab !== "invoices"}>
      {tab === "invoices" && <InvoicesTab onCostLine={showCostLine} costLineIds={plan?.items.map(i => i.cost_item_id)} projectId={projectId} ledger={ledger} filter={filter} onFilter={setFilter} selected={invoice} onSelect={setInvoice} onLedger={setLedger} onSignedOut={onSignedOut} reload={() => setLedgerReload(n => n + 1)} onOpenClaim={setOpenClaim} incoming={incoming} onIncoming={() => setIncoming(null)} />}
    </div>
    <div role="tabpanel" id="cost-panel-variations" aria-labelledby="cost-tab-variations" hidden={tab !== "variations"}>{tab === "variations" && <VariationsTab projectId={projectId} ledger={ledger} reload={() => setLedgerReload(n => n + 1)} onSignedOut={onSignedOut} />}</div>
    <div role="tabpanel" id="cost-panel-plan" aria-labelledby="cost-tab-plan" hidden={tab !== "plan"}>
    {!plan ? !error && <p role="status"><Pending delayed>Loading cost plan…</Pending></p> : <CentsContext value={decimals}><CostGrid key={projectId} projectId={projectId} reveal={reveal} plan={plan} totals={totals} packages={packages} editable={!frozen && !editing} busy={busy} quantities={quantities} onOpen={choose} onValue={saveAmount}
        onSubdivide={item => { choose(item.cost_item_id); setSplit({ base: plan, item, names: ["", ""], amounts: ["", ""], metric: "budget", residual: "explicit" }); }}
        onDetailedValue={(item, name, value) => save(() => costApi.value(projectId, plan, item.cost_item_id, name, value), false)}
        onReorder={ids => save(() => costApi.reorder(projectId, plan, ids), false)}
        onDelete={remove} onBulk={bulk} ledger={history ? null : ledger} onInvoices={showInvoices}
        onItem={(c, id, calculate, values) => save(() => costApi.item(projectId, plan, c, id, calculate, values), false)} /></CentsContext>}
    </div>
    {open && tab === "plan" && <aside className="cost-drawer" aria-label="Cost line">
      <button type="button" className="btn btn-small cost-drawer-close" onClick={close}>Close</button>
      {item && !editing && <section className="report-section"><h2>{item.label}</h2><p>{item.rationale}</p>{item.line_kind === "works" && <><h3>Included work items</h3>{item.scope_work_items?.length ? <ul>{item.scope_work_items.map(w => <li key={w.id}>{w.title}</li>)}</ul> : <p>No included work items.</p>}</>}{!item.posting && <p>Grouping line. Amounts are held on its posting children and included once in totals.</p>}</section>}
      {settings && <section className="report-section"><h2>Cost settings</h2><form className="package-scope-form" onSubmit={e => { e.preventDefault(); void save(() => costApi.settings(projectId, settings.base, settings.input)); }}><fieldset disabled={busy || stale(settings.base)}>{(["currency", "tax_rate", "price_date", "coverage", "funding_target"] as const).map(k => <div key={k}><label htmlFor={`settings-${k}`}>{words(k)}{k === "tax_rate" ? " (decimal rate, e.g. 0.10)" : ""}</label><input id={`settings-${k}`} type={k === "price_date" ? "date" : "text"} value={settings.input[k] ?? ""} onChange={e => setSettings({ ...settings, input: { ...settings.input, [k]: ["tax_rate", "price_date", "funding_target"].includes(k) ? e.target.value || null : e.target.value, funding_target_provenance: k === "funding_target" ? { source: "User entered in cost settings" } : settings.input.funding_target_provenance } })} /></div>)}<label htmlFor="settings-tax-basis">Tax basis</label><select id="settings-tax-basis" value={settings.input.tax_basis} onChange={e => setSettings({ ...settings, input: { ...settings.input, tax_basis: e.target.value } })}><option value="ex_tax">Excluding tax</option><option value="inc_tax">Including tax</option></select><button className="btn">Save cost settings</button></fieldset><button className="btn" type="button" onClick={() => setSettings(null)}>Cancel settings</button></form></section>}
      {split && <section className="report-section"><h2>Subdivide allowance</h2><p>The parent becomes a group. Existing scope references remain attached to that group. An explicit residual preserves unallocated value.</p><form className="package-scope-form" onSubmit={e => { e.preventDefault(); void save(() => costApi.subdivide(projectId, split.base, split.item, split.names.map((label, i) => ({ content: { ...content(split.item), ...(split.item.line_kind === "works" ? {package_id:"",package_stage_id:""} : {}), label, code: "", quantity: null, rate: null, unit: "", rate_basis: "" }, amount: split.amounts[i] })), split.metric, split.residual)); }}><fieldset disabled={busy || stale(split.base)}><label htmlFor="split-metric">Allocation metric</label><select id="split-metric" value={split.metric} onChange={e => setSplit({ ...split, metric: e.target.value })}>{metrics.filter(m => m !== "claimed_to_date").map(m => <option key={m} value={m}>{metricLabel[m]}</option>)}</select>{split.names.map((n, i) => <div key={i}><label htmlFor={`allocation-name-${i}`}>Allocation {i + 1} label</label><input id={`allocation-name-${i}`} required value={n} onChange={e => setSplit({ ...split, names: split.names.map((v, j) => j === i ? e.target.value : v) })} /><label htmlFor={`allocation-value-${i}`}>Allocation {i + 1} amount</label><input id={`allocation-value-${i}`} value={split.amounts[i]} onChange={e => setSplit({ ...split, amounts: split.amounts.map((v, j) => j === i ? e.target.value : v) })} /></div>)}<label htmlFor="split-residual">Unallocated value</label><select id="split-residual" value={split.residual} onChange={e => setSplit({ ...split, residual: e.target.value })}><option value="explicit">Keep explicit residual</option><option value="change_total">Change total to entered allocations</option></select><button className="btn">Save subdivision</button></fieldset><button className="btn" type="button" onClick={() => setSplit(null)}>Cancel subdivision</button></form></section>}
    </aside>}
  </section></>;
}

