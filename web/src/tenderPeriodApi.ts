import { request } from "./api";
import { sydneyInputs } from "./tenderTime";

export { clockWords, closingWords, dayWords, receiptWords, shortDate, sydneyInputs, zoneWords } from "./tenderTime";

// The tender period, slice 1 (docs/plans/2026-11-26-tender-management.md,
// section 6): the Tender sheet's read, the closing and late switch before
// Release, Release itself, a firm's decline and its contact email. Every
// status and its words are Go's; nothing here works one out.

export type TenderStatus = "draft" | "issued" | "out_to_tender" | "closed" | "awarded";
export type TendererStatus = "invited" | "sent" | "send_failed" | "opened" | "tendered" | "late" | "declined" | "withdrawn" | "successful" | "unsuccessful";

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
}

export interface Tenderer {
  firm_id: string; firm_name: string; contact: string; email: string; phone: string;
  invited: boolean; status: TendererStatus; words: string;
  sent_at?: string; send_status?: string; message_id?: string; transmittal?: number;
  linked: boolean; opened_at?: string; tendered_at?: string; submission_id?: string;
  declined_at?: string; declined_reason?: string; firm_version: number;
  /** When its newest late tender came, also when an on-time one stands. */
  late_at?: string;
}

/** One line of the receipt record at closing: a firm's tender on one side of the closing. */
export interface TenderReceipt {
  firm_id?: string; firm_name: string; lodged_at: string; late: boolean;
  /** Every file came through the firm's link; a PM's own drop is never judged late. */
  by_link: boolean;
  files: { submission_id: string; filename: string; lodged_at: string; replaced?: boolean }[];
}

export interface TenderParticulars {
  report_id?: string; report_title?: string; issue_id?: string; issue_number?: number; issued_at?: string;
  document_ids: string[]; contact?: string;
  questions_close?: string; questions_close_default?: boolean;
  validity_days?: number; valid_until?: string; rft_closes?: string;
  proposed_closes_on?: string; proposed_closes_time: string; time_zone: string;
}

export interface TenderEvent { at: string; kind: string; words: string; firm_id?: string }

export interface TenderSheet {
  package_id: string; package_title: string;
  tender: PackageTender; particulars: TenderParticulars; tenderers: Tenderer[];
  addenda: unknown[]; queries: unknown[]; history: TenderEvent[];
  release: { ready: boolean; blockers: string[]; no_email: string[] };
  /** The receipt record, from the closing on; empty before. */
  receipt: TenderReceipt[];
}

/** A closing as the screen sends it: a date ("" for none) and "HH:MM", Sydney time. */
export interface Closing { closes_on: string | null; closes_time: string; accept_late: boolean }

const base = (project: string, pkg: string) => `/projects/${project}/packages/${pkg}/tender`;

export const tenderApi = {
  sheet: (project: string, pkg: string) => request<TenderSheet>("GET", base(project, pkg)),
  set: (project: string, pkg: string, c: Closing, version: number) => request<PackageTender>("PATCH", base(project, pkg), { ...c, version }),
  release: (project: string, pkg: string, c: Closing) => request<{ tender: PackageTender; messages: { id: string; number?: number }[] }>("POST", `${base(project, pkg)}/release`, c),
  decline: (project: string, pkg: string, firm: string, declined: boolean, reason = "") =>
    request<Tenderer>("PATCH", `/projects/${project}/procurement/packages/${pkg}/invitations/${firm}`, { declined, reason }),
  email: (project: string, pkg: string, firm: string, email: string, version: number) =>
    request<Tenderer>("PUT", `/projects/${project}/procurement/packages/${pkg}/invitations/${firm}/email`, { email, version }),
};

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

/** "Release" / "Out to tender · closes in 9 days" / "Closed · 3 tenders" / "Awarded", or "" before issue. */
export function cellWords(t: PackageTender | undefined): string {
  if (!t || t.status === "draft") return "";
  return t.status === "issued" ? "Release" : t.words;
}
