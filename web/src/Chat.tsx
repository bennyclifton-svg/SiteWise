import { useCallback, useEffect, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import { ApiError, request } from "./api";
import type { WorkbenchView } from "./LeftNav";
import { REPORT_PLACE, dialogOf, hostOf, screenSelection, tableOf, whenReady, type ChatPlace } from "./chatView";
import { eventStatus, openSteps, planHead, stepViews, storedStatus, type Plan, type StepEvent, type StepStatus } from "./chatPlan";
import { mayReopen, readBack, type TurnHeard } from "./voice";
import { listenForAsks, needsPlaceholder, setChatOn, takeHandOff, type Ask } from "./chatBrief";
import { useVoice, type HeardHow } from "./useVoice";
import { VoiceNote, MicButton, HeardWords, RepliesSwitch, useVoiceReplies, voiceFirstUse } from "./ChatVoice";
import { MoreMenu } from "./PageActions";
import { runLive, runsApi, useRuns, type WorkRun } from "./runsApi";
import "./chat.css";

// The chat strip: one input at the foot of the middle panel. A typed
// instruction is carried out at once and shown as a card with Undo; a
// change that needs the PM's word waits on a card with Apply. This file is
// loaded after the workbench has rendered, so opening a project costs
// nothing for it.

interface Mark { start: number; end: number; kind: "fact" | "quote" | "source" | "seen" | "check" | "verdict"; note?: string; document_id?: string; page?: number }
/** A line of an answer Go wrote (the brief): a click moves the screen. */
interface AnswerLine { text: string; view?: View; go?: string; thread?: string }
interface Answer { text: string; marks?: Mark[]; question?: boolean; coverage?: string; unchecked?: number; lines?: AnswerLine[]; say?: string }
interface Card {
  kind: "change" | "prepared"; area: string; lines: string[] | null; change_id?: string; undo?: string; prepared_id?: string; why?: string; refs?: string[]; program_version?: number;
  /** A press (an act that leaves the building): its button's verb, its head, the exact words that go, and that it cannot be undone. */
  act?: string; head?: string; words?: string; final?: boolean;
}
/** A screen move from the view tool: ids are full ids Go checked against the project. */
interface View { do: "show" | "open" | "select" | "only" | "clear"; table?: string; ids?: string[]; dialog?: string; fields?: Record<string, string>; line: string; shown?: string }
interface ChatEvent { type: string; text?: string; tool?: string; card?: Card; answer?: Answer; view?: View; plan?: Plan; step?: StepEvent; turn_id?: string; conversation_id?: string }
interface StoredPrepared { id: string; state: string; result?: { card?: Card; refused?: string } }
interface StoredTurn { id: string; text: string; status: string; answer?: { events?: ChatEvent[] }; prepared?: StoredPrepared[] }

interface Turn {
  key: string;
  /** The stored turn's id, once Go has said it (a plan is pressed by it). */
  id?: string;
  text: string;
  status: "running" | "done" | "failed";
  doing: string;
  streamed: string;
  answer?: Answer;
  cards: CardState[];
  /** What each screen move did, in Go's words. */
  moved: string[];
  error?: string;
  /** Two or more waiting changes are one plan card; steps say where each stands. */
  plan?: Plan;
  steps: Record<string, StepStatus>;
  planBusy?: boolean;
  planNote?: string;
}
interface CardState { card: Card; state: "" | "busy" | "undone" | "dismissed" | "pressed"; note?: string }

const VIEW: Record<string, WorkbenchView> = { cost_plan: "costs", costs: "costs", profile: "profile", program: "program", procurement: "procurement", specifications: "specifications",
  register: "correspondence", delivery: "correspondence", correspondence: "correspondence", messages: "correspondence", report: "report" };
const AREA: Record<string, string> = { cost_plan: "Cost Plan", profile: "Profile", program: "Program", procurement: "Procurement", register: "Correspondence", correspondence: "Correspondence", report: "the project report",
  delivery: "Correspondence", mail: "Correspondence", claims: "Cost Plan", variations: "Cost Plan", invoices: "Cost Plan", reports: "the project report" };
const DOING: Record<string, string> = {
  read: "Reading the records…", find: "Looking it up…", apply: "Making the change…", calc: "Working it out…",
  documents: "Looking through the documents…", passages: "Reading the documents…", messages: "Checking the inbox…", view: "Moving the screen…",
};
// Where each table chat can name lives (internal/httpapi/chat_screen.go).
// The register and the messages are Correspondence's tabs; the documents are the right-hand panel.
const PLACE: Record<string, ChatPlace> = { documents: "documents", messages: "correspondence", cost_lines: "costs", program: "program", procurement: "procurement", register: "correspondence", variations: "costs", claims: "costs", claim_rows: "costs" };

/** The key Go's undo names a change by: its change id, or the Program version it left. */
const undoKey = (c: Card) => c.undo === "program" ? `program:${c.program_version ?? ""}` : c.change_id ?? "";
const markUndone = (turns: Turn[], key: string): Turn[] => turns.map(t => ({ ...t, cards: t.cards.map(c => c.card.kind === "change" && undoKey(c.card) === key ? { ...c, state: "undone" } : c) }));
/** A press card decided by the PM's words ("send it", "cancel") in a later turn. */
const markDecided = (turns: Turn[], prepared: string, state: "pressed" | "dismissed"): Turn[] =>
  turns.map(t => ({ ...t, cards: t.cards.map(c => c.card.kind === "prepared" && c.card.prepared_id === prepared ? { ...c, state } : c) }));
/** Sets one plan step's status, in whichever turn's plan holds it. */
const setStep = (turns: Turn[], prepared: string, status: StepStatus): Turn[] =>
  turns.map(t => t.plan?.steps.some(s => s.prepared_id === prepared) ? { ...t, steps: { ...t.steps, [prepared]: status } } : t);
/** Applies a stored or streamed event that decides an earlier card. */
function decided(turns: Turn[], e: ChatEvent): Turn[] {
  if (e.type === "undone" && e.text) return markUndone(turns, e.text);
  if (e.type === "dismissed" && e.text) return setStep(markDecided(turns, e.text, "dismissed"), e.text, { state: "dismissed", open: false });
  if (e.type === "pressed" && e.text) return markDecided(turns, e.text, e.type);
  if (e.type === "step" && e.step) return setStep(turns, e.step.prepared_id, { ...eventStatus(e.step), fresh: true });
  return turns;
}

// Words shows the exact words a press sends, a few lines until expanded.
function Words({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const long = text.split("\n").length > 4 || text.length > 360;
  return <div className="chat-words">
    <p className={`chat-words-text${long && !all ? " chat-words-clipped" : ""}`}>{text}</p>
    {long && <button type="button" className="chat-more" aria-expanded={all} onClick={() => setAll(a => !a)}>{all ? "Show less" : "Show all the words"}</button>}
  </div>;
}

/** A card's head: the press's own words, or what happened to the change. */
function cardHead(card: Card, state: CardState["state"]): string {
  if (state === "pressed") return "Done below";
  if (card.head) return card.head;
  if (card.kind === "prepared") return "Ready to apply";
  return state === "undone" ? "Undone" : "Changed";
}

function fromStored(t: StoredTurn): Turn {
  const turn: Turn = { key: t.id, id: t.id, text: t.text, status: t.status === "failed" ? "failed" : "done", doing: "", streamed: "", cards: [], moved: [], steps: {} };
  for (const e of t.answer?.events ?? []) {
    // A stored move is shown, never made again: the screen is the PM's now.
    if (e.type === "view" && e.view) turn.moved.push(e.view.line);
    if (e.card) turn.cards.push({ card: e.card, state: "" });
    if (e.type === "answer" && e.answer) turn.answer = e.answer;
    if (e.type === "error") turn.error = e.text;
    if (e.type === "plan" && e.plan) turn.plan = e.plan;
  }
  // Where each prepared change stands now: a plan's steps, or a single
  // card done or dismissed since the turn.
  for (const p of t.prepared ?? []) {
    if (turn.plan?.steps.some(s => s.prepared_id === p.id)) {
      turn.steps[p.id] = storedStatus(p.state, p.result);
      continue;
    }
    turn.cards = turn.cards.map(c => {
      if (c.card.prepared_id !== p.id) return c;
      if (p.state === "applied" && p.result?.card) return { card: p.result.card, state: "" };
      return p.state === "dismissed" ? { ...c, state: "dismissed", note: p.result?.refused } : c;
    });
  }
  return turn;
}

/** readEvents reads a stream of chat events, calling on for each. */
async function readEvents(res: Response, on: (ev: ChatEvent) => void) {
  const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader();
  let pending = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    pending += value;
    const frames = pending.split("\n\n");
    pending = frames.pop() ?? "";
    for (const frame of frames) if (frame.startsWith("data: ")) on(JSON.parse(frame.slice(6)) as ChatEvent);
  }
}

// The model writes light Markdown (**bold**, # headings) though the answer
// is shown as text. Bold pairs and heading lines become bold; any lone ** left
// where a pair crossed a quotation is dropped, never shown.
function inline(text: string, key: string): ReactNode[] {
  const out: ReactNode[] = [];
  text.split(/(\*\*[^*\n]+?\*\*|^#{1,4} [^\n]*$)/m).forEach((part, i) => {
    if (!part) return;
    const bold = /^\*\*([^*\n]+?)\*\*$/.exec(part) ?? /^#{1,4} ([^\n]*)$/.exec(part);
    if (bold) out.push(<strong key={`${key}-${i}`}>{bold[1]}</strong>);
    else out.push(part.replaceAll("**", ""));
  });
  return out;
}

// Marked renders the checked answer: Go's figures, quotations that link to
// their page, and anything the assistant typed itself under the squared
// highlighter ("check it").
function Marked({ answer, onOpenDocument }: { answer: Answer; onOpenDocument: (id: string) => void }) {
  const out: ReactNode[] = [];
  let at = 0;
  const marks = (answer.marks ?? []).filter(m => m.kind !== "seen").sort((a, b) => a.start - b.start);
  marks.forEach((m, i) => {
    if (m.start < at) return;
    out.push(...inline(answer.text.slice(at, m.start), `t${i}`));
    const words = inline(answer.text.slice(m.start, m.end), `m${i}`);
    if ((m.kind === "quote" || m.kind === "source") && m.document_id) {
      const id = m.document_id;
      out.push(<button key={i} type="button" className="chat-quote" title={m.note} onClick={() => onOpenDocument(id)}>{words}</button>);
    } else if (m.kind === "fact") {
      out.push(<span key={i} className="chat-fact" title={m.note}>{words}</span>);
    } else {
      out.push(<mark key={i} className="mark-check chat-check" title={m.note}>{words}</mark>);
    }
    at = m.end;
  });
  out.push(...inline(answer.text.slice(at), "end"));
  return <p className="chat-answer">{out}</p>;
}

// moveScreen makes one view event happen: the table's view is shown first,
// then its setter is called once the table has registered. It resolves with
// a note when the move could not be made, or "".
async function moveScreen(v: View, onShow: (view: WorkbenchView) => void, onShowDocuments: () => void, onShowRegister: () => void, onShowMessages: () => void): Promise<string> {
  if (v.dialog === "award") {
    const pkg = v.fields?.package ?? "", column = v.fields?.column ?? "";
    onShow("procurement");
    const table = await whenReady(() => tableOf("procurement"));
    table?.open?.(pkg);
    const dialog = await whenReady(() => dialogOf(`award:${pkg}`));
    if (!dialog) return "The award dialog could not be opened. Open the package's prices and press Award.";
    dialog.open({ package: pkg, column });
    return "";
  }
  if (v.dialog === "tenders") {
    // Procurement's table: every package, where its tender stands, its firms.
    onShow("procurement");
    const tab = await whenReady(() => dialogOf("tenders"));
    if (!tab) return "Procurement could not be opened. Open it from the left.";
    return tab.open({}) || "";
  }
  if (v.dialog === "tender" || v.dialog === "release" || v.dialog === "addendum" || v.dialog === "clarification" || v.dialog === "closeout") {
    // The Tender sheet opens on Procurement; with release, its Release
    // dialog opens filled in from the sheet and the PM presses Release.
    const pkg = v.fields?.package ?? "";
    onShow("procurement");
    const sheet = await whenReady(() => dialogOf("tender"));
    if (!sheet) return "The Tender sheet could not be opened. Open it from the package's row in Procurement.";
    sheet.open({ package: pkg });
    if (v.dialog === "tender") return "";
    if (v.dialog === "closeout") {
      // Close-out letters open with Go's wording; the PM presses Send.
      const letters = await whenReady(() => dialogOf(`closeout:${pkg}`));
      if (!letters) return "Close-out letters could not be opened. Press Close-out letters on the Tender sheet.";
      return letters.open({ package: pkg }) || "";
    }
    if (v.dialog === "clarification") {
      // Send opens To that one firm, with a neutral opening; the PM presses Send.
      const clarify = await whenReady(() => dialogOf(`clarification:${pkg}`));
      if (!clarify) return "Send a clarification could not be opened. Use it in the Tender sheet's menu.";
      return clarify.open({ package: pkg, firm: v.fields?.firm ?? "" }) || "";
    }
    if (v.dialog === "addendum") {
      // Add addendum opens with the draft chat wrote; the PM presses Issue.
      const add = await whenReady(() => dialogOf(`addendum:${pkg}`));
      if (!add) return "Add addendum could not be opened. Press Add addendum on the Tender sheet.";
      return add.open({ package: pkg }) || "";
    }
    const dialog = await whenReady(() => dialogOf(`release:${pkg}`));
    if (!dialog) return "Release could not be opened. Press Release on the Tender sheet.";
    return dialog.open({ package: pkg }) || "";
  }
  if (v.dialog === "share") {
    // Share is the project's one dialog; chat opens it filled in, the PM presses Create link.
    const dialog = await whenReady(() => dialogOf("share"));
    if (!dialog) return "Share could not be opened. Use Share… on the document, report or invited firm.";
    dialog.open(v.fields ?? {});
    return "";
  }
  if (v.dialog === "respond") {
    // The item's sheet opens with its reply written in; the PM presses Record reply.
    onShowRegister();
    const sheet = await whenReady(() => dialogOf("respond"));
    if (!sheet) return "The item could not be opened. Open it from the Register.";
    sheet.open(v.fields ?? {});
    return "";
  }
  if (v.dialog === "send" && v.fields?.rfi) {
    // An RFI is sent from its own sheet: it opens with To, Cc and Subject
    // filled in, and the PM presses Send there.
    onShowRegister();
    const sheet = await whenReady(() => dialogOf("rfi-sheet"));
    if (!sheet) return "The RFI could not be opened. Open it from the Register.";
    sheet.open(v.fields);
    return "";
  }
  if (v.dialog === "send") {
    // Send is the project's one dialog; chat opens it filled in, the PM presses Send.
    const dialog = await whenReady(() => dialogOf("send"));
    if (!dialog) return "Send could not be opened. Use Send… on the documents.";
    dialog.open(v.fields ?? {});
    return "";
  }
  if (v.dialog === "claim") {
    // A claim's panel opens filled in; the PM presses Issue there. Chat never issues.
    onShow("costs");
    const dialog = await whenReady(() => dialogOf("claim"));
    if (!dialog) return "The claim could not be opened. Open it from its PAY SCH chip on the Claims / Invoices tab.";
    dialog.open(v.fields ?? {});
    return "";
  }
  if (v.dialog === "report") {
    // The project report opens in its reader; with issue, its issue form
    // opens filled in and the PM presses Issue. Chat never issues.
    const report = v.fields?.report ?? "";
    onShow(REPORT_PLACE);
    const entry = await whenReady(() => dialogOf("report"));
    if (!entry) return "The project report could not be opened. Open it with Project report.";
    entry.open({ report });
    if (v.fields?.issue !== "yes") return "";
    const form = await whenReady(() => dialogOf(`report-issue:${report}`));
    if (!form) return "The issue form could not be opened. Press Issue report on the report.";
    form.open({});
    return "";
  }
  const place = PLACE[v.table ?? ""];
  if (!place) return "";
  if (v.table === "register") onShowRegister(); else if (v.table === "messages") onShowMessages(); else if (place === "documents") onShowDocuments(); else onShow(place);
  hostOf(v.table ?? "")?.();
  if (v.do === "show") return "";
  const table = await whenReady(() => tableOf(v.table ?? ""));
  if (!table) return "That table isn't on screen yet. Open it and ask again.";
  const ids = v.ids ?? [];
  if (v.do === "select") table.select(ids);
  else if (v.do === "only") table.only(ids, v.shown);
  else if (v.do === "clear") table.clear();
  else if (v.do === "open" && ids[0]) table.open?.(ids[0]);
  return "";
}

/** Whether a card is a step of its turn's plan, shown on the plan card. */
const inPlan = (t: Turn, card: Card) => !!card.prepared_id && !!t.plan?.steps.some(s => s.prepared_id === card.prepared_id);

const STEP_WORD: Record<string, string> = { waiting: "Waiting", done: "Done", refused: "Refused", dismissed: "Dismissed", not_run: "Did not run" };

// PlanCard is one instruction's waiting steps as one card: numbered, each in
// Go's words, a press's full words behind its own expand, one press for all.
// Each step ticks as Go says it is done.
function PlanCard({ turn, plan, onDoAll, onDismiss, onStep, onUndo }: {
  turn: Turn; plan: Plan; onDoAll: () => void; onDismiss: () => void; onStep: (prepared: string) => void; onUndo: (prepared: string, status: StepStatus) => void;
}) {
  const views = stepViews(plan, turn.steps);
  const open = openSteps(views);
  const busy = !!turn.planBusy;
  const running = busy ? open[0]?.step.prepared_id : undefined;
  const stopped = views.some(v => v.shown === "refused" || v.shown === "done");
  const card = (id: string) => turn.cards.find(c => c.card.prepared_id === id)?.card;
  const spent = open.length === 0;
  const label = open.length === 1 ? open[0].step.act ?? "Apply" : `Do all ${open.length}`;
  return (
    <div className={`chat-card chat-card-prepared chat-plan${spent ? " chat-plan-spent" : ""}`}>
      <p className="chat-card-head">{planHead(views, busy)}</p>
      <ol className="chat-steps">
        {views.map(v => {
          const id = v.step.prepared_id, c = card(id), s = v.status;
          const here = id === running;
          return (
            <li key={id} className={`chat-step chat-step-${v.shown}${here ? " chat-step-running" : ""}${s.fresh ? " chat-step-fresh" : ""}`}>
              <span className="chat-step-mark" aria-hidden="true">
                {v.shown === "done" ? <svg viewBox="0 0 16 16" width="12" height="12"><path className="chat-tick" d="M3.5 8.5l3 3 6-7" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" /></svg> : v.n}
              </span>
              <div className="chat-step-body">
                <p className="chat-step-line">
                  <span className="sr-only">Step {v.n}, {here ? "working" : STEP_WORD[v.shown]}: </span>
                  {v.shown === "done" && s.lines?.length ? s.lines.join(" ") : v.step.line}
                  {s.undone && " Undone."}
                </p>
                {c?.act && v.shown !== "done" && v.shown !== "dismissed" && <StepDetails card={c} />}
                {v.shown === "refused" && s.note && <p className="chat-note" role="alert">{s.note}</p>}
                {v.shown === "not_run" && <p className="chat-muted">Did not run.</p>}
                {v.shown === "done" && s.note && <p className="chat-note" role="alert">{s.note}</p>}
                {((stopped && s.open && !busy) || (v.shown === "done" && s.undo === "change" && !s.undone)) && (
                  <div className="chat-card-actions">
                    {stopped && s.open && !busy && <button type="button" className="btn btn-small" onClick={() => onStep(id)}>{v.step.act ?? "Apply"}</button>}
                    {v.shown === "done" && s.undo === "change" && !s.undone && <button type="button" className="btn btn-small" onClick={() => onUndo(id, s)}>Undo</button>}
                  </div>
                )}
              </div>
            </li>
          );
        })}
      </ol>
      {!spent && views.some(v => v.step.final && v.status.open) && <p className="chat-muted">This cannot be undone.</p>}
      {turn.planNote && <p className="chat-note" role="alert">{turn.planNote}</p>}
      {!spent && (
        <div className="chat-card-actions">
          <button type="button" className="btn btn-small btn-primary" disabled={busy || !turn.id} onClick={onDoAll}>{busy ? "Working…" : label}</button>
          <button type="button" className="btn btn-small" disabled={busy || !turn.id} onClick={onDismiss}>Dismiss</button>
        </div>
      )}
    </div>
  );
}

// StepDetails holds a press step's full card (who, what, the exact words)
// behind one expand, so the plan reads as its steps first.
function StepDetails({ card }: { card: Card }) {
  const [shown, setShown] = useState(false);
  return <div className="chat-step-details">
    <button type="button" className="chat-more chat-more-flush" aria-expanded={shown} onClick={() => setShown(s => !s)}>{shown ? "Hide what goes" : "Show what goes"}</button>
    {shown && <>
      <ul>{(card.lines ?? []).map((line, n) => <li key={n}>{line}</li>)}</ul>
      {card.words && <Words text={card.words} />}
      {card.why && <p className="chat-why">{card.why}</p>}
    </>}
  </div>;
}

export default function Chat({ projectId, pick = null, onConversation, view, openDocument, openRegister = null, onShow, onShowDocuments, onShowRegister, onShowMessages, onOpenDocument }: {
  projectId: string; view: WorkbenchView; openDocument: string | null;
  /** A chat the left nav picked: its id, or "" for a new one. n moves on every pick. */
  pick?: { id: string; n: number } | null;
  /** The conversation now open, after a load or a finished turn: the nav reads its list again. */
  onConversation?: (id: string) => void;
  /** The register row open as a sheet in the middle panel. */
  openRegister?: string | null;
  onShow: (view: WorkbenchView) => void; onShowDocuments: () => void; onShowRegister: () => void; onShowMessages: () => void; onOpenDocument: (id: string) => void;
}) {
  const [turns, setTurns] = useState<Turn[]>([]);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState(false);
  const [unavailable, setUnavailable] = useState("");
  // What is the PM's when something is overdue with them (Go's count), for the placeholder.
  const [needs, setNeeds] = useState(0);
  const conversation = useRef("");
  const warmed = useRef(false);
  const log = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const base = `/projects/${projectId}`;
  // Voice (Slice 3): the input holds dictated words; how often the mic has
  // reopened since the PM last spoke; whether spoken turns are read back.
  const dictated = useRef(false);
  const reopened = useRef(0);
  const holding = useRef(false);
  const [replies, setReplies] = useVoiceReplies();
  const [firstUse, setFirstUse] = useState(false);
  // What a turn that only moved the screen did, said in one line on the
  // folded bar until the PM types or opens the chat.
  const [movedLine, setMovedLine] = useState("");
  const voice = useVoice({
    onWords: words => { dictated.current = true; setText(words); },
    onDone: (words, how: HeardHow) => {
      holding.current = false;
      if (words) reopened.current = 0;
      if (how === "send") { void submit(words, true); return; }
      if (!words) return;
      dictated.current = true;
      setText(words);
      if (how === "hold") voice.setNote(`Heard “${words}”. Press Send if that's right.`);
      input.current?.focus();
    },
  });
  const listen = (mode: "tap" | "hold" = "tap") => {
    voice.hush();
    reopened.current = 0;
    if (voiceFirstUse()) setFirstUse(true);
    voice.start(mode);
  };

  // Reads a conversation's turns: the latest when id is "", else that one.
  const load = (id: string, live: () => boolean, then?: (available: boolean) => void) => {
    const q = id ? `?conversation=${encodeURIComponent(id)}` : "";
    request<{ available: boolean; unavailable: string; needs?: number; turns: (StoredTurn & { conversation_id: string })[] }>("GET", `${base}/chat${q}`).then(v => {
      if (!live()) return;
      setUnavailable(v.available ? "" : v.unavailable);
      setChatOn(v.available);
      setNeeds(v.needs ?? 0);
      let shown = v.turns.map(fromStored);
      // A step's state came with its turn; later turns' marks are for the cards.
      for (const t of v.turns) for (const e of t.answer?.events ?? []) if (e.type !== "step") shown = decided(shown, e);
      setTurns(shown);
      conversation.current = v.turns.at(-1)?.conversation_id ?? id;
      onConversation?.(conversation.current);
      then?.(v.available);
    }, () => { if (live()) setUnavailable("Chat can't be reached right now."); });
  };

  // Work runs (plan 2026-12-08, section 8): the project's switch for work
  // ahead sits in this strip's own menu, and a run of the PM's that ends
  // while they are here raises one line with a link to its thread.
  const { runs, autoWork, loaded: runsLoaded } = useRuns(projectId);
  const [switching, setSwitching] = useState(false);
  const [finished, setFinished] = useState<WorkRun | null>(null);
  const seenLive = useRef(new Set<string>());
  useEffect(() => {
    for (const r of runs) {
      if (runLive(r)) seenLive.current.add(r.id);
      else if (seenLive.current.delete(r.id) && r.mine) {
        setFinished(r);
        // What it left waiting counts in the placeholder; the nav lists its thread.
        request<{ needs?: number }>("GET", `${base}/chat`).then(v => setNeeds(v.needs ?? 0), () => undefined);
        onConversation?.(conversation.current);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [runs]);
  const toggleWorkAhead = () => {
    if (switching) return;
    setSwitching(true);
    runsApi.setAutoWork(projectId, !autoWork)
      .catch(() => setMovedLine("Work ahead could not be switched. Try again."))
      .finally(() => setSwitching(false));
  };
  // A run's thread, opened from a button or a line: here, expanded.
  const openThread = useRef<(id: string) => void>(() => undefined);
  openThread.current = id => { if (busy || !id) return; setFinished(null); setOpen(true); load(id, () => true); };
  useEffect(() => {
    const open = (e: Event) => openThread.current((e as CustomEvent<string>).detail);
    window.addEventListener("sitewise:chat-thread", open);
    return () => window.removeEventListener("sitewise:chat-thread", open);
  }, []);

  // A screen's ask (askChat): Ask SiteWise… writes its words in, selected;
  // Draft sends them as typed. While a turn runs, or with chat off, the
  // words wait in the input. done ends the caller's "Drafting…".
  const asked = useRef<(ask: Ask) => void>(() => undefined);
  asked.current = ask => {
    if (ask.fill || busy || unavailable) {
      setOpen(true);
      dictated.current = false;
      setText(ask.text);
      setTimeout(() => { input.current?.focus(); input.current?.select(); });
      ask.done();
      return;
    }
    void submit(ask.text, false, ask.quiet).finally(ask.done);
  };

  useEffect(() => {
    let live = true;
    let stop = () => {};
    conversation.current = "";
    load("", () => live, available => {
      // Words the Projects page handed to this project are sent as if typed
      // here; with chat off they wait in the input.
      const handed = takeHandOff(projectId);
      if (handed && available) void submit(handed.text, handed.spoken);
      else if (handed) setText(handed.text);
      // Asks are taken once the conversation is known, so they join it.
      stop = listenForAsks(ask => asked.current(ask));
    });
    return () => { live = false; stop(); setChatOn(false); };
    // submit is this render's; the hand-off is taken once, as the strip opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [base]);

  // A chat picked in the left nav opens here, expanded; + starts an empty one.
  useEffect(() => {
    if (!pick || busy) return;
    let live = true;
    setOpen(true);
    if (pick.id === "") {
      conversation.current = "";
      setTurns([]);
      onConversation?.("");
    } else load(pick.id, () => live);
    input.current?.focus();
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pick]);

  useEffect(() => { log.current?.scrollTo({ top: log.current.scrollHeight }); }, [turns, open]);

  const patch = useCallback((key: string, change: (t: Turn) => Turn) => setTurns(all => all.map(t => t.key === key ? change(t) : t)), []);
  const patchCard = (key: string, index: number, change: Partial<CardState>) => patch(key, t => ({ ...t, cards: t.cards.map((c, i) => i === index ? { ...c, ...change } : c) }));

  // Focusing the strip warms the model's cache, once, so the first command is quick.
  const warm = () => {
    if (warmed.current || unavailable) return;
    warmed.current = true;
    request("POST", `${base}/chat/warm`, {}).catch(() => undefined);
  };

  function send(e: FormEvent) {
    e.preventDefault();
    void submit(text, dictated.current);
  }

  // submit sends one message; spoken when its words were dictated. A spoken
  // turn is read back, short, when voice replies are on; a typed one never is.
  async function submit(said: string, spoken: boolean, quiet = false) {
    const typed = said.trim();
    if (!typed || busy) return;
    const key = `new-${Date.now()}`;
    dictated.current = false;
    voice.setNote("");
    setFirstUse(false);
    setText("");
    setBusy(true);
    // Folded, the strip is one bar with nothing above it, so a message
    // sent from it opens the chat to show its answer. A turn that only moved
    // the screen folds it again at the end, as a brief's line does: the
    // screen is its answer, and the bar says what moved.
    const moves: string[] = [];
    setMovedLine("");
    if (!quiet) setOpen(true);
    // What the turn came to, for the read-back.
    const heard: TurnHeard = { cards: [] };
    setTurns(all => [...all, { key, text: typed, status: "running", doing: "Thinking…", streamed: "", cards: [], moved: [], steps: {} }]);
    const fail = (message: string) => { heard.error = message; patch(key, t => ({ ...t, status: "failed", doing: "", error: message })); };
    // What is on screen as Enter is pressed: ids and counts only, never titles.
    const screen = { view, open: openDocument ? { kind: "document", id: openDocument } : openRegister ? { kind: "register", id: openRegister } : undefined, selected: screenSelection(view) };
    try {
      const res = await fetch(`/api${base}/chat`, {
        method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ conversation_id: conversation.current, text: typed, screen, ...(spoken ? { spoken: true } : {}) }),
      });
      if (!res.ok || !res.body) {
        fail(res.status === 404 ? "This conversation is no longer available. Nothing was changed." : "Chat is unavailable. Nothing was changed.");
        return;
      }
      await readEvents(res, ev => {
        if (ev.card) heard.cards.push(ev.card);
        else if (ev.type === "answer" && ev.answer) heard.answer = ev.answer;
        else if (ev.type === "plan" && ev.plan) heard.plan = ev.plan;
        else if (ev.type === "go") heard.answer = { text: `Opened ${AREA[ev.text ?? ""] ?? ev.text}.` };
        if (ev.type === "text") patch(key, t => ({ ...t, doing: "", streamed: t.streamed + (ev.text ?? "") }));
        else if (ev.type === "tool") patch(key, t => ({ ...t, doing: DOING[ev.tool ?? ""] ?? "Working…", streamed: "" }));
        else if (ev.card) patch(key, t => ({ ...t, doing: "", cards: [...t.cards, { card: ev.card!, state: "" }] }));
        else if (ev.type === "answer") patch(key, t => ({ ...t, doing: "", streamed: "", answer: ev.answer }));
        else if (ev.type === "plan" && ev.plan) { const plan = ev.plan; patch(key, t => ({ ...t, plan })); }
        else if (ev.type === "view" && ev.view) {
          const v = ev.view;
          moves.push(v.line);
          patch(key, t => ({ ...t, doing: "", moved: [...t.moved, v.line] }));
          void moveScreen(v, onShow, onShowDocuments, onShowRegister, onShowMessages).then(note => { if (note) patch(key, t => ({ ...t, error: note })); });
        }
        else if ((ev.type === "undone" || ev.type === "pressed" || ev.type === "dismissed") && ev.text) setTurns(all => decided(all, ev));
        else if (ev.type === "step" && ev.step) setTurns(all => decided(all, ev));
        else if (ev.type === "go") { const view = VIEW[ev.text ?? ""]; if (view) { moves.push(`Opened ${AREA[ev.text ?? ""] ?? ev.text}.`); onShow(view); } patch(key, t => ({ ...t, doing: "", answer: { text: `Opened ${AREA[ev.text ?? ""] ?? ev.text}.` } })); }
        else if (ev.type === "error") fail(ev.text ?? "Chat is unavailable. Nothing was changed.");
        else if (ev.type === "done") { conversation.current = ev.conversation_id ?? conversation.current; onConversation?.(conversation.current); patch(key, t => t.status === "running" ? { ...t, id: ev.turn_id, status: "done", doing: "" } : { ...t, id: ev.turn_id }); }
      });
      patch(key, t => t.status === "running" ? { ...t, status: "failed", doing: "", error: "The connection dropped. Check the screen before trying again." } : t);
    } catch {
      fail("Can't reach SiteWise. Check the screen before trying again.");
    } finally {
      setBusy(false);
      if (moves.length > 0 && heard.cards.length === 0 && !heard.plan && !heard.error) { setOpen(false); setMovedLine(moves.join(" ")); }
      else if (quiet) {
        // A draft that only changed records stays folded: the fields on
        // screen are its answer, and the bar keeps the Undo in reach. A
        // question, a card to click, a plan or a failure opens the chat.
        const needsYou = heard.error || heard.plan || heard.answer?.text || heard.cards.some(c => c.kind !== "change") || (heard.cards.length === 0 && moves.length === 0);
        if (needsYou) setOpen(true);
        else setMovedLine([...moves, heard.cards.length ? "Drafted. Open the chat to undo it." : ""].filter(Boolean).join(" "));
      }
      // Back to the strip, unless the PM has moved on to a cell editor or
      // another control while the turn ran: a view never takes focus.
      const active = document.activeElement;
      if (!active || active === document.body || active.closest(".chat")) input.current?.focus();
    }
    if (spoken && replies && voice.canSpeak) sayBack(heard);
  }

  // sayBack reads a spoken turn's result aloud. When it asks something, the
  // mic reopens once for a few seconds so the PM can simply answer; never a
  // second time until the PM has spoken.
  function sayBack(heard: TurnHeard) {
    const { text: words, asks } = readBack(heard);
    if (!words) return;
    const reopen = voice.supported && mayReopen(asks, reopened.current);
    voice.speak(words, reopen ? () => { reopened.current++; voice.start("reopen"); } : undefined);
  }

  // Esc anywhere stops hearing and speaking at once, leaving the words.
  const { listening, speaking, hush, stop } = voice;
  useEffect(() => {
    if (!listening && !speaking) return;
    const esc = (e: globalThis.KeyboardEvent) => { if (e.key === "Escape") { e.preventDefault(); hush(); stop("keep"); } };
    window.addEventListener("keydown", esc, true);
    return () => window.removeEventListener("keydown", esc, true);
  }, [listening, speaking, hush, stop]);

  // Space held in an empty strip is push-to-talk, sent on release.
  function onKey(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key !== " " || !voice.supported || !!unavailable) return;
    if (holding.current) { e.preventDefault(); return; }
    if (e.repeat || text !== "" || busy || voice.listening) return;
    e.preventDefault();
    holding.current = true;
    listen("hold");
  }
  function onKeyUp(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === " " && holding.current) { e.preventDefault(); voice.stop("send"); }
  }

  async function undo(key: string, index: number, card: Card) {
    patchCard(key, index, { state: "busy", note: "" });
    try {
      if (card.undo === "program") {
        const program = await request<{ program: { version: number } }>("GET", `${base}/program`);
        await request("POST", `${base}/program/undo`, { version: program.program.version });
      } else {
        await request("POST", `${base}/changes/${card.change_id}/undo`, {});
      }
      patchCard(key, index, { state: "undone" });
    } catch (err) {
      const changed = err instanceof ApiError && (err.status === 422 || err.status === 409);
      patchCard(key, index, { state: "", note: changed ? "Can't undo: this has changed since." : "Undo didn't go through. Try again." });
    }
  }

  async function decide(key: string, index: number, card: Card, apply: boolean) {
    patchCard(key, index, { state: "busy", note: "" });
    try {
      const done = await request<Card>("POST", `${base}/chat/prepared/${card.prepared_id}/${apply ? "apply" : "dismiss"}`, {});
      if (apply) patchCard(key, index, { card: done, state: "" });
      else patchCard(key, index, { state: "dismissed" });
    } catch (err) {
      let note = "That didn't go through. Try again.";
      const said = () => { try { return (JSON.parse((err as ApiError).message) as { message?: string }).message ?? ""; } catch { return ""; } };
      if (err instanceof ApiError && err.status === 422) note = said() || note;
      // Already decided, or a press whose card no longer matches the records: it is spent.
      if (err instanceof ApiError && err.status === 409) { patchCard(key, index, { state: "dismissed", note: said() || "This was already decided." }); return; }
      patchCard(key, index, { state: "", note });
    }
  }

  // follow makes a brief line's move: its view, or the area it names. A
  // move changes no record.
  function follow(key: string, l: AnswerLine) {
    // A line about what a run prepared opens that run's thread, and stays open.
    if (l.thread) { openThread.current(l.thread); return; }
    if (l.view) {
      void moveScreen(l.view, onShow, onShowDocuments, onShowRegister, onShowMessages).then(note => { if (note) patch(key, t => ({ ...t, error: note })); });
    } else if (l.go === "documents") onShowDocuments();
    else if (l.go === "correspondence" || l.go === "register") onShowRegister();
    else if (l.go && VIEW[l.go]) onShow(VIEW[l.go]);
    setOpen(false);
  }

  const patchStep = (prepared: string, status: StepStatus) => setTurns(all => setStep(all, prepared, status));
  const said = (err: unknown) => { try { return (JSON.parse((err as ApiError).message) as { message?: string }).message ?? ""; } catch { return ""; } };

  // Do all: Go presses the plan's steps in order, one at a time, and says
  // each as it is done; each step ticks as its word arrives.
  async function doAll(t: Turn) {
    if (!t.id || !t.plan || t.planBusy) return;
    patch(t.key, x => ({ ...x, planBusy: true, planNote: "" }));
    try {
      const res = await fetch(`/api${base}/chat/plans/${t.id}/apply`, { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: "{}" });
      if (!res.ok || !res.body) throw new Error(String(res.status));
      await readEvents(res, ev => { if (ev.type === "step" && ev.step) setTurns(all => decided(all, ev)); });
      patch(t.key, x => ({ ...x, planBusy: false }));
    } catch {
      patch(t.key, x => ({ ...x, planBusy: false, planNote: "That didn't go through. Check the steps before trying again." }));
    }
  }

  async function dismissPlan(t: Turn) {
    if (!t.id || !t.plan) return;
    patch(t.key, x => ({ ...x, planBusy: true, planNote: "" }));
    try {
      await request("POST", `${base}/chat/plans/${t.id}/dismiss`, {});
      const views = stepViews(t.plan, t.steps);
      patch(t.key, x => ({ ...x, planBusy: false, steps: { ...x.steps, ...Object.fromEntries(openSteps(views).map(v => [v.step.prepared_id, { state: "dismissed", open: false }])) } }));
    } catch {
      patch(t.key, x => ({ ...x, planBusy: false, planNote: "That didn't go through. Try again." }));
    }
  }

  // One step pressed on its own, after a plan stopped: its card's own route.
  async function pressStep(t: Turn, prepared: string) {
    patch(t.key, x => ({ ...x, planBusy: true, planNote: "" }));
    try {
      const done = await request<Card>("POST", `${base}/chat/prepared/${prepared}/apply`, {});
      patchStep(prepared, { state: "done", open: false, lines: done.lines ?? undefined, change_id: done.change_id, undo: done.undo, fresh: true });
    } catch (err) {
      const status = err instanceof ApiError ? err.status : 0;
      patchStep(prepared, { state: "refused", open: status !== 409, note: said(err) || "That didn't go through. Try again." });
    } finally {
      patch(t.key, x => ({ ...x, planBusy: false }));
    }
  }

  async function undoStep(prepared: string, status: StepStatus) {
    try {
      await request("POST", `${base}/changes/${status.change_id}/undo`, {});
      patchStep(prepared, { ...status, undone: true });
    } catch (err) {
      const changed = err instanceof ApiError && (err.status === 422 || err.status === 409);
      patchStep(prepared, { ...status, note: changed ? "Can't undo: this has changed since." : "Undo didn't go through. Try again." });
    }
  }

  // Folded, nothing of the conversation shows: the strip alone, one bar
  // (owner, 6 December 2026).
  const shown = open ? turns : [];
  return (
    <section className={`chat${open ? " chat-open" : " chat-folded"}`} aria-label="Chat">
      {shown.length > 0 && (
        <div className="chat-log" ref={log} role="log" aria-live="polite">
          {shown.map(t => (
            <article key={t.key} className="chat-turn">
              <p className="chat-typed">{t.text}</p>
              <div className="chat-reply">
              <p className="chat-reply-who" aria-hidden="true">SiteWise</p>
              {t.cards.map(({ card, state, note }, i) => inPlan(t, card) ? null : (
                <div key={i} className={`chat-card chat-card-${card.kind}${state === "undone" || state === "dismissed" || state === "pressed" ? " chat-card-spent" : ""}`}>
                  <p className="chat-card-head">{cardHead(card, state)} · {AREA[card.area] ?? card.area}</p>
                  <ul>{(card.lines ?? []).map((line, n) => <li key={n}>{line}</li>)}</ul>
                  {card.words && <Words text={card.words} />}
                  {card.kind === "prepared" && card.why && state !== "dismissed" && state !== "pressed" && <p className="chat-why">{card.why}</p>}
                  {card.kind === "prepared" && card.act && card.final && state !== "dismissed" && state !== "pressed" && <p className="chat-muted">This cannot be undone.</p>}
                  {note && <p className="chat-note" role="alert">{note}</p>}
                  <div className="chat-card-actions">
                    {card.kind === "prepared" && state !== "dismissed" && state !== "pressed" && <>
                      <button type="button" className="btn btn-small btn-primary" disabled={state === "busy"} onClick={() => decide(t.key, i, card, true)}>{card.act ?? "Apply"}</button>
                      <button type="button" className="btn btn-small" disabled={state === "busy"} onClick={() => decide(t.key, i, card, false)}>Dismiss</button>
                    </>}
                    {state === "dismissed" && <span className="chat-muted">Dismissed. Nothing {card.act ? "went" : "was changed"}.</span>}
                    {card.kind === "change" && VIEW[card.area] && <button type="button" className="btn btn-small" onClick={() => { onShow(VIEW[card.area]); setOpen(false); }}>Show</button>}
                    {card.kind === "change" && card.undo && card.undo !== "none" && state !== "undone" && <button type="button" className="btn btn-small" disabled={state === "busy"} onClick={() => undo(t.key, i, card)}>Undo</button>}
                  </div>
                </div>
              ))}
              {t.plan && <PlanCard turn={t} plan={t.plan} onDoAll={() => doAll(t)} onDismiss={() => dismissPlan(t)} onStep={id => pressStep(t, id)} onUndo={undoStep} />}
              {t.moved.map((line, i) => <p key={`moved-${i}`} className="chat-answer">{line}</p>)}
              {t.doing && <p className="chat-doing">{t.doing}</p>}
              {t.streamed && !t.answer && <p className="chat-answer">{inline(t.streamed, "s")}</p>}
              {t.answer?.lines?.length ? (
                <ul className="chat-brief">
                  {t.answer.lines.map((l, i) => <li key={i}>{l.view || l.go || l.thread ? <button type="button" className="chat-quote" onClick={() => follow(t.key, l)}>{l.text}</button> : l.text}</li>)}
                </ul>
              ) : t.answer?.text && <Marked answer={t.answer} onOpenDocument={onOpenDocument} />}
              {t.answer?.coverage && <p className="chat-coverage">{t.answer.coverage}</p>}
              {!!t.answer?.unchecked && <p className="chat-coverage">Highlighted words are the assistant's own, not from your records. Check them.</p>}
              {t.error && <p className="chat-note" role="alert">{t.error}</p>}
              </div>
            </article>
          ))}
        </div>
      )}
      {!open && movedLine && <p className="chat-said" role="status">{movedLine}</p>}
      {finished && <p className="chat-said chat-finished" role="status">
        {finished.status === "done"
          ? <>SiteWise finished “{finished.title}”{finished.waiting ? `: ${finished.waiting} ${finished.waiting === 1 ? "card waits" : "cards wait"} for you` : ""}. </>
          : <>SiteWise did not finish “{finished.title}”{finished.note ? `: ${finished.note}` : "."} </>}
        {finished.conversation_id && <button type="button" className="chat-quote" onClick={() => openThread.current(finished.conversation_id!)}>Open it</button>}
      </p>}
      {(firstUse || voice.note) && <VoiceNote note={voice.note} />}
      <form className="chat-strip" onSubmit={send} data-hearing={voice.listening ? "" : undefined} data-sound={voice.sound ? "" : undefined}>
        <label className="sr-only" htmlFor="chat-input">Tell SiteWise what to change, or ask about this project</label>
        <div className="chat-field">
          <input id="chat-input" ref={input} value={text} disabled={!!unavailable} autoComplete="off" maxLength={4000}
            className={voice.listening && voice.words.length ? "field-plain chat-input-hearing" : "field-plain"}
            onChange={e => { setMovedLine(""); setFinished(null); voice.hush(); if (voice.listening) voice.stop("keep"); if (!e.target.value) dictated.current = false; setText(e.target.value); }}
            onFocus={warm} onKeyDown={onKey} onKeyUp={onKeyUp}
            placeholder={unavailable || (voice.listening ? "Listening…" : needsPlaceholder(needs) || "Tell SiteWise what to change, or ask about this project")} />
          {voice.listening && <HeardWords words={voice.words} />}
          {voice.supported && !unavailable && <span className="chat-ground" aria-hidden="true" />}
        </div>
        {unavailable.includes("Account") && <a className="chat-account" href="/account">Open Account</a>}
        {voice.supported && !unavailable && voice.canSpeak && <RepliesSwitch on={replies} onChange={on => { if (!on) voice.hush(); setReplies(on); }} />}
        <button type="submit" className="btn btn-small chat-send" disabled={busy || !text.trim() || !!unavailable}>{busy ? "Working…" : "Send"}</button>
        {voice.supported && !unavailable && (
          <MicButton listening={!!voice.listening} disabled={busy && !voice.listening}
            onClick={() => { if (voice.listening) voice.stop("keep"); else listen(); }} />
        )}
        {!unavailable && <MoreMenu label="Chat options" items={[{
          label: "Work ahead on this project", icon: null, checked: autoWork, disabled: !runsLoaded || switching, onSelect: toggleWorkAhead,
          note: "When mail arrives or the Profile is updated, SiteWise prepares the response or tailors the RFPs for you to check. Nothing is sent. Your organisation's monthly limit applies.",
        }]} />}
        <button type="button" className="chat-expand" aria-expanded={open} aria-label={open ? "Collapse chat" : "Expand chat"} title={open ? "Collapse chat" : "Expand chat"} onClick={() => setOpen(o => !o)}>
          <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path d={open ? "M3 6l5 5 5-5" : "M3 10l5-5 5 5"} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" /></svg>
        </button>
      </form>
    </section>
  );
}
