import { request } from "./api";
import { requestWords } from "./requestWords";
import { sydneyInputs } from "./tenderTime";

export { clockWords, closingWords, dayWords, receiptWords, shortDate, sydneyInputs, zoneWords } from "./tenderTime";

// The tender period, slice 1 (docs/plans/2026-11-26-tender-management.md,
// section 6): the Tender sheet's read, the closing and late switch before
// Release, Release itself, a firm's decline and its contact email. Every
// status and its words are Go's; nothing here works one out.

export type TenderStatus = "draft" | "issued" | "out_to_tender" | "closed" | "awarded";
export type TendererStatus = "invited" | "sent" | "send_failed" | "opened" | "tendered" | "late" | "declined" | "withdrawn" | "successful" | "unsuccessful" | "no_tender";

export interface PackageTender {
  package_id: string; status: TenderStatus; words: string;
  released_at: string | null; closes_at: string | null; accept_late: boolean;
  version: number; firms: number; tenders: number; valid_until?: string;
  /** Where the closing stands (Go's): set, cleared by the PM, proposed from the RFT, or none. */
  closes_state: "set" | "cleared" | "proposed" | "none";
  /** Out to tender with a closing to come: every tender's figures are held until then (owner, D7). */
  held: boolean;
  /** Firms with a late tender standing. */
  late: number;
  /** Firms whose tender misses an addendum issued before it came (to check). */
  addenda_to_check: number;
  /** The live award's time, and the close-out letters still to send under it (slice 5). */
  awarded_at?: string;
  letters_unsent?: number;
  /** The tender document (tender assembly 4.1): the PM's own file, the RFP or RFT, or neither yet. */
  request_kind: "document" | "report" | "";
  request_title?: string; request_id?: string;
  /** Issued addenda; tender queries (withdrawn left out) and those still open. */
  addenda: number; queries: number; queries_open: number;
  /** A tender row exists: the Tenders tab lists it. */
  has_tender: boolean;
}

export interface Tenderer {
  firm_id: string; firm_name: string; contact: string; email: string; phone: string;
  invited: boolean; status: TendererStatus; words: string;
  sent_at?: string; send_status?: string; message_id?: string; transmittal?: number;
  linked: boolean; opened_at?: string; tendered_at?: string; submission_id?: string;
  declined_at?: string; declined_reason?: string; firm_version: number;
  /** When its newest late tender came, also when an on-time one stands. */
  late_at?: string;
  /** The firm against each issued addendum, in number order (Go's). */
  addenda: TendererAddendum[];
}

/**
 * acknowledged (its tender cites it, or the PM ticked it); to_check (its
 * tender came after the addendum and does not acknowledge it); after_tender;
 * opened / not_opened (no tender yet); not_sent (declined, or invited after).
 */
export interface TendererAddendum {
  report_id: string; number: number;
  state: "acknowledged" | "to_check" | "after_tender" | "opened" | "not_opened" | "not_sent";
  source?: "rule" | "pm" | "jev";
}

/** One answer; query_id is the tender query it answers, which the issue marks answered. Never printed. */
export interface AddendumAnswer { question: string; answer: string; query_id?: string }

/**
 * One tender query on the sheet (slice 4). The firm is the project team's
 * to see. The due date, days late and the status words are Go's.
 */
export interface TenderQuery {
  id: string; number: number; label: string; title: string; question: string;
  firm_id?: string; firm_name?: string; asked_via: "link" | "typed"; asked_on?: string; asked_at?: string;
  due?: string; due_basis?: "default" | "project" | "typed" | "questions_close"; late_days?: number;
  status: "open" | "answered" | "withdrawn"; words: string;
  private?: boolean; private_reason?: string; answered_in?: string; addendum?: number; version: number;
}
export interface AddendumDocument { id: string; number: string; title: string; revision: string; superseded?: boolean }

/** One addendum: a draft (no number) or issued and frozen. */
export interface Addendum {
  report_id: string; number?: number; status: "draft" | "issued"; title: string;
  issued_at?: string; version_id?: string;
  answers: AddendumAnswer[]; documents: AddendumDocument[];
  /** The closing it sets; the closing it replaced (issued only). */
  closes_at?: string; closes_before?: string;
  /** "1 answer · 2 documents · new closing". */
  contents: string;
  recipients: number; opened_by: number; version: number;
  /** A draft: the firms on the package its wording names (Go's), for the PM to check before Issue. */
  name_warnings?: string[];
  /** Issued over that warning: who checked the wording, and when. */
  names_checked?: { by: string; at: string; firms: string[] };
}

/** Inside 5 working days of closing: how many are left, and the extension Go offers. */
export interface AddendumWindow { working_days_left: number; extend_to: string }

/** One line of the receipt record at closing: a firm's tender on one side of the closing. */
export interface TenderReceipt {
  firm_id?: string; firm_name: string; lodged_at: string; late: boolean;
  /** Every file came through the firm's link; a PM's own drop is never judged late. */
  by_link: boolean;
  files: { submission_id: string; filename: string; lodged_at: string; replaced?: boolean }[];
}

export interface TenderParticulars {
  report_id?: string; report_title?: string;
  /** The issued request's kind: an RFP takes proposals, an RFT tenders (F61). */
  request?: "rfp" | "rft";
  request_kind: "document" | "report" | "";
  /** The PM's own tender document, when that is the tender document. */
  request_document?: { id: string; title: string };
  issue_id?: string; issue_number?: number; issued_at?: string;
  document_ids: string[]; contact?: string;
  questions_close?: string; questions_close_default?: boolean;
  validity_days?: number; valid_until?: string; rft_closes?: string;
  proposed_closes_on?: string; proposed_closes_time: string; time_zone: string;
}

export interface TenderEvent { at: string; kind: string; words: string; firm_id?: string }

export interface TenderSheet {
  package_id: string; package_title: string;
  tender: PackageTender; particulars: TenderParticulars; tenderers: Tenderer[];
  addenda: Addendum[]; addendum_draft?: Addendum; addendum_window?: AddendumWindow;
  queries: TenderQuery[]; history: TenderEvent[];
  release: { ready: boolean; blockers: string[]; no_email: string[] };
  /** The receipt record, from the closing on; empty before. */
  receipt: TenderReceipt[];
  /** Close-out letters (slice 5): once awarded, or when letters went under an award since undone. */
  close_out?: TenderCloseOut;
  /** Clarifications sent, oldest first. */
  clarifications: TenderLetter[];
}

/** One clarification or close-out letter sent: a message in Messages, with its TR number. */
export interface TenderLetter {
  kind: "clarification" | "award" | "unsuccessful";
  firm_id: string; firm_name: string; message_id: string; number: number; sent_at: string;
  send_status: string; award_id?: string;
  /** Sent under an award since undone: it stays sent. */
  earlier?: boolean;
}

/** One close-out letter with Go's wording, and the letter already sent to that firm if one was. */
export interface CloseOutLetter {
  kind: "award" | "unsuccessful"; firm_id: string; firm_name: string; email: string;
  subject: string; body: string; sent?: TenderLetter;
  /** The letter sent to this firm was the other kind, under an award since undone; Go's words say so. */
  other?: boolean; words?: string;
}

export interface TenderCloseOut {
  awarded: boolean; awarded_at?: string;
  /** The award letter first, then the unsuccessful notices. */
  letters: CloseOutLetter[]; unsent: number;
  /** Firms that get nothing: they did not tender, declined or withdrew. */
  no_letter: string[];
  /** Letters sent under an award since undone. */
  earlier: TenderLetter[];
  /** An award letter went to another firm under an earlier award; none goes again. */
  award_letter_gone?: TenderLetter;
}

/**
 * The tender's assembly as the Tender page writes it (PATCH …/tender): the
 * whole list, the tender document (the RFP or RFT, or one of the project's
 * documents), the questions close (null for SiteWise's default), the
 * closing (closes_on "" or null for none) and the late switch.
 */
export interface TenderAssembly {
  document_ids?: string[];
  request?: { kind: "document"; document_id: string } | { kind: "report" };
  questions_close?: string | null;
  closes_on?: string | null; closes_time?: string;
  accept_late?: boolean;
}

/** A closing as the screen sends it: a date ("" for none) and "HH:MM", Sydney time. */
export interface Closing { closes_on: string | null; closes_time: string; accept_late: boolean }

const base = (project: string, pkg: string) => `/projects/${project}/packages/${pkg}/tender`;

export const tenderApi = {
  sheet: (project: string, pkg: string) => request<TenderSheet>("GET", base(project, pkg)),
  set: (project: string, pkg: string, c: Closing, version: number) => request<PackageTender>("PATCH", base(project, pkg), { ...c, version }),
  /** The tender's assembly before Release (plan 4.1): only the parts named are written. */
  assemble: (project: string, pkg: string, a: TenderAssembly, version: number) => request<PackageTender & { change_id?: string }>("PATCH", base(project, pkg), { ...a, version }),
  /** Puts back one assembly write through the change log (its change_id). */
  undo: (project: string, change: string) => request<{ undone: boolean }>("POST", `/projects/${project}/changes/${change}/undo`, {}),
  /** Starts a tender on a package, a catalogue discipline or a title of the PM's own; idempotent per package. */
  create: (project: string, body: { package_id: string } | { discipline_id: string } | { title: string; kind: "works" | "services" }) =>
    request<{ package: { id: string; title: string; kind: string }; tender: PackageTender }>("POST", `/projects/${project}/tenders`, body),
  release: (project: string, pkg: string, c: Closing) => request<{ tender: PackageTender; messages: { id: string; number?: number }[] }>("POST", `${base(project, pkg)}/release`, c),
  decline: (project: string, pkg: string, firm: string, declined: boolean, reason = "") =>
    request<Tenderer>("PATCH", `/projects/${project}/procurement/packages/${pkg}/invitations/${firm}`, { declined, reason }),
  email: (project: string, pkg: string, firm: string, email: string, version: number) =>
    request<Tenderer>("PUT", `/projects/${project}/procurement/packages/${pkg}/invitations/${firm}/email`, { email, version }),
  /** A new draft addendum, or added to the one open. */
  draftAddendum: (project: string, pkg: string, d: AddendumDraft) => request<Addendum>("POST", `${base(project, pkg)}/addenda`, d),
  /** The parts named, replaced on the draft. */
  editAddendum: (project: string, pkg: string, rep: string, d: AddendumDraft, version: number) => request<Addendum>("PATCH", `${base(project, pkg)}/addenda/${rep}`, { ...d, version }),
  discardAddendum: (project: string, pkg: string, rep: string) => request<void>("DELETE", `${base(project, pkg)}/addenda/${rep}`),
  /** The PM's press of Issue: to every firm not declined, or nothing. */
  issueAddendum: (project: string, pkg: string, rep: string, namesChecked = false) =>
    request<{ addendum: Addendum; messages: { id: string; number?: number }[] }>("POST", `${base(project, pkg)}/addenda/${rep}/issue`, namesChecked ? { names_checked: true } : {}),
  /** A query the PM types in: a register row (delivery.add), so it has Undo there. */
  addQuery: (project: string, pkg: string, question: string, firm: string) =>
    request<{ change_id?: string }>("POST", `/projects/${project}/ops`, { area: "delivery", ops: [{ op: "delivery.add", fields: { kind: "tender_query", package: pkg, question, ...(firm ? { firm } : {}) } }] }),
  acknowledge: (project: string, sub: string, addendum: string, acknowledged: boolean) =>
    request<Tenderer>("PUT", `/projects/${project}/submissions/${sub}/acknowledgements`, { addendum, acknowledged }),
  /** The PM's press of Send in Close-out letters: every letter still to send, the award letter first. */
  closeOut: (project: string, pkg: string, letters: { firm_id: string; body: string }[]) =>
    request<{ messages: { id: string; number?: number; firm_id?: string }[] }>("POST", `${base(project, pkg)}/close-out`, { letters }),
  /** The tender record PDF, printed from the records now. */
  recordUrl: (project: string, pkg: string) => `/api${base(project, pkg)}/record`,
};

/** A clarification's subject: "Clarification: Main Works tender", or "… proposal" on an RFP. */
export function clarificationSubject(pkg: string, request?: string): string {
  return `Clarification: ${pkg} ${requestWords(request).one}`;
}

/** A clarification's neutral opening: to one firm, about its own tender (or proposal) only. */
export function clarificationNote(firm: string, pkg: string, request?: string): string {
  const one = requestWords(request).one;
  return `${firm},

We are reviewing your ${one} for ${pkg} and ask you to clarify the following, about your own ${one} only. Please reply to this email in writing.

1. 
`;
}

/** A draft addendum's parts as the dialog sends them; closes_on null for none. */
export interface AddendumDraft { answers?: AddendumAnswer[]; document_ids?: string[]; closes_on?: string | null; closes_time?: string }

/**
 * The closing the sheet and the Release dialog start from, by Go's
 * closes_state: the tender's own when set; blank when cleared or none; the
 * issued RFT's date at the default time when proposed.
 */
export function startingClosing(s: TenderSheet): Closing {
  if (s.tender.closes_at) {
    const { on, time } = sydneyInputs(s.tender.closes_at);
    return { closes_on: on, closes_time: time, accept_late: s.tender.accept_late };
  }
  const proposed = s.tender.closes_state === "proposed";
  return { closes_on: proposed ? s.particulars.proposed_closes_on || null : null, closes_time: s.particulars.proposed_closes_time || "17:00", accept_late: s.tender.accept_late };
}

/**
 * "Draft" (a tender row, no tender document yet) / "Release" / "Out to
 * tender · closes in 9 days" / "Closed · 3 tenders" / "Awarded", or "" with
 * no tender row and nothing issued (tender assembly 4.4).
 */
export function cellWords(t: PackageTender | undefined): string {
  if (!t) return "";
  if (t.status === "draft") return t.has_tender ? "Draft" : "";
  return t.status === "issued" ? "Release" : t.words;
}
