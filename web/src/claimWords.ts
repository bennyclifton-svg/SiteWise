import { fmt } from "./CostGrid";
import type { Claim } from "./invoiceApi";

// How a claim and its payment schedule read on the Claims / Invoices table
// and on the schedule sheet. Every figure is the server's.

/** A schedule's money always shows its cents. */
export const cents = (m: string | null | undefined) => m == null ? "" : fmt(m, true);
/** Nil prints as a dash, as a schedule does. */
export const nilDash = (m: string | null | undefined) => m == null ? "" : /[1-9]/.test(m) ? fmt(m, true) : "–";
export const day = (iso: string) => iso ? new Date(`${iso}T00:00:00`).toLocaleDateString("en-AU", { day: "numeric", month: "short", year: "numeric" }) : "";
export const ALERT: Record<string, string> = { overdue: "Past due", soon: "Due soon", check: "To check" };

/** Where a claim's schedule stands, in words. */
export function claimStatus(c: Claim): string {
  if (c.issued.length) {
    // Sent from SiteWise sets the day by rule; Served is the PM's own word.
    if (c.schedule_served_on && c.schedule_served_confirmed) return "Served";
    if (c.schedule_send?.status === "sent") return "Sent";
    if (c.schedule_send?.status === "queued") return "Sending";
    return c.schedule_served_on ? "Served" : "Issued";
  }
  return c.unassessed === 0 && c.missing_reasons === 0 && !c.retention_open ? "Ready to issue" : "Draft";
}
