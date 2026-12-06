import { request } from "./api";

// The register. Reads come
// from GET /delivery; every write goes through POST /ops in area delivery,
// so each screen action has one Undo.

export interface DeliveryContent {
  kind: string; title: string; status: string; owner_text: string;
  baseline_date: string | null; target_date: string | null; forecast_date: string | null; actual_date: string | null; as_of: string | null;
  package_id: string; work_item_id: string; stage_id: string; system_id?: string;
  details: Record<string, unknown>;
}
export interface Reading { id: string; document_id: string; document: string; decided_by: string; band: string; basis?: string; filed_on?: string; field?: "answers" | "evidence" }
export interface DeliveryRecord extends DeliveryContent {
  owner_user_id?: string;
  id: string; version: number; origin: string; review_status: string; meaning: string; source_proposal_key?: string;
  number?: number; with?: string; late_days?: number; readings?: Reading[];
  /** How a worked-out due date was reached (Go): SiteWise's default, the project's period, or typed. */
  due_basis?: "default" | "project" | "typed" | "questions_close";
  /** A tender query's status in words (Go): "Answered in Addendum 1", "Answered privately". */
  status_words?: string;
  /** The package a tender query is on (Go). */
  package_title?: string;
  /** An RFI's attached documents as the RFP transmittal's rows (Go). */
  transmittal?: string[][];
  /** An RFI's mail: what went out and the filed replies in its thread, oldest first (Go). */
  thread?: ThreadMessage[];
  /** Who in the team added the row (Go): their email, or "a former team member". */
  raised_by_member?: string;
  /** The responses written on the item, oldest first, and when it last moved (Go). */
  messages?: ItemMessage[];
  last_activity?: string;
  /** Who the item is addressed to (Go): outside addresses, whether each has opened or signed in. */
  addressees?: { email: string; role: "raiser" | "responder" | "to" | "cc"; outside?: boolean; claimed?: boolean; opened?: string }[];
  provenance: { actor?: string; at?: string; last_edited_by?: string; last_edited_at?: string; proposal?: { kind: string; draft: boolean; label: string };
    sources?: { document_id?: string; filename?: string; excerpt?: string; page?: number }[];
    status_history?: { from: string; status: string; at: string; from_kind?: string; kind?: string }[];
    initial_status?: string;
    // A consent condition's reading and the notices that wrote it.
    reading?: { fields?: Record<string, { value: string; band: string; decided_by: string }> };
    flag?: string; deferred_commencement?: boolean };
}
/** What a formal response decided: the kind's own result, as the item holds it. */
export interface ItemResult {
  outcome: string; days_granted?: number | null; approved_cents?: number | null; reasons?: string; assessed_on?: string | null;
  /** Go's: an approved amount above the approval limit waits for the principal. */
  held?: boolean; approved_by?: string; approved_on?: string | null;
}
/** One response on an item. A formal one carries its result; a later formal one supersedes it. */
export interface ItemMessage {
  id: string; at: string; author: string; side: "host" | "party"; recorded_for?: string; body: string;
  formal?: boolean; result?: ItemResult | null; superseded?: boolean; to?: string[]; cc?: string[];
  documents?: { id: string; title: string }[];
}
/** A response as the sheet sends it. A result makes it formal. */
export interface ResponseBody {
  body: string; from?: string; to?: string[]; cc?: string[]; document_ids?: string[]; result?: Record<string, unknown>;
  /** A variation claim's approved amount in dollars, as typed; Go turns it into cents. */
  approved?: string;
}
/** One message of an RFI's thread, as the sheet's history shows it. */
export interface ThreadMessage {
  id: string; direction: "in" | "out"; at: string;
  /** The recipients of what went out; the sender of a reply. */
  with: string;
  number?: number; send_status?: "" | "queued" | "sent" | "failed";
  /** A reply's first lines, plain text. */
  excerpt?: string;
  /** Documents that went out, or a reply's attachments. */
  documents: number;
  /** The document a reply's text was filed as, and its possible answer on this RFI. */
  body_document?: string; reading?: string;
}
/** What is particular to an RFI. To, Cc and Subject are what its sheet sends. */
export interface RFIDetails {
  question?: string; answer?: string; ref?: string; raised_by?: string; raised_on?: string | null;
  answer_documents?: string[]; due_typed?: boolean; sent_message_id?: string;
  to?: string[]; cc?: string[]; subject?: string;
  /** Fields chat drafted, each with where it came from: to check until edited or confirmed. */
  drafted?: Record<string, string> | null;
}
/** A consent condition's details: the notice's own number and words, and what the PM edits. */
export interface ConditionDetails {
  consent_ref?: string; number?: string; heading?: string; text?: string; stage?: string; stage_heading?: string;
  discipline?: string; evidence_needed?: boolean | null;
  evidence?: { document_id: string; linked_by: string; linked_at: string }[] | null;
  source?: { document_id: string; page: number } | null; rfp?: { report_id: string; stage: string; line_id: string } | null;
}
export interface ConsentRead {
  document_id: string; title: string; status: "queued" | "reading" | "done" | "failed"; error?: string; rows: number;
  notice?: { consent_ref: string; mod_ref?: string; determined?: string; conditions: number; gaps: string[] };
}
export interface RegisterKind { kind: string; rows: number; open: number; to_check: number }
export interface AlsoOpen { system: string; label: string; spec_unknowns: number; exclusions: number; exclusion_packages: string[]; main_works_exclusions: number; main_works_package?: string }
export interface RegisterView {
  items: DeliveryRecord[]; kinds: RegisterKind[];
  response_days: number; response_typical: boolean; calendar: "program" | "weekdays"; today: string;
  /** Calendar days to assess an EOT claim; typical while it is SiteWise's default. */
  eot_days: number; eot_typical: boolean;
  /** The project's approval limit in cents, when one is set. */
  approval_limit_cents?: number;
  /** The agreed completion date, the days granted on EOT claims and the date after them (Go). */
  completion: Completion;
  systems: { id: string; label: string }[]; also_open?: AlsoOpen;
  consents?: ConsentRead[]; consent?: { number?: string; date?: string; lapse_date?: string };
  /** True where the server has outside parties switched on: items can be addressed and lodged. */
  parties?: boolean;
  /** The correspondence types' words: guidance in each field and each result's standard wording. */
  types?: CorrespondenceType[];
  /** Why the RFI sheet's Send is off on this server, in Go's words; absent when sending is set up. */
  send_off?: string;
}
/** One correspondence type's words (knowledge/correspondence/types.yaml). */
export interface CorrespondenceType {
  kind: string; label: string; plural: string; period: string; guidance: Record<string, string>;
  results: { id: string; label: string; words: string }[];
}
/** The project's agreed completion and the days granted, computed by Go; unknown stays unknown. */
export interface Completion { agreed?: string; days_granted: number; adjusted?: string; claims: number }
/** An EOT claim's result, as recorded. */
export interface EOTResult { outcome: "granted" | "granted_in_part" | "rejected" | "more_information"; days_granted?: number | null; reasons?: string; assessed_on?: string | null }
/** A received item's details: a notice of delay, an EOT claim or a letter. */
export interface ClaimDetails {
  /** "out" when the host raised it with another party; received otherwise. */
  direction?: "in" | "out";
  ref?: string; raised_by?: string; received_on?: string | null; cause?: string; delay_from?: string | null; delay_to?: string | null;
  days_claimed?: number | null; notice_id?: string; message_id?: string; due_typed?: boolean; result?: EOTResult | null;
  body?: string; answer?: string;
  /** The variation claim whose time an EOT claim carries. */
  variation_item_id?: string;
  /** The message the item went out on (Go's). */
  sent_message_id?: string;
  /** Fields chat drafted, each with where it came from: to check until edited or confirmed. */
  drafted?: Record<string, string> | null;
}
/** A variation claim as it was lodged. The Cost Plan's variation, once made, is the record of the money. */
export interface VariationClaimDetails {
  direction?: "in" | "out"; ref?: string; raised_by?: string; received_on?: string | null; description?: string;
  claimed_cents?: number | null; days_claimed?: number | null; message_id?: string; eot_item_id?: string; variation_id?: string;
  result?: ItemResult | null;
  drafted?: Record<string, string> | null;
}
/** "$12,500.00" from whole cents; "an amount not given" when there is none. */
export function centsWords(c?: number | null): string {
  if (c == null) return "an amount not given";
  const sign = c < 0 ? "-" : "", n = Math.abs(c);
  return `${sign}$${Math.floor(n / 100).toLocaleString("en-AU")}.${String(n % 100).padStart(2, "0")}`;
}
/** Cents as a plain dollar figure for a form or an operation: "12500.00". */
export const centsText = (c?: number | null) => (c == null ? "" : `${c < 0 ? "-" : ""}${Math.floor(Math.abs(c) / 100)}.${String(Math.abs(c) % 100).padStart(2, "0")}`);

/**
 * A tender query's details. The firm is the project
 * team's to see and goes to no other firm. How it came, the addendum that
 * answered it and how its due date was reached are Go's.
 */
export interface QueryDetails {
  question?: string; firm_id?: string; raised_by?: string; asked_via?: "link" | "typed"; asked_on?: string | null; asked_at?: string;
  private?: boolean; private_reason?: string; answered_in?: string; due_basis?: string; due_typed?: boolean;
}

/** The register's gates in project order, and their Due words. */
export const GATES: [string, string][] = [["before_cc", "Before CC"], ["before_work", "Before work starts"], ["during_works", "During works"],
  ["before_occupation", "Before OC"], ["before_subdivision", "Before SC"], ["ongoing", "Ongoing after occupation"], ["throughout", "Throughout"]];
export interface OpCall { op: string; fields: Record<string, unknown> }
export interface OpsReply { change_id?: string; undo: { kind: string } }

export const deliveryApi = {
  view: (project: string, system = "") =>
    request<RegisterView>("GET", `/projects/${project}/delivery${system ? `?system=${encodeURIComponent(system)}` : ""}`),
  ops: (project: string, ops: OpCall[]) => request<OpsReply>("POST", `/projects/${project}/ops`, { area: "delivery", ops }),
  /** Read conditions: queues the background read of a filed notice. */
  readNotice: (project: string, documentId: string) => request<{ status: string }>("POST", `/projects/${project}/delivery/imports`, { document_id: documentId }),
  undo: (project: string, change: string) => request<{ undone: boolean }>("POST", `/projects/${project}/changes/${change}/undo`, {}),
  /** A response on an item; with a result it is formal. Frozen once written: no Undo. */
  respond: (project: string, item: string, body: ResponseBody & { version: number }) => request<DeliveryRecord>("POST", `/projects/${project}/delivery/${item}/messages`, body),
  /** Records the principal's approval of a held result (an owner's press). */
  approve: (project: string, item: string, version: number) => request<DeliveryRecord>("POST", `/projects/${project}/delivery/${item}/approve`, { version }),
  /** Sets who an item is addressed to; with notify, links and mails each outside address. */
  address: (project: string, item: string, body: { to: string[]; cc: string[]; responder: string; notify: boolean }) =>
    request<{ outside: string[]; notified: number }>("PUT", `/projects/${project}/delivery/${item}/addressees`, body),
  /** Puts a variation claim on the Cost Plan, on a package's live contract. */
  toCostPlan: (project: string, item: string, version: number, pkg: string) => request<DeliveryRecord>("POST", `/projects/${project}/delivery/${item}/variation`, { version, package: pkg }),
};

/** "RFI-007" */
export const rfiNumber = (n?: number) => (n ? `RFI-${String(n).padStart(3, "0")}` : "");

const PREFIX: Record<string, string> = { delay_notice: "NOD", eot_claim: "EOT", letter: "LTR", tender_query: "TQ", instruction: "INS", variation_claim: "VC" };
/** A numbered row's number as shown: RFI-007, EOT-4, NOD-2, LTR-1, TQ-3; "" for a kind with no number. */
export const numberLabel = (kind: string, n?: number) => (kind === "rfi" ? rfiNumber(n) : n && PREFIX[kind] ? `${PREFIX[kind]}-${n}` : "");

/** Today in Sydney, YYYY-MM-DD: the raised date of an RFI typed in the grey row. */
export function sydneyToday(): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: "Australia/Sydney", year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date());
}
