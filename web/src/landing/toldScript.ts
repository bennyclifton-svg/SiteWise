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
        "Start the tender for Civil, its RFP drafted from the profile",
        "Invite Catchment Works, Basinworks and Flowmark",
        "Close on Friday 18 December 2026 at 5:00 pm",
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
      { text: "Read three fee proposals" },
      { kind: "fact", text: "Lantern Workshop $248,000, the lowest. Axis Studio $286,000, $38,000 above. Commonline $332,000, $84,000 above. All excluding GST." },
      { kind: "fact", text: "All three exclude other consultants' fees, council fees and contributions, and certifier fees." },
      { kind: "fact", text: "Only Lantern excludes coordinating the waste collection vehicle path." },
    ],
    answer: "Lantern allows six site visits during construction; Axis and Commonline state no limit.",
  },

  // ---------- planning ----------
  {
    id: "council-rfi",
    phase: "Planning",
    ask: "Council's RFI on the DA is in. Register it, due on council's date, then raise an RFI to Axis Studio on the deep soil and the crossover, and one to Catchment Works on the detention tank, both due a week earlier.",
    steps: [{ text: "Read council's request on DA/2025/0733: four matters, due 18 December" }],
    card: {
      head: "Ready to apply · Correspondence",
      lines: [
        "Add council's RFI on DA/2025/0733, yours, due 18 December 2026",
        "Add an RFI to Axis Studio: deep soil and the driveway crossover, due 11 December 2026",
        "Add an RFI to Catchment Works: the detention tank, due 11 December 2026",
      ],
      button: "Apply",
      doneHead: "Applied · Correspondence",
      done: "RFI-004 registered; RFI-005 and RFI-006 raised, each due 11 December.",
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
      plan: ["Respond on RFI-004, with M-100 and ACO-001 attached", "Send it to da.assessment@blacktowncouncil.example.com, with both documents"],
      quote: "…located as shown on M-100, with a sound power level no greater than 65 dB(A), to meet the night-time criterion at the nearest neighbour.",
      final: true,
      button: "Do all 2",
      doneHead: "Responded and sent · Correspondence",
      done: "Responded on RFI-004 and sent to council. It is in Messages.",
    },
  },
  {
    id: "consent",
    phase: "Planning",
    said: true,
    ask: "What does the consent need before the construction certificate?",
    steps: [
      { kind: "lead", text: "Two conditions fall before the construction certificate, and both are open." },
      { kind: "point", text: "Condition 6: a current BASIX certificate for 11 dwellings." },
      { kind: "point", text: "Condition 9: pay the section 7.11 contribution." },
    ],
    answer: "The register holds seven of the consent's conditions, so others may fall before it too.",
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
      lines: ["Add 13 lines to Construction, each with its budget from QS-001", "From Preliminaries, $690,000, to Margin, $340,000"],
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
    steps: [{ text: "Tender terms set on Main Works: our RFT, 23 drawings and 13 reports", undo: true }],
    card: {
      head: "Ready to release · Procurement",
      lines: [
        "To Ironbark Building Group, Redgum Constructions and Calderline Projects",
        "RFT-001 and 36 documents, closing Friday 29 January 2027 at 2:00 pm",
      ],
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
      quote: "Q: Is the detention tank included in the tender? A: Yes, the detention tank is in the tender.",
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
      lines: ["Add $420,000 to Redgum Constructions: the detention tank, from its clarification"],
      button: "Apply",
      doneHead: "Applied · Procurement",
      done: "Added and counted on the Main Works comparison. Redgum's quoted price stays as quoted.",
    },
  },

  // ---------- administering the contract ----------
  {
    id: "variation",
    phase: "Construction",
    ask: "Ironbark wants $68,500 for VO-007. What did the QS allow, and what does it do to the date?",
    steps: [
      { text: "Read the QS's cost advice CA-014 and program note PN-006" },
      { kind: "fact", text: "The QS allows $68,500 for the tank change: a forecast allowance, not an approved variation." },
      { kind: "fact", text: "The redesign adds ten calendar days: forecast completion moves from 13 September to 23 September 2027." },
    ],
    answer: "The note is a forecast only. The contract date stays 13 September 2027 unless an extension of time is granted.",
  },
  {
    id: "claim",
    phase: "Construction",
    ask: "Assess claim 4 as claimed, except roofing at $80,000, the trusses are only half delivered, and nothing for VO-007 until it is approved. Hold $45,000 retention.",
    steps: [{ text: "Read claim PC-04 from Ironbark: $1,048,500 claimed" }],
    card: {
      head: "Ready to apply · Claims",
      lines: [
        "Accept PC-04 at every row's claimed amount",
        "Roofing and external envelope: $80,000 to date (trusses are only half delivered)",
        "VO-007 detention tank change: $0 to date (not yet approved)",
        "Hold $45,000 retention",
      ],
      button: "Apply",
      doneHead: "Applied · Claims",
      done: "PC-04 assessed: $900,000 scheduled, $45,000 retention held.",
    },
  },
  {
    id: "claim-schedule",
    phase: "Construction",
    ask: "Issue claim 4's payment schedule and send it to Ironbark.",
    steps: [],
    answer: "The schedule is due 18 December 2026, to check.",
    card: {
      head: "2 steps ready · Claims",
      lines: [],
      plan: ["Issue the payment schedule for PC-04: $900,000 scheduled, $45,000 retention, $940,500 payable", "Send it to Ironbark Building Group, as issued"],
      final: true,
      button: "Do all 2",
      doneHead: "Issued and sent · Claims",
      done: "Payment schedule PC-04 issued and sent. It is in Messages.",
    },
  },
  {
    id: "eot",
    phase: "Construction",
    said: true,
    ask: "Reject EOT-1: the crane is the builder's own plant.",
    steps: [],
    card: {
      head: "Ready to respond · Correspondence",
      lines: ["EOT-1, tower crane breakdown: rejected", "Recorded on the item; nobody is mailed"],
      quote: "EOT-1 is rejected. The crane is the builder's own plant.",
      final: true,
      button: "Respond",
      doneHead: "Responded · Correspondence",
      done: "Responded on EOT-1. The response is frozen.",
    },
    confirm: "Go ahead.",
  },
  {
    id: "eot-grant",
    phase: "Construction",
    said: true,
    ask: "Grant EOT-2 three days of the five, and tell me the new completion date.",
    steps: [{ text: "Read EOT-2 from Ironbark: five days claimed for wet weather" }],
    answer: "Once you press it, completion moves from 13 September 2027 to 16 September 2027.",
    card: {
      head: "Ready to respond · Correspondence",
      lines: ["EOT-2, wet weather: granted in part, 3 days", "Recorded on the item; nobody is mailed"],
      quote: "EOT-2 is granted 3 days of the 5 days claimed, for wet weather stopping work on the slab and frame.",
      final: true,
      button: "Respond",
      doneHead: "Responded · Correspondence",
      done: "Responded on EOT-2. The response is frozen.",
    },
    confirm: "Go ahead.",
  },
  {
    id: "trade-quotes",
    phase: "Trade tender",
    ask: "Peel's plumbing quote leaves out the rainwater tanks. Add $38,500 for them and compare the three again.",
    steps: [{ text: "Added to Peel Plumbing: rainwater tanks, $38,500, counted like for like", undo: true }],
    answer: "Like for like, the order is now Coastline Hydraulics $412,000, Peel Plumbing $418,500, Tidewater Plumbing Services $455,000. Peel's quoted price is unchanged.",
  },
  {
    id: "delay",
    phase: "Construction",
    said: true,
    ask: "Ironbark's notice of delay came in today: rain stopped the slab pour for two days. Register it, and remind me in five days to check for their EOT claim.",
    steps: [
      { text: "Notice of delay from Ironbark registered: rain stopped the slab pour for two days", undo: true },
      { text: "Reminder added for you, due 9 December 2026: check for Ironbark's EOT claim", undo: true },
    ],
  },
  {
    id: "brief",
    phase: "Construction",
    said: true,
    ask: "Brief me.",
    // Go's answer from the project's own records, with no model call.
    took: `Answered in ${took(SPEED.briefMs)}. No AI call.`,
    steps: [
      { kind: "point", text: "Check for Ironbark's EOT claim on the slab pour delay is due with you Wednesday." },
      { kind: "point", text: "Forecast final cost $10,128,500 is over the total budget $10,060,000 by $68,500." },
    ],
  },

  // ---------- reporting ----------
  {
    id: "report",
    phase: "Reporting",
    said: true,
    ask: "Update this month's report, note that the tank redesign cost ten days, and issue it.",
    steps: [
      { text: "Report updated from the screens' figures as at today", undo: true },
      { text: "Note added to the summary: the tank redesign cost ten days", undo: true },
    ],
    card: {
      head: "Ready to issue · Report",
      lines: ["The project report, draft 1, dated 4 December 2026", "Frozen as a PDF as it stands; sending it is a separate Send"],
      final: true,
      button: "Issue",
      doneHead: "Issued · Report",
      done: "Issued the project report for 4 December 2026. It has not been sent.",
    },
    confirm: "Issue it.",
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
