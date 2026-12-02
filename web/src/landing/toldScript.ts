// What the landing page's opening shows: one instruction, typed or said, and
// what SiteWise did with it. Every scene is something chat builds
// (docs/plans/2026-12-02-chat-press-voice.md): reversible steps done at once
// with Undo, and anything that leaves the building held on one card for the
// PM's press, or for a spoken "go ahead". The project, firms and people are
// invented; the figures add up.

export type Step = { text: string; undo?: boolean; kind?: "tick" | "lead" | "point" };
export type Card = {
  head: string; // "Ready to send · Correspondence"
  lines: string[];
  quote?: string; // a line of the words that will go
  then?: string; // what follows the press
  final?: boolean; // "This cannot be undone."
  button: string;
  done: string; // the card's line once pressed
  doneHead: string;
};
export type Scene = {
  said?: boolean; // heard, not typed
  ask: string;
  steps: Step[];
  answer?: string;
  card?: Card;
  confirm?: string; // said to press the card
};

export const PROJECT = "41 Tallowwood Avenue";

export const SCENES: Scene[] = [
  {
    ask: "Answer RFI-003 from the arborist report, send it to the architect and remind me in five days.",
    steps: [
      { text: "Read the arborist report, revision B, section 4" },
      { text: "Drafted the answer to RFI-003 from it" },
    ],
    card: {
      head: "Ready to send · Correspondence",
      lines: ["To Mira Okafor, Lumen Architects"],
      quote: "Tree 7 is kept. Move footing F12 600 mm east, clear of its root zone, as section 4.2 of the arborist report advises.",
      then: "Then a reminder on 7 December.",
      final: true,
      button: "Send",
      doneHead: "Sent · Correspondence",
      done: "Sent to Mira Okafor as TR-015. Reminder set for 7 December.",
    },
  },
  {
    said: true,
    ask: "Brief me.",
    steps: [
      { kind: "lead", text: "Four things need you today." },
      { kind: "point", text: "EOT-2 from Harbour Built: your response is due tomorrow." },
      { kind: "point", text: "RFI-004 to the engineer is two days late." },
      { kind: "point", text: "Claim 4 needs its payment schedule by 16 December." },
      { kind: "point", text: "The electrical tender closes Friday at 2 pm: two of three quotes in." },
    ],
  },
  {
    ask: "Assess claim 4 at 60 percent on structure, hold retention, issue the schedule and send it.",
    steps: [
      { text: "Claim 4 from Harbour Built: $86,400 claimed" },
      { text: "Structure assessed at 60 percent complete: $71,250" },
      { text: "Retention held at 5 percent: $3,562.50", undo: true },
    ],
    card: {
      head: "Ready to issue and send · Cost Plan",
      lines: ["Payment schedule 4: $67,687.50 payable, due 16 December", "To Harbour Built, copy to the principal"],
      final: true,
      button: "Do all 2",
      doneHead: "Issued and sent · Cost Plan",
      done: "Payment schedule 4 issued and sent as TR-016.",
    },
  },
  {
    said: true,
    ask: "Site walk: the slab pour slipped two days for rain. Register a notice of delay.",
    steps: [
      { text: "Notice of delay ND-3 registered: slab pour, two days, rain", undo: true },
    ],
    answer: "It is due with the superintendent by 9 December. Say lodge it when you are ready.",
  },
  {
    ask: "Start a hydraulics tender, invite the three firms from the last job, close in three weeks, release.",
    steps: [
      { text: "Tender started: hydraulic services", undo: true },
      { text: "Invited Coastline Hydraulics, Peel Plumbing and Tidewater Services, from Banksia Hall", undo: true },
      { text: "Closes 23 December at 2 pm", undo: true },
    ],
    card: {
      head: "Ready to release · Procurement",
      lines: ["Three firms, closing 23 December at 2 pm, late quotes off", "The RFT and four documents"],
      final: true,
      button: "Release",
      doneHead: "Released · Procurement",
      done: "Released to three firms. Each has its own link.",
    },
  },
  {
    said: true,
    ask: "Grant EOT-2 three days and tell me the new completion date.",
    steps: [{ text: "Read EOT-2: five days claimed for wet weather" }],
    answer: "Granting three days moves completion from 15 June to 18 June 2027.",
    card: {
      head: "Ready to respond · Correspondence",
      lines: ["EOT-2: three days granted of five claimed", "To Harbour Built"],
      final: true,
      button: "Respond",
      doneHead: "Responded · Correspondence",
      done: "EOT-2 answered. Completion is now 18 June 2027.",
    },
    confirm: "Go ahead.",
  },
  {
    ask: "Add a ten percent contingency on construction and show me the new total.",
    steps: [{ text: "Contingency added: 10 percent of construction, $128,400", undo: true }],
    answer: "The cost plan now totals $1,740,700.",
  },
  {
    said: true,
    ask: "This month's report: update it, and open it ready to issue.",
    steps: [{ text: "Report updated for November 2026: 14 rows refreshed", undo: true }],
    card: {
      head: "Ready to issue · Report",
      lines: ["Project report, November 2026, version 3", "No cells held"],
      final: true,
      button: "Issue",
      doneHead: "Issued · Report",
      done: "November 2026, version 3, issued as a PDF.",
    },
    confirm: "Issue it.",
  },
];

/** When each part of a scene lands, in milliseconds from its start. */
export type Timeline = {
  input: number[]; // each character typed, or each word heard
  sent: number;
  steps: number[];
  answer: number;
  card: number;
  ready: number; // everything is shown and waits for the press
  confirm: number[]; // each word of the spoken press
  press: number;
  done: number;
  out: number;
  end: number;
};

export const words = (s: string) => s.split(" ");

export function timeline(s: Scene): Timeline {
  const input: number[] = [];
  let t: number;
  if (s.said) {
    t = 420; // the mic opens before the first word
    for (const w of words(s.ask)) { input.push(t); t += 150 + w.length * 16 + (/[,.:]$/.test(w) ? 140 : 0); }
  } else {
    t = 280;
    for (const c of s.ask) { input.push(t); t += /[,.:]/.test(c) ? 190 : 27; }
  }
  const sent = t + 420;
  const steps: number[] = [];
  let at = sent + 620;
  for (const st of s.steps) { steps.push(at); at += st.kind === "point" ? 260 : 430; }
  const answer = at;
  if (s.answer) at += 420;
  const card = at;
  const ready = s.card ? card + 320 : at;
  const confirm: number[] = [];
  let press = Infinity, done = Infinity, end: number;
  if (s.card) {
    if (s.confirm) {
      let c = ready + 1500;
      for (const w of words(s.confirm)) { confirm.push(c); c += 220 + w.length * 14; }
      press = c + 380;
    } else {
      press = ready + 2300;
    }
    done = press + 260;
    end = done + 2300;
  } else {
    end = ready + 3800;
  }
  return { input, sent, steps, answer, card, ready, confirm, press, done, out: end - 420, end };
}

/** What is showing at time t; equal snapshots render the same. */
export type Snap = {
  typed: number;
  sent: boolean;
  steps: number;
  answer: boolean;
  card: boolean;
  confirm: number;
  pressed: boolean;
  done: boolean;
  out: boolean;
};

const count = (marks: number[], t: number) => { let n = 0; while (n < marks.length && marks[n] <= t) n++; return n; };

export function snapAt(tl: Timeline, t: number): Snap {
  return {
    typed: count(tl.input, t),
    sent: t >= tl.sent,
    steps: count(tl.steps, t),
    answer: t >= tl.answer,
    card: t >= tl.card,
    confirm: count(tl.confirm, t),
    pressed: t >= tl.press && t < tl.done,
    done: t >= tl.done,
    out: t >= tl.out,
  };
}

export const sameSnap = (a: Snap, b: Snap) =>
  a.typed === b.typed && a.sent === b.sent && a.steps === b.steps && a.answer === b.answer && a.card === b.card &&
  a.confirm === b.confirm && a.pressed === b.pressed && a.done === b.done && a.out === b.out;
