import type { MailMessage, MailPart } from "./mailApi";
import { transmittalNumber } from "./mailApi";

// Messages as a mail client lists them (docs/design/2026-12-05-messages-as-mail.md):
// one row per conversation, newest activity first. Pure functions, so the
// list and the reading view agree and the rules are tested on their own.

export interface Thread {
  id: string;
  /** Oldest first, as the reading view stacks them. */
  messages: MailMessage[];
  latest: MailMessage;
}

/** The project's messages as conversations, newest activity first. */
export function groupThreads(messages: MailMessage[]): Thread[] {
  const by = new Map<string, MailMessage[]>();
  for (const m of messages) by.set(m.thread_id || m.id, [...(by.get(m.thread_id || m.id) ?? []), m]);
  const out = [...by.entries()].map(([id, list]) => {
    const sorted = [...list].sort((a, b) => a.received_at.localeCompare(b.received_at) || a.id.localeCompare(b.id));
    return { id, messages: sorted, latest: sorted[sorted.length - 1] };
  });
  return out.sort((a, b) => b.latest.received_at.localeCompare(a.latest.received_at) || a.id.localeCompare(b.id));
}

/** A conversation's subject: its first message's, so a reply's "Re:" never renames it. */
export function threadSubject(t: Thread): string {
  return t.messages[0]?.subject || "(no subject)";
}

/** The thread holding a message, by the message's id. */
export function threadOf(threads: Thread[], messageId: string): Thread | undefined {
  return threads.find(t => t.messages.some(m => m.id === messageId));
}

/** The first address of a To or Cc line, without a display name. */
function firstAddress(line: string): string {
  const first = line.split(",")[0]?.trim() ?? "";
  const angled = /<([^>]+)>/.exec(first);
  return (angled ? angled[1] : first).trim();
}

/**
 * Who sent a message, as the list names them: "me" for the team's own mail,
 * the firm SiteWise's records link, else the address. Never a name the sender
 * wrote (review LOW-3): anyone can put any name on an email.
 */
export function senderLabel(m: MailMessage): string {
  if (m.direction === "out") return "me";
  return m.firm || m.sender;
}

/** Who the team's own message went to, the same way. */
function recipientLabel(m: MailMessage): string {
  return m.firm || firstAddress(m.to || m.with);
}

/** The people of a conversation, in the order they first wrote. A thread of
 * the team's own mail alone names who it went to. */
export function people(t: Thread): string {
  const seen: string[] = [];
  for (const m of t.messages) {
    const who = senderLabel(m);
    if (who && !seen.includes(who)) seen.push(who);
  }
  if (seen.length === 1 && seen[0] === "me") return `To ${recipientLabel(t.latest)}`;
  return seen.join(", ");
}

/** The body part a received message's own words were filed as (Go's
 * MailMessage.BodyDocument): part 0, Markdown, on a message SiteWise did not send. */
export function isBodyPart(m: MailMessage, p: MailPart): boolean {
  return p.n === 0 && p.content_type === "text/markdown" && !m.send_status;
}

/** The files a message carried, without its own words. */
export function filesOf(m: MailMessage): MailPart[] {
  return m.parts.filter(p => !isBodyPart(m, p));
}

const sameDay = (a: Date, b: Date) => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
const time = (d: Date) => d.toLocaleTimeString("en-AU", { hour: "numeric", minute: "2-digit" }).replace(/\s/g, " ");

/** The list's date: the time today, "5 Dec" this year, "5/12/25" before. */
export function listDate(iso: string, now = new Date()): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  if (sameDay(d, now)) return time(d);
  if (d.getFullYear() === now.getFullYear()) return d.toLocaleDateString("en-AU", { day: "numeric", month: "short" });
  return d.toLocaleDateString("en-AU", { day: "numeric", month: "numeric", year: "2-digit" });
}

/** How long ago, in words, up to a week; "" beyond. */
export function ago(iso: string, now = new Date()): string {
  const mins = Math.floor((now.getTime() - new Date(iso).getTime()) / 60000);
  if (Number.isNaN(mins) || mins < 0) return "";
  if (mins < 1) return "just now";
  const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : "s"} ago`;
  if (mins < 60) return plural(mins, "minute");
  if (mins < 24 * 60) return plural(Math.floor(mins / 60), "hour");
  if (mins < 7 * 24 * 60) return plural(Math.floor(mins / (24 * 60)), "day");
  return "";
}

/** The reading view's date: "Fri 5 Dec 2026, 7:23 am (12 minutes ago)". */
export function fullDate(iso: string, now = new Date()): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const day = d.toLocaleDateString("en-AU", { weekday: "short", day: "numeric", month: "short", year: "numeric" }).replace(/,/g, "");
  const since = ago(iso, now);
  return `${day}, ${time(d)}${since ? ` (${since})` : ""}`;
}

export type MailFilter = "all" | "in" | "out" | "held";

/** Whether a conversation belongs under All, Received, Sent or Held. */
export function inFilter(t: Thread, f: MailFilter): boolean {
  switch (f) {
    case "in": return t.messages.some(m => m.direction === "in" && m.status === "filed");
    case "out": return t.messages.some(m => m.direction === "out");
    case "held": return t.messages.some(m => m.status === "held");
    default: return true;
  }
}

/** Whether every word typed is somewhere in the conversation's row: its
 * people, subjects, previews, package, firm or TR numbers. */
export function matches(t: Thread, typed: string): boolean {
  const words = typed.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return true;
  const hay = [people(t), ...t.messages.flatMap(m => [m.subject, m.snippet ?? "", m.sender, m.with, m.package ?? "", m.firm ?? "", transmittalNumber(m.number)])]
    .join(" ").toLowerCase();
  return words.every(w => hay.includes(w));
}

/** The initial on a message's round mark. */
export function initial(label: string): string {
  const c = label.replace(/^to\s+/i, "").trim().charAt(0);
  return c ? c.toUpperCase() : "?";
}

/** Reply: to whoever sent it (or, for the team's own message, whom it went to), on its subject. */
export function replyFields(m: MailMessage): Record<string, string> {
  return { reply_to: m.id, to: m.direction === "in" ? m.sender : m.to, subject: /^re:/i.test(m.subject) ? m.subject : `Re: ${m.subject}` };
}

/** The most a forward's note may hold, in bytes (Send refuses past 10,000). */
const NOTE_BYTES = 9500;

function cutToBytes(s: string, max: number): string {
  const enc = new TextEncoder();
  if (enc.encode(s).length <= max) return s;
  let lo = 0, hi = s.length;
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    if (enc.encode(s.slice(0, mid)).length <= max - 3) lo = mid; else hi = mid - 1;
  }
  return s.slice(0, lo) + "…";
}

/**
 * Forward: Send opened with "Fwd:" on the subject, the message's filed files
 * as its documents, and the original quoted in the note, for the PM to
 * address and change before pressing Send. Its body must already be read.
 */
export function forwardFields(m: MailMessage): Record<string, string> {
  const from = m.direction === "in" ? (m.sender_name ? `${m.sender_name} <${m.sender}>` : m.sender) : "me";
  const head = ["", "", "---------- Forwarded message ----------", `From: ${from}`, `Date: ${fullDate(m.received_at).replace(/ \(.*\)$/, "")}`, `Subject: ${m.subject}`, `To: ${m.to}`]
    .concat(m.cc ? [`Cc: ${m.cc}`] : [], "", "").join("\n");
  const docs = filesOf(m).flatMap(p => p.document_id ? [p.document_id] : []);
  return { subject: /^fwd?:/i.test(m.subject) ? m.subject : `Fwd: ${m.subject}`, note: cutToBytes(head + (m.body ?? ""), NOTE_BYTES), documents: docs.join(",") };
}
