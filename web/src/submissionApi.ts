import { ApiError, request } from "./api";
import type { TenderTable } from "./tender/tenderApi";
import type { PackageTender, TendererStatus } from "./tenderPeriodApi";

// Money is an exact decimal string from the server; null is unknown. The
// browser never sums it: every total arrives computed.
export type Money = string | null;
export type CellState = "" | "priced" | "not_priced" | "included" | "excluded";
export type SubmissionStatus = "reading" | "received" | "needs_review" | "awarded" | "unsuccessful" | "superseded" | "withdrawn" | "not_proposal";

export interface ScheduleItem { custom?: boolean; unit?: string; key: string; kind: "stage" | "element" | "option" | "reimbursable" | "rate" | "criterion"; label: string; detail?: string; base: boolean; ordinal: number; source: string; retired: boolean }
export interface Cell { id: string; item_key: string; label: string; state: CellState; basis?: string; page?: number; passage?: string; band: "green" | "amber" | "blank" | "grey"; decided_by: "rule" | "jev" | "user"; amount: Money }
export interface Firm { id: string; name: string; abn: string; address: string; contact: string; email: string; phone: string; status: "draft" | "confirmed"; version: number }
export interface Submission { id: string; project_id: string; package_id: string; firm_id: string; document_id: string; filename: string; kind: string; status: SubmissionStatus; received_on: string; superseded_by: string; gst_basis: string; flags: string[]; created_at: string; version: number;
  /** The server's time it was lodged by link in a released tender. */ lodged_at?: string }
export interface Totals { base_total: Money; known_base: Money; not_priced: number; unread: number; options_total: Money; others_total: Money; stated_total: Money; gap: Money; lowest: boolean }
export interface FieldDecision { field: string; value: string; band: "green" | "amber" | "blank" | "grey"; decided_by: "rule" | "jev" | "user" }
export interface BuilderDetail { text: string; relationship: string; section_page: number }
export interface BuilderSection { key: string; label: string; summary?: string; details: BuilderDetail[] }
export interface BuilderReview { ex_gst: Money; inc_gst: Money; basis: string; sources: string[]; issues: string[]; sections: BuilderSection[] }
export interface QuoteFee { id: string; label: string; printed: string; amount: Money; role: string; page: number; source: string; heading: string; suggestion?: string }
export interface QuoteReview { fees: QuoteFee[]; coverage: Record<string, {fee_id: string; status: string}>; issues: string[]; terms?: {kind: string; heading: string; text: string; page: number}[] }
export interface AppointmentRow { id: string; label: string; amount: Money; state: CellState; included: boolean; quote_id?: string; item_key?: string; keys: string[]; source_label?: string; source?: string; page?: number; mapping_suggested?: boolean; alternative?: boolean; printed?: string }
export interface Column { appointment_rows?: AppointmentRow[]; appointment_total?: Money; appointment_basis?: "reconciled" | "listed"; quote?: QuoteReview; award_stages?: QuoteFee[]; builder?: BuilderReview; undo_alignment: boolean; submission: Submission; firm: Firm | null; cells: Record<string, Cell>; others: Cell[]; totals: Totals; needs_review: boolean; fields: Record<string, FieldDecision> }
export interface AwardLine { cost_item_id?: string; label: string; item_keys: string[]; price_ids: string[]; quote_ids?: string[]; amount: Money; invoiced: boolean; under?: string }
export interface Award { id?: string; submission_id: string; firm_name: string; parent_label: string; parent_item_id?: string; budget: Money; total: Money; lines: AwardLine[]; created_at?: string; locked: boolean }
// A combined engagement's table: its disciplines in Procurement order (each
// row key starts with the member's key) and the rows of members who left.
export interface GroupTable { members: { package_id: string; key: string; title: string }[]; left: ScheduleItem[] }
export interface PriceTable { builder?: boolean; package_id: string; title: string; discipline_id: string; lifecycle_status: string; items: ScheduleItem[]; columns: Column[]; earlier: Submission[]; award: Award | null; group?: GroupTable;
  /** The two tender tables (as tendered; adds and subs). */
  tender?: TenderTable;
  /** Set while the package holds its tenders' figures until closing: no column carries a figure. */
  held_until?: string;
  /** Whether each held tender (by submission) could be read: read, reading or unreadable. */
  held_read?: Record<string, string> }
/** A firm on a Procurement row: a proposal, or a firm the PM invited before
 * its quote arrived (status "invited": no submission, nothing to price). */
export interface FirmCard { submission_id: string; firm_id?: string; invited_on?: string; firm_name: string; filename: string; received_on: string; status: SubmissionStatus | "invited"; base_total: Money; known_base: Money; stated_total: Money; not_priced: number; unread: number; lowest: boolean; needs_review: boolean; flags: string[]; pi_expires_on?: string; pi_expired?: boolean; pi_limit_cents?: number; /** Unplaced and filed as a combined discipline ("Services Engineer"). */ combined?: boolean; /** Tender-read: the figure is the like-for-like total. */ like_for_like?: boolean; /** The firm holds a live guest link to the row's RFP or RFT. */ linked?: boolean; /** When that link was last opened (Sydney date). */ link_opened_on?: string; /** The row's RFP or RFT has an issue, so a link can be made. */ tender_issued?: boolean;
  /** The firm's status in its package's tender, and Go's words for it ("Sent 25 Nov"). */ tender_status?: TendererStatus; tender_words?: string;
  /** Addenda (by number) issued before this tender came that it does not acknowledge: to check. */ addenda_to_check?: number[];
  /** Set while the package holds its tenders' figures until closing: the card carries no figure. */ held_until?: string;
  /** Whether a held tender could be read: read, reading or unreadable. */ held_read?: string }
/** tenders: each live package's tender state (tender plan 6.1). */
export interface Board { packages: Record<string, FirmCard[]>; unassigned: FirmCard[]; tenders?: Record<string, PackageTender> }
export interface FirmFields { name: string; abn: string; address: string; contact: string; email: string; phone: string }
export interface ResponsePassage { ordinal: number; heading: string; page: number; excerpt: string }
export interface CriterionResponse { passages: ResponsePassage[]; rating: "" | "strong" | "acceptable" | "concern"; band: string; decided_by: string }
export interface ReportData {
  table: PriceTable;
  report: { criteria: ScheduleItem[]; columns: { submission_id: string; responses: Record<string, CriterionResponse> }[]; recommendation: string; draft: string; edited_by: string; signed_off_by: string; signed_off_at: string | null; version: number };
}
export interface AwardRequest { submission_id: string; appointment?: boolean; version?: number; lines: { label: string; item_keys: string[]; price_ids: string[]; quote_ids?: string[]; appointment_ids?: string[] }[]; total: string }

const p = (project: string) => `/projects/${project}`;

export const submissionApi = {
  appointmentRow: (project: string, sub: string, version: number, id: string, included: boolean, keys?: string[]) => request<PriceTable>("PUT", `${p(project)}/submissions/${sub}/appointment-row`, { version, id, included, keys }),
  linkDocument: (project: string, pkg: string, document_id: string, firm_id = "") => request<{ submission_id: string }>("POST", `${p(project)}/procurement/packages/${pkg}/documents`, firm_id ? { document_id, firm_id } : { document_id }),
  /** invite names a firm on a row before its quote arrives (no Jev). */
  invite: (project: string, pkg: string, firm: { firm_id: string } | { name: string }) =>
    request<{ package_id: string; firm_id: string; firm_name: string }>("POST", `${p(project)}/procurement/packages/${pkg}/invitations`, firm),
  uninvite: (project: string, pkg: string, firm: string) => request<void>("DELETE", `${p(project)}/procurement/packages/${pkg}/invitations/${firm}`),
  /** correctInvitation puts the firm the PM meant in an invited firm's cell (no Jev). */
  correctInvitation: (project: string, pkg: string, firm: string, to: { firm_id: string } | { name: string }) =>
    request<{ package_id: string; firm_id: string; firm_name: string }>("PUT", `${p(project)}/procurement/packages/${pkg}/invitations/${firm}`, to),
  row: (project: string, pkg: string, key: string, label: string, section: string, unit = "") => request<PriceTable>("PUT", `${p(project)}/procurement/packages/${pkg}/comparison-row`, { key, label, section, unit }),
  align: (project: string, sub: string, version: number, target: string, price_ids: string[], undo = false, exclude = false) => request<PriceTable>("POST", `${p(project)}/submissions/${sub}/alignment`, { version, target, price_ids, undo, exclude }),
  board: (project: string) => request<Board>("GET", `${p(project)}/procurement/board`),
  table: (project: string, pkg: string) => request<PriceTable>("GET", `${p(project)}/procurement/packages/${pkg}/prices`),
  setCell: (project: string, sub: string, key: string, state: CellState, amount = "", note = "") =>
    request<PriceTable>("PUT", `${p(project)}/submissions/${sub}/cells/${encodeURIComponent(key)}`, { state, amount, note }),
  edit: (project: string, sub: string, edit: { package_id?: string; firm_id?: string; firm?: FirmFields; status?: string; received_on?: string }) =>
    request<PriceTable>("PATCH", `${p(project)}/submissions/${sub}`, edit),
  addFirm: (project: string, pkg: string, firm: { firm_id: string } | { firm: FirmFields }) =>
    request<PriceTable>("POST", `${p(project)}/procurement/packages/${pkg}/firms`, firm),
  firms: (q: string) => request<{ firms: Firm[] }>("GET", `/firms?q=${encodeURIComponent(q)}`),
  previewAward: (project: string, pkg: string, a: AwardRequest) => request<Award>("POST", `${p(project)}/procurement/packages/${pkg}/award/preview`, a),
  award: (project: string, pkg: string, a: AwardRequest) => request<PriceTable>("POST", `${p(project)}/procurement/packages/${pkg}/award`, a),
  undoAward: (project: string, pkg: string) => request<PriceTable>("DELETE", `${p(project)}/procurement/packages/${pkg}/award`),
  report: (project: string, pkg: string) => request<ReportData>("GET", `${p(project)}/procurement/packages/${pkg}/report`),
  rate: (project: string, pkg: string, sub: string, key: string, rating: string) =>
    request<ReportData>("PUT", `${p(project)}/procurement/packages/${pkg}/submissions/${sub}/ratings/${encodeURIComponent(key)}`, { rating }),
  recommend: (project: string, pkg: string, text: string, signOff: boolean) =>
    request<ReportData>("PUT", `${p(project)}/procurement/packages/${pkg}/report`, { text, sign_off: signOff }),
  fileURL: (project: string, sub: string, page?: number) => `/api${p(project)}/submissions/${sub}/file?view=1${page ? `#page=${page}` : ""}`,
  exportURL: (project: string, pkg: string, format = "") => `/api${p(project)}/procurement/packages/${pkg}/prices/export${format ? `?format=${format}` : ""}`,
  responseFormURL: (report: string) => `/api/reports/${report}/response-form`,
};

/** uploadProposal files one proposal dropped on a package row: into an
 * existing column, onto an invited firm's cell (that firm's), or the row. */
export function uploadProposal(project: string, pkg: string, file: File, submissionId = "", firmId = ""): Promise<{ submission_id: string }> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", `/api${p(project)}/procurement/packages/${pkg}/submissions?name=${encodeURIComponent(file.name)}${submissionId ? `&submission_id=${encodeURIComponent(submissionId)}` : ""}${firmId ? `&firm_id=${encodeURIComponent(firmId)}` : ""}`);
    xhr.withCredentials = true;
    xhr.onload = () => xhr.status === 201 ? resolve(JSON.parse(xhr.responseText)) : reject(new ApiError(xhr.status, xhr.responseText.trim() || "Upload failed"));
    xhr.onerror = () => reject(new ApiError(0, "Upload interrupted. Drop the file again."));
    xhr.send(file);
  });
}

export const STATUS_WORDS: Record<SubmissionStatus | TendererStatus, string> = {
  reading: "Reading…", received: "Received", needs_review: "Needs review", awarded: "Awarded", unsuccessful: "Unsuccessful",
  superseded: "Superseded", withdrawn: "Withdrawn", not_proposal: "Not a proposal", invited: "Invited",
  // An invited firm's place in the tender period (tender plan 6.1).
  sent: "Sent", send_failed: "Not sent", opened: "Opened", tendered: "Tendered", late: "Late", declined: "Declined", successful: "Successful", no_tender: "Did not tender",
};

export const FLAG_WORDS: Record<string, string> = {
  ocr_review: "Read from scanned pages: check the figures against the PDF, especially handwriting.",
  incomplete_text: "Some pages could not be read. Missing fees remain unknown; check the PDF.",
  shared_fee: "The same quoted fee was selected for several rows. Counted once; check which scope it covers.",
  rates_only: "Hourly rates only: no lump sum is offered.",
  options_ab: "Prices more than one option (A and B): check which one is compared.",
  gst_not_stated: "GST basis not stated; read as excluding GST.",
  gst_inc_normalised: "Quoted including GST; shown ex GST (÷ 1.1).",
  total_gap: "The firm's stated total differs from its items.",
  no_text: "No readable text: type the prices from the file.",
  no_schedule: "The package has no schedule yet.",
  response_form: "Returned on the response form: read row by row.",
  abn_invalid: "The printed ABN fails the ABN checksum, so it was not recorded. Ask the firm for its ABN.",
  monthly_fee: "A fee row is worded per month. Check whether its amount is per month or for the whole stage before awarding.",
};
