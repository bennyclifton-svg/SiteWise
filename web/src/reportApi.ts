import { request } from "./api";

export interface SavedReport { id: string; project_id: string; title: string; kind: string; package_id: string; current_draft_version_id: string }
export interface ReportReference { citation_id: string; label: "E" | "U" | "C" | "A"; anchor_id: string; basis: { text: string; source: Record<string, unknown>; material_assumption: boolean; protected_edit: boolean } }
/** What one row of a project report table is (internal/reports/golden.go RowFacts). */
export interface RowFacts { key?: string; kind?: "record" | "report" | "placeholder" | "history"; id?: string; new?: boolean; changed?: boolean[]; tones?: string[]; typed?: boolean[]; base?: string[]; flag?: "moved" | "missing"; source?: string; pos?: number }
/** A project report table the PM edits row by row. */
export interface ReportTableData { id: string; columns: string[]; rows: string[][]; display?: string; meta: RowFacts[]; hidden?: number; hidden_ids?: string[]; hidden_keys?: string[] }
export interface ReportBlock { basis?: Record<string, unknown>; table?: { columns: string[]; rows: string[][]; display?: string; id?: string; meta?: RowFacts[]; hidden?: number; hidden_ids?: string[] }; generated_text?: string; id: string; label: string; text: string; provisional: boolean; edited: boolean; conflict: boolean; source_missing: boolean; citation_ids: string[] }
export interface ReportDraft { id: string; version: number; number: number; status: string; reporting_date: string; period_from?: string; period_to?: string; period_label?: string; sections: { id: string; title: string; internal?: boolean; blocks: ReportBlock[] }[]; references: ReportReference[]; material_assumptions: ReportReference[] }
/** A combined engagement's members, each with its own RFP's controls (internal/store/report_rfp_group.go). */
export interface RfpGroupMember { package_id: string; title: string; section: string; report_id?: string; draft_version?: number; controls?: RfpControls }
export interface RfpGroupView { title: string; members: RfpGroupMember[]; left: string[] }
export interface ReportView { rfp?: RfpControls; /** An RFP or RFT draft: whether SiteWise tailored it and how many of its changes wait to be checked. */ rfp_tailor?: RfpTailor; rfp_group?: RfpGroupView; rfp_suggestion?: RfpSuggestion; report: SavedReport; draft: ReportDraft | null; stale: string[]; issues: { id: string; number: number; reporting_date: string; snapshot_sha256: string }[]; changes_since_issue: { target_id: string; kind: string; before?: string; after?: string }[]; page_fit?: PageFit }
export interface RfpTailor { tailored: boolean; drafted: number }
/** A setting SiteWise wrote when it tailored the RFP, orange until the PM keeps or edits it (internal/rfp/drafted.go). */
export interface RfpDraftMark { source: string; run?: string; doubt?: string }
export interface PageFit { pages: number; limit: number; target: number; fits: boolean; error?: string }
export interface ReportPackage { id: string; title: string; kind: string; retired_at?: string; discipline_id?: string; version: number }
// Consultant RFP editor controls (internal/rfp/controls.go).
export interface RfpCheck { id: string; label: string; text: string; blocking: boolean; control?: string; changes?: string[] }
export interface RfpChoice { value: string; label: string }
export type RfpControlKind = "choice" | "tristate" | "parts" | "number" | "text" | "date" | "money" | "stage" | "element" | "count" | "position" | "weight";
export interface RfpControl { key: string; label: string; kind: RfpControlKind; value: unknown; options?: RfpChoice[]; source: string; why?: string; help?: string; locked?: boolean; set: boolean; party?: string; owner?: string; home?: RfpHome; target?: string }
/** Where a fact: control saves (detail, header, site, determinant), or where it is changed instead (locked). */
export type RfpHome = "detail" | "header" | "site" | "determinant" | "cost_plan" | "link" | "derived";
export interface RfpGroup { id: string; title: string; /** The report section these controls edit. */ section: string; controls: RfpControl[] }
export interface RfpControls {
  /** "works" on a trade RFT; a consultant RFP leaves it out. */
  discipline: string; kind?: string; title: string; status: string;
  scale: { value: string; source: string; why: string; set: boolean };
  boundary: { start: string; end: string; source: string; confirmed: boolean; set: boolean; stages: RfpChoice[] };
  decisions: RfpCheck[]; checks: RfpCheck[]; groups: RfpGroup[];
  /** Settings SiteWise tailored and the PM has not yet kept or edited, by settings key. */
  drafted?: Record<string, RfpDraftMark>;
}
export interface RfpSuggestion { discipline: string; title: string; discipline_id: string }
export interface RfpDiscipline { id: string; title: string; status: string; discipline_ids: string[]; title_aliases: string[] }
export const reportApi = {
  list: (project: string) => request<SavedReport[]>("GET", `/projects/${project}/reports`),
  packages: (project: string) => request<{ items: ReportPackage[] }>("GET", `/projects/${project}/packages`),
  // Only a package's RFP or RFT names a package; the PMP and the project report are about the whole project.
  create: (project: string, packageId: string, kind = "rfp") => request<SavedReport>("POST", `/projects/${project}/reports`, { kind, package_id: kind === "rfp" || kind === "rft" ? packageId : "" }),
  issue: (id: string, options: { version: number; reporting_date: string; budget_disclosed: boolean; accept_stale: boolean; stale_reason: string }) => request("POST", `/reports/${id}/issue`, options),
  read: (id: string) => request<ReportView>("GET", `/reports/${id}`),
  ensure: (id: string) => request<ReportDraft>("POST", `/reports/${id}/draft`, { only_if_missing: true }),
  refresh: (id: string, useLastCompleted = false) => request<ReportDraft>("POST", `/reports/${id}/draft`, { use_last_completed: useLastCompleted }),
  edit: (id: string, target: string, text: string, version: number) => request<ReportDraft>("PUT", `/reports/${id}/edits/${encodeURIComponent(target)}`, { text, version }),
  /** One change to a project report table: a generated row by table and key, a laid row by id, a new row by table. */
  row: (id: string, change: Record<string, unknown>, version: number) => change.row
    ? request<{ draft: ReportDraft; row: string }>("PATCH", `/reports/${id}/rows/${change.row as string}`, { ...change, row: undefined, version })
    : request<{ draft: ReportDraft; row: string }>("POST", `/reports/${id}/rows`, { ...change, version }),
  /** A dropped PNG or JPEG for a report cell: saved by its bytes, answered with the line that shows it. */
  image: async (id: string, file: File) => {
    const res = await fetch(`/api/reports/${id}/images?caption=${encodeURIComponent(file.name.replace(/\.[a-z]+$/i, ""))}`, { method: "POST", body: file, credentials: "same-origin", headers: { "Content-Type": file.type || "application/octet-stream" } });
    if (!res.ok) throw new Error((await res.text()) || "The image could not be saved.");
    return res.json() as Promise<{ sha256: string; line: string }>;
  },
  imageURL: (id: string, sha: string) => `/api/reports/${id}/images/${sha}`,
  deleteRow: (id: string, row: string, version: number) => request<{ draft: ReportDraft }>("DELETE", `/reports/${id}/rows/${row}`, { version }),
  period: (id: string, period: { from: string; to: string; label: string }, version: number) => request<ReportDraft>("PUT", `/reports/${id}/period`, { ...period, version }),
	reset: (id: string, target: string, version: number) => request<ReportDraft>("DELETE", `/reports/${id}/edits/${encodeURIComponent(target)}`, { version }),
  /** view names a combined engagement's report: a member's setting then returns that report's view. */
  setting: (id: string, key: string, value: unknown, version: number, view?: string) => request<ReportView>("PUT", `/reports/${id}/settings/${encodeURIComponent(key)}`, { value, version, view }),
  /** Several settings in one write; a null value deletes that setting. */
  /** The draft as a download, laid out as the screen shows it. */
  exportURL: (id: string, format: "pdf" | "docx") => `/api/reports/${id}/export?format=${format}`,
  settings: (id: string, changes: { key: string; value: unknown | null }[], version: number, view?: string) => request<ReportView>("POST", `/reports/${id}/settings`, { changes, version, view }),
  clearSetting: (id: string, key: string, version: number, view?: string) => request<ReportView>("DELETE", `/reports/${id}/settings/${encodeURIComponent(key)}`, { version, view }),
  /** Keeps SiteWise's tailored changes as they are: the named keys, or all of them (keys omitted). */
  keepDrafted: (id: string, keys: string[] | null, version: number, view?: string) => request<ReportView>("POST", `/reports/${id}/settings/keep`, keys ? { keys, version, view } : { all: true, version, view }),
  /** Takes SiteWise's tailored changes off; a setting the PM set is never removed this way. */
  clearDrafted: (id: string, keys: string[] | null, version: number, view?: string) => request<ReportView>("POST", `/reports/${id}/settings/clear`, keys ? { keys, version, view } : { all: true, version, view }),
  /** Saves a project fact to Profile and returns the refreshed view; null clears the user's word. */
  fact: (id: string, fact: string, value: string | null, version: number) => request<ReportView>("PUT", `/reports/${id}/facts/${encodeURIComponent(fact)}`, { value, version }),
  disciplines: () => request<{ items: RfpDiscipline[] }>("GET", "/rfp/disciplines"),
  confirmDiscipline: (project: string, pkg: string, disciplineId: string, version: number) => request<ReportPackage>("PATCH", `/projects/${project}/packages/${pkg}`, { discipline_id: disciplineId, version }),
};
