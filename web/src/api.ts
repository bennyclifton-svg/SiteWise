// Thin client for the Go API. Every call is same-origin with the session
// cookie; the browser adds the Origin header the server checks on mutations.

export type Band = "green" | "amber" | "blank" | "grey";
export type DecidedBy = "rule" | "jev" | "user";
export type Status = "pending" | "filed" | "not_filed" | "split";
/** Whether the project profile reads a document: automatic follows its kind. */
export type ReadSetting = "auto" | "read" | "skip";

export interface Field {
  field: string;
  value: string;
  band: Band;
  decided_by: DecidedBy;
  confidence?: number;
}

export interface Doc {
	visual_title?: string;
	visual_status?: "queued" | "reading" | "ready" | "unavailable" | "not_requested";
  id: string;
  project_id: string;
  filename: string;
  status: Status;
  text_pages?: number;
  text_empty_pages?: number;
  text_source_version?: string;
  text_status?: "queued" | "leased" | "done" | "failed";
  profile_read?: ReadSetting;
  reason?: string;
  number?: string;
  revision?: string;
  supersedes_id?: string;
  created_at: string;
  fields: Field[];
  source_id?: string;
  source_filename?: string;
  sheet_page?: number;
  sheet_total?: number;
  /** can_split: the automatic split stopped on a page it could not confirm, so the user may split the set by hand. */
  expansion?: { source_id: string; page_count: number; status: "pending" | "complete" | "review"; reason?: string; manual?: boolean; can_split?: boolean };
  /** A tender sealed until closing (owner, 26 Nov 2026): only that it came, when, its size and whether it could be read. */
  sealed?: { closes_at: string; lodged_at: string; bytes: number; read: "read" | "reading" | "unreadable" };
  /** Comments with words on this document that have not been sent; absent when none. */
  unsent_comments?: number;
}

export interface Project {
  id: string;
  name: string;
  /** Typed site address, else the profile's reading; "" when unknown. */
  address?: string;
  /** Filings in the register (not void, superseded or split). */
  documents?: number;
  /** Profile values whose sources differ. */
  sources_differ?: number;
  created_at?: string;
  /** Newest filing; absent before the first. */
  last_filed?: string;
  archived?: boolean;
}

export interface DocumentList {
  cursor: number;
  project: Project;
  documents: Doc[];
}

export interface Option {
  id: string;
  label: string;
}

export interface Catalog {
  kinds: Option[];
  disciplines: Option[];
  lifecycle: Option[];
  /** Procurement trades and supplies; filing keeps `disciplines`. */
  trades?: Option[];
  /** Kinds the profile reads when a document's setting is automatic. */
  profile_read_kinds?: string[];
}

/** Event payload for filing, correction and not_filed. */
export interface DocEvent {
	project_id?: string;
  document_id: string;
  status: Status;
  reason?: string;
  fields?: Field[];
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      method,
      credentials: "same-origin",
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, "Can't reach SiteWise. Check your connection and try again.");
  }
  if (!res.ok) {
    const text = (await res.text()).trim();
    throw new ApiError(res.status, text || res.statusText);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export interface VisualReview {
  status: "not_requested" | "queued" | "reading" | "ready" | "unavailable";
  elapsed_ms: number;
  result: { pages?: number; images?: {label: string; page: number; data: string}[]; suggestions?: Record<string, {value: string; page: number}> };
}

export type SignInProvider = "google" | "microsoft";

export const api = {
  visualReview: (id: string) => request<VisualReview>("GET", `/documents/${id}/visual-review`),
  requestVisualReview: (id: string) => request<VisualReview>("POST", `/documents/${id}/visual-review`),
  signOut: () => request<void>("DELETE", "/session"),
  checkSession: () => request<void>("GET", "/session"),
  signIn: (token: string) => request<void>("POST", "/session", { token }),
  signInWithPassword: (email: string, password: string) => request<void>("POST", "/signin", { email, password }),
  signUp: (email: string, password: string, acceptTerms: boolean) =>
    request<void>("POST", "/signup", { email, password, accept_terms: acceptTerms }),
  acceptInvite: (token: string, password: string, acceptTerms: boolean) =>
    request<void>("POST", "/invites/accept", { token, password, accept_terms: acceptTerms }),
  // Sign in with Google or Microsoft: the buttons this server offers, and a
  // new person's one welcome screen.
  signInProviders: () => request<{ providers: SignInProvider[] }>("GET", "/auth/providers"),
  welcome: () => request<{ email: string; name: string; provider: SignInProvider }>("GET", "/auth/welcome"),
  createFromWelcome: (acceptTerms: boolean) => request<{ next: string }>("POST", "/auth/welcome", { accept_terms: acceptTerms }),
  // "Not you?": forget the waiting welcome so nobody else can finish it.
  dropWelcome: () => request<void>("DELETE", "/auth/welcome"),
  verifyEmail: (token: string) => request<void>("POST", "/email/verify", { token }),
  resendVerify: () => request<void>("POST", "/email/verify/resend"),
  account: () => request<Account>("GET", "/account"),
  setModel: (change: { enabled?: boolean; chat_model?: string; tender_model?: string; work_model?: string }) => request<ModelSwitch>("PUT", "/account/model", change),
  accountModels: () => request<{ models: ModelOption[] }>("GET", "/account/models"),
  checkout: (plan: "starter" | "team", interval: "month" | "year") =>
    request<{ url: string }>("POST", "/billing/checkout", { plan, interval }),
  billingPortal: () => request<{ url: string }>("POST", "/billing/portal"),
  team: () => request<Team>("GET", "/team"),
  inviteMember: (email: string) => request<TeamInvite>("POST", "/team/invites", { email }),
  revokeInvite: (id: string) => request<void>("DELETE", `/team/invites/${id}`),
  removeMember: (userId: string) => request<void>("DELETE", `/team/members/${userId}`),
  forgotPassword: (email: string) => request<void>("POST", "/password/forgot", { email }),
  resetPassword: (token: string, password: string) => request<void>("POST", "/password/reset", { token, password }),
  projects: () => request<Project[]>("GET", "/projects"),
  createProject: (name: string) => request<{ id: string }>("POST", "/projects", { name }),
  renameProject: (id: string, name: string) => request<void>("PATCH", `/projects/${id}`, { name }),
  /** Puts a project away (or back); nothing in it changes. */
  archiveProject: (id: string, archived: boolean) => request<void>("PUT", `/projects/${id}/archived`, { archived }),
  /** Permanent. Removes the project, its rows and its files. */
  deleteProject: (id: string) => request<void>("DELETE", `/projects/${id}`),
  documents: (projectId: string) => request<DocumentList>("GET", `/projects/${projectId}/documents`),
  catalog: () => request<Catalog>("GET", "/catalog"),
  correct: (docId: string, field: string, value: string) =>
    request<Doc>("PUT", `/documents/${docId}/fields/${field}`, { value }),
  retry: (docId: string, missingOnly = false) => request<Doc>("POST", `/documents/${docId}/${missingOnly ? "details/reprocess" : "filing"}`),
  /** Splits a drawing set the automatic split stopped on; the pages are read in the background. */
  split: (docId: string) => request<Doc>("POST", `/documents/${docId}/split`),
  document: (docId: string) => request<Doc>("GET", `/documents/${docId}`),
  /** Returns the rebuilt profile; the server applies a set's setting to its sheets. */
  setProfileReading: (projectId: string, ids: string[], setting: ReadSetting) =>
    request<unknown>("PUT", `/projects/${projectId}/documents/profile-read`, { document_ids: ids, setting }),
  /** Permanent. A drawing set takes its sheets; returns every id removed. */
  deleteDocuments: (projectId: string, ids: string[]) =>
    request<{ deleted: string[] }>("POST", `/projects/${projectId}/documents/delete`, { document_ids: ids }),
};

export interface Plan {
  id: "free" | "starter" | "team";
  name: string;
  /** AUD cents excluding GST. */
  monthly_cents: number;
  annual_cents: number;
  /** 0 is unlimited. */
  projects: number;
  documents_per_month: number;
  storage_bytes: number;
  users: number;
}

/** The org's one switch for sending project text to the model provider. */
export interface ModelSwitch {
  /** False when this server has no model key: nothing can be sent. */
  available: boolean;
  enabled: boolean;
  enabled_at: string | null;
  /** True when the server sends its model calls through OpenRouter, so the owner picks the models. */
  choice: boolean;
  /** The owner's picks; "" is the server's default, named by the two default fields. */
  chat_model: string;
  tender_model: string;
  default_chat_model?: string;
  default_tender_model?: string;
  /** Background work (work runs): the owner's pick ("" is the server's default), and this month's estimated spend against the cap, in US dollars. */
  work_model?: string;
  default_work_model?: string;
  work_spend_usd?: number;
  work_cap_usd?: number;
  work_spend_note?: string;
}

/** One model on OpenRouter's list that can call tools and answer to a schema. */
export interface ModelOption {
  id: string;
  name: string;
  maker: string;
  context: number;
  /** US dollars per million tokens, OpenRouter's price. */
  in_per_m: number;
  out_per_m: number;
  /** Reads page images, which tender reading needs. */
  images: boolean;
}

export interface Account {
  model: ModelSwitch;
  email: string;
  email_verified: boolean;
  role: string;
  billing_enabled: boolean;
  /** The plan whose limits apply now. */
  plan: Plan;
  subscribed_plan: string;
  status: string;
  interval: "" | "month" | "year";
  paid_until: string | null;
  cancel_at_period_end: boolean;
  has_customer: boolean;
  usage: { documents_this_month: number; storage_bytes: number; projects: number; seats: number };
  plans: Plan[];
  /** When a plan SiteWise set without payment ends; absent otherwise. */
  plan_set_until?: string;
  /** Sent only to SiteWise's own administrator: shows the Admin link. */
  admin?: boolean;
}

export interface TeamMember {
  user_id: string;
  email: string;
  role: string;
  since: string;
}

export interface TeamInvite {
  id: string;
  email: string;
  expires_at: string;
}

export interface Team {
  members: TeamMember[];
  invites: TeamInvite[];
  seats: number;
}

/** created is false when these bytes were already filed in the project. */
export interface Uploaded {
  doc: Doc;
  created: boolean;
}

/**
 * Upload streams the file as the raw body. XHR is used instead of fetch
 * because fetch has no upload progress events.
 */
export function upload(
  projectId: string,
  file: File,
  onProgress: (fraction: number) => void,
): { done: Promise<Uploaded>; abort: () => void } {
  const xhr = new XMLHttpRequest();
  const done = new Promise<Uploaded>((resolve, reject) => {
    xhr.open("POST", `/api/projects/${projectId}/files?name=${encodeURIComponent(file.name)}`);
    xhr.withCredentials = true;
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(e.loaded / e.total);
    };
    xhr.onload = () => {
      if (xhr.status === 200 || xhr.status === 201) {
        resolve({ doc: JSON.parse(xhr.responseText) as Doc, created: xhr.status === 201 });
      } else {
        reject(new ApiError(xhr.status, xhr.responseText.trim() || "Upload failed"));
      }
    };
    xhr.onerror = () => reject(new ApiError(0, "Upload interrupted. Drop the file again; nothing is lost."));
    xhr.onabort = () => reject(new ApiError(0, "Upload cancelled"));
    xhr.send(file);
  });
  return { done, abort: () => xhr.abort() };
}

export const EVENT_KINDS = ["visual", "filing", "correction", "not_filed", "filing_failed", "sheets", "profile", "job", "ocr", "deleted", "report", "works", "packages", "delivery", "costs", "specification", "invoices", "procurement", "program.changed", "program.review", "program.readings", "mail", "marks", "work"] as const;
export type EventKind = (typeof EVENT_KINDS)[number];

export interface StreamEvent {
  id: number;
  kind: EventKind;
  document_id?: string;
  payload: DocEvent;
}
