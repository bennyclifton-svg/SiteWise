// What the landing page's opening shows: one instruction, typed or said, and
// what SiteWise did with it. The scenes walk one job from its first
// consultant tender into construction. Every one was played through the real
// chat on the sample project, and its card, figures and words are what chat
// returned (docs/evidence/2026-12-04-landing-examples-played.md); add a scene
// only after playing it. How chat acts: reversible steps are done at once
// with Undo; a turn that read a document prepares its changes for a click;
// and anything that leaves the building is held on one card for the PM's
// press, or for a spoken "go ahead". Two or more waiting changes are one plan
// card. The project is the sample one
// (docs/landing_demo_corpus/seven-hills): its firms and people are invented
// and its figures add up.

import { SPEED, took } from "./speed";

export type Step = { text: string; undo?: boolean; kind?: "tick" | "lead" | "point" | "fact" };
export type Card = {
  head: string; // "Ready to send · Correspondence"
  lines: string[];
  plan?: string[]; // a plan card's steps, in the order one press runs them
  quote?: string; // a line of the words that will go
  then?: string; // what follows the press
  final?: boolean; // "This cannot be undone."
  button: string;
  done: string; // the card's line once pressed
  doneHead: string;
};
export type Scene = {
  id: string;
  phase: string; // where in the job this is asked
  said?: boolean; // heard, not typed
  ask: string;
  steps: Step[];
  answer?: string;
  took?: string; // a measured time, shown only where one was measured (speed.ts)
  card?: Card;
  confirm?: string; // said to press the card
};

export const PROJECT = "Seven Hills Townhouses";

export const SCENES: Scene[] = [
  // ---------- tendering the consultants ----------
  {
    id: "civil-rfp",
    phase: "Consultant tender",
    ask: "Write the civil engineer's RFP, invite Catchment Works, Basinworks and Flowmark, and close in two weeks.",
    steps: [],
    card: {
      head: "Ready to apply · Procurement",
      lines: [
        "Start the tender for Civil, and draft its RFP from the profile",
        "Invite Catchment Works, Basinworks and Flowmark",
        "Close on Friday 18 December",
      ],
      button: "Apply",
      doneHead: "Applied · Procurement",
      done: "The Civil tender is started: three firms invited, closing 18 December.",
    },
  },
  {
    id: "architects",
    phase: "Consultant tender",
    said: true,
    ask: "Compare the three architects. Has anyone left something out?",
    steps: [
      { text: "Read three fee proposals, stage by stage" },
      { kind: "fact", text: "Axis Studio $286,000, Commonline $332,000, Lantern Workshop $248,000, all excluding GST." },
      { kind: "fact", text: "Lantern excludes waste collection vehicle path coordination, which neither Axis nor Commonline mentions." },
      { kind: "fact", text: "All three exclude other consultants' fees, council fees and contributions, and certifier fees." },
    ],
    answer: "This is a comparison of the text as read, not a judgement of scope completeness.",
  },

  // ---------- planning ----------
  {
    id: "council-rfi",
    phase: "Planning",
    ask: "Council's RFI on the DA is in. Register it, then raise an RFI to Axis Studio on the deep soil and the crossover, and one to Catchment Works on the detention tank, each due a week before council's date.",
    steps: [{ text: "Read council's request on DA/2025/0733: four matters, due 18 December" }],
    card: {
      head: "Ready to apply · Correspondence",
      lines: [
        "Add RFI-001, council's request on DA/2025/0733, yours, due 18 December",
        "Add RFI-002 to Axis Studio: deep soil and the driveway crossover, due 11 December",
        "Add RFI-003 to Catchment Works: the on-site detention tank, due 11 December",
      ],
      button: "Apply",
      doneHead: "Applied · Correspondence",
      done: "RFI-001 registered and two raised, each due 11 December.",
    },
  },
  {
    id: "council-noise",
    phase: "Planning",
    ask: "Answer council's point on air-conditioner noise from the acoustic report, attach the report and the mechanical plan, and send it to da.assessment@blacktowncouncil.example.com.",
    steps: [
      { text: "Read the acoustic assessment ACO-001, revision B" },
      { text: "Drafted the answer on noise from its findings" },
    ],
    card: {
      head: "2 steps ready · Correspondence",
      lines: [],
      plan: ["Respond on RFI-001, with ACO-001 and M-100 attached", "Send it to council, with both documents"],
      quote: "…a sound power level no greater than 65 dB(A), which the acoustic assessment ACO-001 rev B (Stillwater Acoustics) finds meets the night-time criterion at the nearest neighbour.",
      final: true,
      button: "Do all 2",
      doneHead: "Responded and sent · Correspondence",
      done: "Responded on RFI-001 and sent to council. It is in Messages.",
    },
  },
  {
    id: "consent",
    phase: "Planning",
    said: true,
    ask: "What does the consent need before the construction certificate?",
    steps: [
      { kind: "lead", text: "Two conditions are due before the construction certificate, and both are open." },
      { kind: "point", text: "Condition 6: a current BASIX certificate for 11 dwellings." },
      { kind: "point", text: "Condition 9: pay the section 7.11 contribution." },
    ],
  },

  // ---------- design ----------
  {
    id: "transmittal",
    phase: "Design",
    ask: "Send the revision D architectural set to the planner and the civil engineer as a transmittal.",
    steps: [{ text: "Found six architectural drawings at revision D" }],
    card: {
      head: "Ready to send · Correspondence",
      lines: ["Six drawings at revision D: A-000, A-100, A-101, A-102, A-200 and A-300", "To Civic Pattern Planning and Catchment Works"],
      final: true,
      button: "Send",
      doneHead: "Sent · Correspondence",
      done: "Sent to both firms. It is in Messages.",
    },
  },
  {
    id: "qs-budget",
    phase: "Design",
    ask: "Add the QS's pre-tender cost plan to the Cost Plan as construction budget lines.",
    steps: [{ text: "Read the pre-tender cost plan QS-001, revision C: 13 elements" }],
    card: {
      head: "Ready to apply · Cost Plan",
      lines: ["Add 13 budget lines from QS-001: $9,800,000 excluding GST", "From Preliminaries, $690,000, to Margin, $340,000"],
      button: "Apply",
      doneHead: "Applied · Cost Plan",
      done: "13 budget lines added to the Cost Plan.",
    },
  },

  // ---------- tendering the builder ----------
  {
    id: "builder-rft",
    phase: "Builder tender",
    ask: "Start the builder's tender on our RFT: attach the drawings and reports, close it on 29 January at 2 pm and release it to Ironbark, Redgum and Calderline.",
    took: `Ready in ${took(SPEED.tenderTurnMs)}.`,
    steps: [
      { text: "Tender started on Main Works", undo: true },
      { text: "Our RFT set as the tender document, with 23 drawings and 13 reports", undo: true },
      { text: "Closes Friday 29 January at 2 pm", undo: true },
    ],
    card: {
      head: "Ready to release · Procurement",
      lines: ["To Ironbark Building Group, Redgum Constructions and Calderline Projects", "The RFT and 36 documents, closing 29 January at 2 pm"],
      final: true,
      button: "Release",
      doneHead: "Released · Procurement",
      done: "Released. Each firm is sent its own link.",
    },
  },
  {
    id: "addendum",
    phase: "Builder tender",
    ask: "Redgum has asked whether the detention tank is in the tender. Answer yes, and issue it to all three as an addendum.",
    steps: [{ text: "Addendum 1 drafted from your answer", undo: true }],
    card: {
      head: "Ready to issue · Procurement",
      lines: ["Addendum 1 to Main Works: one answer, to all three builders"],
      quote: "Q: Is the stormwater detention tank included in the tender? A: Yes, the detention tank is included in the tender.",
      final: true,
      button: "Issue",
      doneHead: "Issued · Procurement",
      done: "Addendum 1 issued to every firm on the tender.",
    },
  },
  {
    id: "builders",
    phase: "Builder tender",
    said: true,
    ask: "Compare the three builders. Redgum left out the detention tank: add its clarification price to its tender, then tell me who is lowest like for like.",
    steps: [
      { text: "Read three tenders and Redgum's clarification" },
      { kind: "fact", text: "Ironbark Building Group: $9,340,000, the lowest." },
      { kind: "fact", text: "Calderline Projects: $9,460,000, $120,000 above the lowest." },
      { kind: "fact", text: "Redgum Constructions: $9,500,000 with the tank, $160,000 above the lowest." },
    ],
    card: {
      head: "Ready to apply · Procurement",
      lines: ["Add $420,000 to Redgum Constructions: the detention tank its tender left out"],
      button: "Apply",
      doneHead: "Applied · Procurement",
      done: "Added and applied on the Main Works comparison.",
    },
  },

  // ---------- administering the contract ----------
  {
    id: "brief",
    phase: "Construction",
    said: true,
    ask: "Brief me.",
    // Go's answer from the project's own records, with no model call.
    took: `Answered in ${took(SPEED.briefMs)}. No AI call.`,
    steps: [
      { kind: "lead", text: "Two things need you today." },
      { kind: "point", text: "RFI-002, deep soil and the driveway crossover, is overdue with Axis Studio: 2 working days late." },
      { kind: "point", text: "2 cost lines have claims to date above the line's budget." },
    ],
  },
  {
    id: "eot",
    phase: "Construction",
    said: true,
    ask: "Reject EOT-1: the crane is the builder's own plant.",
    steps: [],
    card: {
      head: "Ready to respond · Correspondence",
      lines: ["EOT-1, crane breakdown: rejected", "Recorded on the item; nobody is mailed"],
      quote: "Extension of time claim EOT-1 is rejected. The crane is the builder's own plant.",
      final: true,
      button: "Respond",
      doneHead: "Responded · Correspondence",
      done: "Responded on EOT-1. The response is frozen.",
    },
    confirm: "Go ahead.",
  },
];

/** A scene's place in the list, by its id. */
export const sceneIndex = (id: string) => SCENES.findIndex(s => s.id === id);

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

/** How long a finished turn is left to be read: longer for more words. */
function readingTime(s: Scene) {
  const c = s.card;
  const text = [...s.steps.map(st => st.text), s.answer ?? "", ...(c ? [...c.lines, ...(c.plan ?? []), c.quote ?? ""] : [])].join(" ");
  return Math.max(2300, Math.min(5200, 900 + words(text).length * 85));
}

export function timeline(s: Scene): Timeline {
  const input: number[] = [];
  let t: number;
  if (s.said) {
    t = 420; // the mic opens before the first word
    for (const w of words(s.ask)) { input.push(t); t += 150 + w.length * 16 + (/[,.:?]$/.test(w) ? 140 : 0); }
  } else {
    t = 280;
    for (const c of s.ask) { input.push(t); t += /[,.:?]/.test(c) ? 170 : 24; }
  }
  const sent = t + 420;
  const steps: number[] = [];
  let at = sent + 620;
  for (const st of s.steps) { steps.push(at); at += st.kind === "point" ? 260 : st.kind === "fact" ? 380 : 430; }
  const answer = at;
  if (s.answer) at += 420;
  const card = at;
  const ready = s.card ? card + 320 : at;
  const confirm: number[] = [];
  const read = readingTime(s);
  let press = Infinity, done = Infinity, end: number;
  if (s.card) {
    if (s.confirm) {
      let c = ready + Math.max(1500, read - 900);
      for (const w of words(s.confirm)) { confirm.push(c); c += 220 + w.length * 14; }
      press = c + 380;
    } else {
      press = ready + read;
    }
    done = press + 260;
    end = done + 2500;
  } else {
    end = ready + read + 1500;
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
