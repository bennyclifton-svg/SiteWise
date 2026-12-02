// Voice in the chat strip (plan 2026-12-02, Slice 3): the pure parts. What
// the browser heard is tidied before it is sent; what SiteWise answered is
// made fit for the ear before it is read back. The browser does the hearing
// and the speaking (useVoice.ts); SiteWise's server receives only the words.

// ---------- What was heard ----------

/** The register's numbered kinds (internal/httpapi/chat_register.go
 *  numberRef) and the transmittals' TR run. An RFI and a transmittal are
 *  written three wide (RFI-003, TR-001: delivery.Label, TransmittalNumber);
 *  the others plain (EOT-2). Go accepts either width; these are the forms it
 *  prints, so the PM sees in the input what the screen shows. */
const REF_WIDTH: Record<string, number> = { RFI: 3, TR: 3, EOT: 0, NOD: 0, LTR: 0, INS: 0, VC: 0, TQ: 0 };

const SMALL: Record<string, number> = {
  zero: 0, oh: 0, one: 1, two: 2, three: 3, four: 4, five: 5, six: 6, seven: 7, eight: 8, nine: 9, ten: 10,
  eleven: 11, twelve: 12, thirteen: 13, fourteen: 14, fifteen: 15, sixteen: 16, seventeen: 17, eighteen: 18, nineteen: 19,
};
const TENS: Record<string, number> = { twenty: 20, thirty: 30, forty: 40, fifty: 50, sixty: 60, seventy: 70, eighty: 80, ninety: 90 };

// A prefix as a recogniser writes it: "RFI", "rfi", "R F I", "R.F.I.", "r-f-i".
const spelled = (p: string) => p.split("").join("[\\s.\\-]*");
const PREFIX = Object.keys(REF_WIDTH).sort((a, b) => b.length - a.length).map(spelled).join("|");
// The number after it: digits, or a few number words ("three", "twenty
// one", "oh three"). Homophones ("RFI to Axis") are never numbers here.
const NUMWORD = [...Object.keys(SMALL), ...Object.keys(TENS)].join("|");
const REF = new RegExp(
  `\\b(${PREFIX})\\.?(?:\\s*(?:number|no\\.?|#))?[\\s\\-#]*(\\d{1,4}\\b|(?:(?:${NUMWORD})\\b[\\s\\-]*){1,3})`,
  "gi",
);

/**
 * leadingNumber reads one number from the front of a run of number words:
 * any leading "oh" or "zero", then a unit, a teen, or a tens word with an
 * optional unit ("twenty one"). It says how many words it used, so "three
 * ten days" is 3 and leaves "ten" where it was.
 */
function leadingNumber(ws: string[]): { n: number; used: number } {
  let i = 0;
  while (i < ws.length && (ws[i] === "oh" || ws[i] === "zero")) i++;
  const w = ws[i];
  if (w === undefined) return { n: 0, used: i };
  if (w in TENS) {
    const unit = SMALL[ws[i + 1] ?? ""];
    if (unit !== undefined && unit > 0 && unit < 10) return { n: TENS[w] + unit, used: i + 2 };
    return { n: TENS[w], used: i + 1 };
  }
  if (w in SMALL) return { n: SMALL[w], used: i + 1 };
  return { n: 0, used: i };
}

/** A register reference in the form the screen prints. */
function refLabel(prefix: string, n: number): string {
  const width = REF_WIDTH[prefix] ?? 0;
  return `${prefix}-${width ? String(n).padStart(width, "0") : n}`;
}

/**
 * tidyHeard joins what a recogniser hears of a register number into the form
 * the app prints: "RFI 3", "RFI three", "R F I 003" → "RFI-003"; "E O T two" →
 * "EOT-2"; "TR one" → "TR-001". Everything else is left as heard: amounts are
 * the recogniser's own ("$50,000") and Go reads number words itself.
 */
export function tidyHeard(text: string): string {
  return text.replace(REF, (whole, rawPrefix: string, rawNumber: string) => {
    const prefix = rawPrefix.replace(/[\s.-]/g, "").toUpperCase();
    // Lower-case words that are also English ("nod", "ins", "tr") are only
    // taken when spelled out or written in capitals by the recogniser.
    if (rawPrefix === rawPrefix.toLowerCase() && !/[\s.-]/.test(rawPrefix) && ["NOD", "INS", "TR", "VC", "TQ"].includes(prefix)) return whole;
    const trailing = rawNumber.match(/[\s-]*$/)?.[0] ?? "";
    const said = rawNumber.slice(0, rawNumber.length - trailing.length);
    if (/^\d+$/.test(said)) return Number(said) < 1 ? whole : refLabel(prefix, Number(said)) + trailing;
    // Words: the number is read from the front; words it did not use stay.
    const ws = said.split(/[\s-]+/);
    const { n, used } = leadingNumber(ws.map(w => w.toLowerCase()));
    if (n < 1) return whole;
    const rest = ws.slice(used).join(" ");
    return refLabel(prefix, n) + (rest ? ` ${rest}` : "") + trailing;
  });
}

/** Mirrors Go's confirmation words (internal/httpapi/chat_press.go), only to
 *  decide whether a low-confidence hearing is sent by itself. Go stays the
 *  only judge of what a message confirms. */
const PRESS = new Set(["send it", "send", "send that", "issue it", "issue", "release it", "release", "respond", "lodge it", "lodge", "go ahead", "do it",
  "apply", "apply it", "confirm", "confirm it", "do all", "do them", "do them all", "do all of them", "do all of it"]);

/** Whether the whole message is a bare press ("yes, send it"). */
export function isBarePress(text: string): boolean {
  let ws = text.toLowerCase().replace(/[’]/g, "'").replace(/[,.!?]/g, " ").split(/\s+/).filter(Boolean);
  if (["yes", "yep", "ok", "okay"].includes(ws[0])) ws = ws.slice(1);
  if (["please", "thanks"].includes(ws[ws.length - 1])) ws = ws.slice(0, -1);
  return PRESS.has(ws.join(" "));
}

/** Below this, a recogniser's own confidence in a bare press is too low to
 *  press by itself: the words wait in the input for the PM to send. */
export const PRESS_CONFIDENCE = 0.7;

/**
 * heardAction decides what a final hearing does: "send" it, or "hold" it in
 * the input. A bare press heard with low confidence is held. A confidence of
 * 0 means the browser did not say (Safari gives 0); it is not held for that.
 */
export function heardAction(text: string, confidence: number | undefined): "send" | "hold" | "none" {
  if (!text.trim()) return "none";
  if (isBarePress(text) && confidence !== undefined && confidence > 0 && confidence < PRESS_CONFIDENCE) return "hold";
  return "send";
}

// ---------- Fit for the ear ----------

const ONES = ["zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen", "fourteen",
  "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"];
const TENS_WORDS = ["", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"];

function underThousand(n: number): string {
  const h = Math.floor(n / 100), r = n % 100;
  const parts: string[] = [];
  if (h) parts.push(`${ONES[h]} hundred`);
  if (r) {
    const tail = r < 20 ? ONES[r] : TENS_WORDS[Math.floor(r / 10)] + (r % 10 ? `-${ONES[r % 10]}` : "");
    parts.push(h ? `and ${tail}` : tail);
  }
  return parts.join(" ");
}

/** A whole number in words, Australian style: 250000 → "two hundred and fifty thousand". */
export function numberWords(n: number): string {
  if (!Number.isFinite(n) || n < 0 || n >= 1e12 || !Number.isInteger(n)) return String(n);
  if (n === 0) return "zero";
  const scales: [number, string][] = [[1e9, "billion"], [1e6, "million"], [1e3, "thousand"], [1, ""]];
  const parts: string[] = [];
  let rest = n;
  for (const [by, name] of scales) {
    const chunk = Math.floor(rest / by);
    rest %= by;
    if (!chunk) continue;
    const words = underThousand(chunk);
    parts.push(name ? `${words} ${name}` : parts.length && chunk < 100 ? `and ${words}` : words);
  }
  return parts.join(" ");
}

/** "$50,000" → "fifty thousand dollars"; "$1,234.50" → "one thousand two hundred and thirty-four dollars and fifty cents"; "$1.2m" → "1.2 million dollars". */
function moneyWords(whole: string, cents: string | undefined, scale: string | undefined): string {
  const n = Number(whole.replace(/,/g, ""));
  if (scale) {
    const big = { k: "thousand", m: "million", bn: "billion" }[scale.toLowerCase()] ?? scale;
    return `${cents ? `${whole}.${cents}` : numberWords(n)} ${big} dollars`;
  }
  let out = `${numberWords(n)} ${n === 1 ? "dollar" : "dollars"}`;
  const c = cents ? Number(cents.padEnd(2, "0").slice(0, 2)) : 0;
  if (c) out += ` and ${numberWords(c)} ${c === 1 ? "cent" : "cents"}`;
  return out;
}

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

/** "2026-12-07" → "7 December" (with the year when it is not this year's). */
function dateWords(y: number, m: number, d: number, today: Date): string {
  if (m < 1 || m > 12 || d < 1 || d > 31) return `${y}-${m}-${d}`;
  return `${d} ${MONTHS[m - 1]}${y === today.getFullYear() ? "" : ` ${y}`}`;
}

/**
 * speakable makes text fit for the ear: no marks, no ids, an address read
 * as its name (or "the address on the card"), "RFI-003" as "R F I 3",
 * money in words and ISO dates as "7 December".
 */
export function speakable(text: string, today = new Date()): string {
  let s = text;
  // "Name <address>" is the name; a bare address is pointed at.
  s = s.replace(/"?([^"<>,;:\n]+?)"?\s*<[^<>\s@]+@[^<>\s]+>/g, "$1");
  s = s.replace(/[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/g, "the address on the card");
  // Markdown-ish marks, quotes and bullets.
  s = s.replace(/[*`#]+|(?<![A-Za-z0-9])_+|_+(?![A-Za-z0-9])/g, "").replace(/^\s*(?:>|[-•])\s+/gm, "");
  // Ids: UUIDs, and long hex runs that hold a digit.
  s = s.replace(/\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b/gi, "");
  s = s.replace(/\(?\b(?=[0-9a-f]*\d)(?=[0-9a-f]*[a-f])[0-9a-f]{8,}\b\)?/gi, "");
  // Register numbers, letter by letter.
  s = s.replace(/\b(RFI|EOT|NOD|LTR|INS|VC|TQ|TR)-0*(\d+)\b/g, (_, p: string, n: string) => `${p.split("").join(" ")} ${Number(n)}`);
  // ISO dates.
  s = s.replace(/\b(\d{4})-(\d{2})-(\d{2})\b/g, (_, y: string, m: string, d: string) => dateWords(Number(y), Number(m), Number(d), today));
  // Money.
  s = s.replace(/-?\$\s?(\d{1,3}(?:,\d{3})+|\d+)(?:\.(\d{1,2}))?(?:\s?(k|m|bn)\b)?/gi, (whole, w: string, c: string | undefined, sc: string | undefined) => {
    const words = moneyWords(w, c, sc);
    return whole.startsWith("-") ? `minus ${words}` : words;
  });
  return s.replace(/\(\s*\)/g, "").replace(/[ \t]{2,}/g, " ").replace(/\s+([.,;:!?])/g, "$1").trim();
}

/** The sentences of a text: split after . ! or ? followed by a space or a line. */
export function sentences(text: string): string[] {
  return text.split(/(?<=[.!?])\s+|\n+/).map(x => x.trim()).filter(Boolean);
}

/** At most n sentences; when more were cut, "The rest is on screen." */
export function capped(text: string, n = 2): string {
  const all = sentences(text);
  if (all.length <= n) return all.join(" ");
  return `${all.slice(0, n).join(" ")} The rest is on screen.`;
}

const end = (s: string) => (/[.!?]$/.test(s) ? s : `${s}.`);

// ---------- What to say ----------

/** What a turn came to, as the read-back sees it. */
export interface TurnHeard {
  /** say is Go's own words for the ear, on an answer Go wrote (the brief). */
  answer?: { text: string; question?: boolean; say?: string };
  /** Cards in the order they came: changes made and changes or presses waiting. */
  cards: { kind: "change" | "prepared"; lines: string[] | null; undo?: string; act?: string; head?: string; words?: string }[];
  /** A plan's own words, as Go sends them. */
  plan?: { say: string };
  error?: string;
}

/** What to say, and whether it asks the PM something (so the mic may reopen). */
export interface ReadBack { text: string; asks: boolean }

/** The words the PM can say to press a card ("send it"); Go accepts them all. */
const SAY_PRESS: Record<string, string> = { Send: "send it", Issue: "issue it", Release: "release it", Lodge: "lodge it", Respond: "send it" };

/** Who a press goes to: its To line, read as names. */
function recipients(lines: string[]): string {
  const to = lines.find(l => /^to:/i.test(l.trim()));
  return to ? to.trim().replace(/^to:\s*/i, "") : "";
}

/**
 * readBack is what a spoken turn hears: a plan's own words; an answer's own
 * words for the ear when Go wrote them (the brief); a press's head,
 * who it goes to and its first sentence, then "Say send it, or cancel."; a
 * waiting change, then "Say apply, or cancel."; changes made, then "Say undo
 * to take it back." when they have Undo; otherwise the answer, capped.
 */
export function readBack(t: TurnHeard, today = new Date()): ReadBack {
  const ear = (s: string) => speakable(s, today);
  if (t.error) return { text: capped(ear(t.error)), asks: false };
  if (t.plan?.say) return { text: ear(t.plan.say), asks: /\bsay\b|\?$/i.test(t.plan.say.trim()) };
  // An answer Go wrote for the ear (the brief) is read as it is, uncapped.
  if (t.answer?.say && !t.cards.length) return { text: ear(t.answer.say), asks: !!t.answer.question };
  const press = t.cards.find(c => c.kind === "prepared" && c.act);
  if (press) {
    const who = recipients(press.lines ?? []);
    const first = press.words ? sentences(ear(press.words))[0] ?? "" : (press.lines ?? []).filter(l => !/^(to|cc):/i.test(l))[0] ?? "";
    const say = SAY_PRESS[press.act ?? ""] ?? "go ahead";
    const parts = [end(ear(press.head || `Ready to ${press.act?.toLowerCase()}`)), who && end(`To ${ear(who)}`), first && end(ear(first)), `Say ${say}, or cancel.`];
    return { text: parts.filter(Boolean).join(" "), asks: true };
  }
  const waiting = t.cards.find(c => c.kind === "prepared");
  if (waiting) {
    const line = (waiting.lines ?? [])[0];
    return { text: [`Ready to apply.`, line && end(ear(line)), "Say apply, or cancel."].filter(Boolean).join(" "), asks: true };
  }
  const changes = t.cards.filter(c => c.kind === "change");
  if (changes.length) {
    const lines = changes.flatMap(c => c.lines ?? []).slice(0, 2).map(l => end(ear(l)));
    const undo = changes.some(c => c.undo && c.undo !== "none");
    const question = t.answer?.question || /\?\s*$/.test(t.answer?.text ?? "");
    const parts = [...lines];
    if (question && t.answer) parts.push(capped(ear(t.answer.text), 1));
    else if (undo) parts.push("Say undo to take it back.");
    return { text: parts.join(" "), asks: undo || !!question };
  }
  if (t.answer?.text) {
    const text = capped(ear(t.answer.text));
    return { text, asks: !!t.answer.question || /\?$/.test(text) };
  }
  return { text: "", asks: false };
}

// ---------- When the mic may reopen ----------

/**
 * mayReopen: after a read-back that asks, the mic reopens for a few seconds
 * so the PM can just answer. It reopens at most once without the PM speaking
 * in between, so it can never go round with itself.
 */
export function mayReopen(asks: boolean, reopenedSinceSpoke: number): boolean {
  return asks && reopenedSinceSpoke < 1;
}

/** How long the reopened mic waits for the PM to start, in milliseconds. */
export const REOPEN_MS = 6000;
