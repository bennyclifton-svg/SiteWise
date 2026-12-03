// SiteWise's own administration: the calls behind the Admin page. The server
// answers 404 to anyone it does not name as an administrator.

import { request, type ModelSwitch, type Plan, type TeamInvite } from "./api";

export interface AdminAccount {
  org_id: string;
  name: string;
  owner_email: string;
  created_at: string;
  /** The plan whose limits apply now. */
  plan: Plan;
  /** True when the plan was set here without payment, until set_until. */
  set_by_admin: boolean;
  set_until: string | null;
  subscribed_plan: string;
  /** Stripe's subscription status; "" when there is none. */
  status: string;
  paid_until: string | null;
  cancel_at_period_end: boolean;
  suspended_at: string | null;
  unconfirmed: boolean;
  users: number;
  projects: number;
  documents_this_month: number;
  last_sign_in: string | null;
}

export interface AdminTotals {
  accounts: number;
  new_this_week: number;
  paying: Record<string, number>;
  monthly_cents: number;
  attention: number;
}

export interface AdminList {
  accounts: AdminAccount[];
  totals: AdminTotals;
  plans: Plan[];
  billing_enabled: boolean;
}

export interface AdminPerson {
  user_id: string;
  email: string;
  role: string;
  email_verified: boolean;
  has_password: boolean;
  last_sign_in: string | null;
  created_at: string;
}

export interface AdminAction {
  at: string;
  admin: string;
  user_email: string;
  action: string;
  detail: string;
  reason: string;
}

export interface AdminDetail {
  account: AdminAccount;
  interval: "" | "month" | "year";
  stripe_customer: string;
  usage: { documents_this_month: number; storage_bytes: number; projects: number; seats: number };
  people: AdminPerson[];
  invites: TeamInvite[];
  history: AdminAction[];
  model: ModelSwitch;
  /** False when this server cannot send account mail. */
  mail: boolean;
}

/** What may be done to one person; each is one POST with a reason. */
export type PersonAction = "reset" | "verify-mail" | "verified" | "signout";

const base = (org: string) => `/admin/accounts/${org}`;

export const adminApi = {
  list: () => request<AdminList>("GET", "/admin/accounts"),
  detail: (org: string) => request<AdminDetail>("GET", base(org)),
  suspend: (org: string, reason: string) => request<void>("POST", `${base(org)}/suspend`, { reason }),
  reactivate: (org: string, reason: string) => request<void>("POST", `${base(org)}/reactivate`, { reason }),
  /** plan "" clears a plan set here; until is YYYY-MM-DD, the last day. */
  setPlan: (org: string, plan: string, until: string, reason: string) =>
    request<void>("PUT", `${base(org)}/plan`, { plan, until, reason }),
  person: (org: string, user: string, action: PersonAction, reason: string) =>
    request<void>("POST", `${base(org)}/users/${user}/${action}`, { reason }),
  changeEmail: (org: string, user: string, email: string, reason: string) =>
    request<void>("PUT", `${base(org)}/users/${user}/email`, { email, reason }),
};
