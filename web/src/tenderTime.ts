// Times in the tender period, in Sydney, as words. Shared by the Tender
// sheet and the firm's link page; it imports nothing, so the guest page
// carries no workbench code.

const ZONE = "Australia/Sydney";

function parts(iso: string, opts: Intl.DateTimeFormatOptions): Record<string, string> {
  const out: Record<string, string> = {};
  for (const p of new Intl.DateTimeFormat("en-AU", { timeZone: ZONE, ...opts }).formatToParts(new Date(iso))) out[p.type] = p.value;
  return out;
}

/** "5:00 pm", Sydney time. */
export function clockWords(iso: string): string {
  const p = parts(iso, { hour: "numeric", minute: "2-digit", hour12: true });
  return `${p.hour}:${p.minute} ${(p.dayPeriod ?? "").toLowerCase()}`;
}

/** "Friday 12 December", Sydney time; with the year when asked. */
export function dayWords(iso: string, year = false): string {
  const p = parts(iso, { weekday: "long", day: "numeric", month: "long", year: "numeric" });
  return `${p.weekday} ${p.day} ${p.month}${year ? ` ${p.year}` : ""}`;
}

/** "AEDT" or "AEST" on that day. */
export function zoneWords(iso: string): string {
  return parts(iso, { timeZoneName: "short" }).timeZoneName ?? "Sydney time";
}

/** "Friday 12 December 2026 at 5:00 pm AEDT". */
export function closingWords(iso: string): string {
  return `${dayWords(iso, true)} at ${clockWords(iso)} ${zoneWords(iso)}`;
}

/** "3:46 pm, Monday 1 December 2026": a receipt, to the minute. */
export function receiptWords(iso: string): string {
  return `${clockWords(iso)}, ${dayWords(iso, true)}`;
}

/** "26 Nov 2026" from an ISO time or a date, in Sydney. */
export function shortDate(iso: string): string {
  const at = iso.length === 10 ? `${iso}T12:00:00+10:00` : iso;
  const p = parts(at, { day: "numeric", month: "short", year: "numeric" });
  return `${p.day} ${p.month} ${p.year}`;
}

/** The Sydney date and "HH:MM" of a time, for the closing's inputs. */
export function sydneyInputs(iso: string): { on: string; time: string } {
  const p = parts(iso, { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });
  return { on: `${p.year}-${p.month}-${p.day}`, time: `${p.hour === "24" ? "00" : p.hour}:${p.minute}` };
}

/** "in 9 days", "tomorrow" or "today": Sydney calendar days from now to then. */
export function daysUntil(iso: string, now = new Date()): string {
  const day = (d: Date) => { const p = parts(d.toISOString(), { year: "numeric", month: "2-digit", day: "2-digit" }); return Date.UTC(+p.year, +p.month - 1, +p.day); };
  const n = Math.round((day(new Date(iso)) - day(now)) / 86400000);
  return n <= 0 ? "today" : n === 1 ? "tomorrow" : `in ${n} days`;
}

/** "5:00 pm on 12 December": when tenders closed. */
export function closedWords(iso: string): string {
  const p = parts(iso, { day: "numeric", month: "long" });
  return `${clockWords(iso)} on ${p.day} ${p.month}`;
}

/** "29 Nov" in a table cell; the year only when it is not this Sydney year. */
export function cellDay(iso: string, now = new Date()): string {
  const at = iso.length === 10 ? `${iso}T12:00:00+10:00` : iso;
  const p = parts(at, { day: "numeric", month: "short", year: "numeric" });
  const thisYear = parts(now.toISOString(), { year: "numeric" }).year;
  return `${p.day} ${p.month}${p.year === thisYear ? "" : ` ${p.year}`}`;
}

/** "11 Dec, 5 pm" or "11 Dec, 4:30 pm": a closing in a table cell. */
export function cellClosing(iso: string, now = new Date()): string {
  const clock = clockWords(iso).replace(":00 ", " ");
  return `${cellDay(iso, now)}, ${clock}`;
}
