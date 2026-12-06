// The comments chapter: a drawing from the sample marked up in SiteWise's
// own viewer and sent back. The picture is A-101 Rev D zoomed on Townhouse 1
// (docs/landing_demo_corpus/seven-hills/generate-landing-drawing.py draws
// the sheet, renders this view and writes markup.json, where every feature
// the marks land on is measured in the view's points). Over it: a revision
// cloud round the accessible bathroom, a box round the entry's two levels,
// and three comments set as the viewer sets them (number square, white
// ground, a border in the mark colour), slender in the clear field east of
// the boundary, each with its arrow to its spot. The column lists them as
// they are saved, and Send goes with the comments.
//
// The cloud, the box, the arrows and the typing are Web Animations, so the
// stage's one clock pauses them; which tool is pressed, the column and Send
// follow the clock's reading. With reduced motion, or off its turn, the view
// is finished: every mark drawn and the comments sent.

import type { Ref } from "react";
import view from "./markup.json";
import markupPng from "./markup.webp";

type Pt = [number, number];
const [VW, VH] = view.view as Pt;
const RED = "#D32F2F";
const STROKE = 1.8; // a mark's line, in the view's points (about 2 px on screen, as the viewer draws)
const SIZE = 8.6; // the comments' text size, kept small and slender
const LINE = 1.3 * SIZE;
const PAD = 0.35 * SIZE;
const ARROW = (SIZE * 2) / 13; // the viewer's comment line width for this text size
const CHAR = 22; // ms per character typed

type Kind = "cloud" | "box" | "comment";
interface Comment { kind: Kind; words: string[]; at: Pt; tip: Pt }

const [bx1, by1, bx2, by2] = view.bath;
const [ex1, ey1, ex2, ey2] = view.entry;
const CLOUD: [number, number, number, number] = [bx1 - 8, by1 - 8, bx2 - bx1 + 16, by2 - by1 + 16];
const BOX: [number, number, number, number] = [ex1, ey1, ex2 - ex1, ey2 - ey1];
const NOTE_X = view.boundary + 14;

/** What a project manager would leave on this sheet: each about something drawn on it. */
export const COMMENTS: Comment[] = [
  {
    kind: "cloud",
    words: ["Accessible bathroom door", "opens inward. Please", "confirm with the access", "consultant."],
    at: [NOTE_X, by1 - 8],
    tip: [CLOUD[0] + CLOUD[2] + 4, (by1 + by2) / 2],
  },
  {
    kind: "box",
    words: ["Path RL 47.380 to FFL", "47.550 is a 170 mm step.", "TH1 is meant to be", "step-free."],
    at: [NOTE_X, ey1 - 26],
    tip: [BOX[0] + BOX[2] + 1, (ey1 + ey2) / 2],
  },
  {
    kind: "comment",
    words: ["Show where the three", "240 L bins are kept:", "garage or courtyard?"],
    at: [NOTE_X, ey2 + 26],
    tip: view.garageDoor as Pt,
  },
];

const height = (c: Comment) => 2 * PAD + c.words.length * LINE;

/** The arrow from the comment's block to its spot, as the viewer draws it: a shaft and a filled head. */
function arrow(c: Comment) {
  const from: Pt = [c.at[0], Math.min(Math.max(c.tip[1], c.at[1]), c.at[1] + height(c))];
  const dx = c.tip[0] - from[0], dy = c.tip[1] - from[1];
  const len = Math.hypot(dx, dy), ux = dx / len, uy = dy / len;
  const head = 5 * ARROW, half = head * Math.tan((25 * Math.PI) / 180);
  const base: Pt = [c.tip[0] - ux * head, c.tip[1] - uy * head];
  return {
    shaft: `M${f(base[0])} ${f(base[1])}L${f(from[0])} ${f(from[1])}`,
    head: [c.tip, [base[0] - uy * half, base[1] + ux * half], [base[0] + uy * half, base[1] - ux * half]].map(p => `${f(p[0])},${f(p[1])}`).join(" "),
  };
}

/** A revision cloud: each side cut into equal chords, each a scallop bulging outward (the viewer's rule). */
function cloudPath([x, y, w, h]: number[], width: number) {
  const corners: Pt[] = [[x, y], [x + w, y], [x + w, y + h], [x, y + h]];
  let d = `M${f(x)} ${f(y)}`;
  for (let s = 0; s < 4; s++) {
    const a = corners[s], b = corners[(s + 1) % 4];
    const L = Math.hypot(b[0] - a[0], b[1] - a[1]);
    const n = Math.max(2, Math.round(L / (6 * width))), r = L / n / 2;
    for (let i = 1; i <= n; i++) d += `A${f(r)} ${f(r)} 0 0 1 ${f(a[0] + ((b[0] - a[0]) * i) / n)} ${f(a[1] + ((b[1] - a[1]) * i) / n)}`;
  }
  return `${d}Z`;
}
const f = (v: number) => String(Math.round(v * 100) / 100);

// ---------- When each thing happens, in ms from the chapter's start ----------

type Step = { tool: Kind; draw?: [number, number]; head: number; shaft: [number, number]; note: number; lines: [number, number][]; saved: number };
function schedule() {
  let t = 300;
  const steps: Step[] = COMMENTS.map(c => {
    let draw: [number, number] | undefined;
    if (c.kind !== "comment") { draw = [t + 250, t + 1150]; t += 1350; }
    const head = t + 250, shaft: [number, number] = [head, head + (c.kind === "comment" ? 450 : 320)];
    const note = shaft[1];
    let at = note + 120;
    const lines = c.words.map(w => { const span: [number, number] = [at, at + w.length * CHAR]; at = span[1] + 70; return span; });
    const saved = at + 60;
    t = saved + 220;
    return { tool: c.kind, draw, head, shaft, note, lines, saved };
  });
  const press = t + 200, card = press + 350, send = card + 1150, sent = send + 380;
  return { steps, toolsFrom: steps.map(s => (s.draw ? s.draw[0] : s.head) - 250), press, card, send, sent, end: sent + 500 };
}
export const MARKUP = schedule();

/** The tool pressed at t: the one drawing, else Select. */
function toolAt(t: number): "select" | Kind {
  for (let i = MARKUP.steps.length - 1; i >= 0; i--) {
    const s = MARKUP.steps[i];
    if (t >= MARKUP.toolsFrom[i]) {
      if (s.draw && t < s.draw[1] + 150) return s.tool;
      return t < s.saved ? "comment" : "select";
    }
  }
  return "select";
}

/** Starts the chapter from an empty page: the marks are drawn and the words typed on the stage's clock. */
export function playMarkup(root: HTMLElement | null): Animation[] {
  if (!root || typeof root.animate !== "function") return [];
  const q = (sel: string) => root.querySelector<SVGElement | HTMLElement>(sel);
  const anims: Animation[] = [];
  const run = (el: Element | null, frames: Keyframe[], delay: number, duration: number, easing = "cubic-bezier(.16, 1, .3, 1)") => {
    if (el) anims.push(el.animate(frames, { delay, duration, easing, fill: "both" }));
  };
  const draw = [{ strokeDashoffset: 1 }, { strokeDashoffset: 0 }];
  const show = [{ opacity: 0 }, { opacity: 1 }];
  MARKUP.steps.forEach((s, i) => {
    if (s.draw) run(q(`[data-lm="shape-${i}"]`), draw, s.draw[0], s.draw[1] - s.draw[0], "cubic-bezier(.45, .05, .35, 1)");
    run(q(`[data-lm="head-${i}"]`), show, s.head, 90, "linear");
    run(q(`[data-lm="shaft-${i}"]`), draw, s.shaft[0], s.shaft[1] - s.shaft[0], "ease-out");
    run(q(`[data-lm="note-${i}"]`), [{ opacity: 0, transform: "scale(.96)" }, { opacity: 1, transform: "none" }], s.note, 180);
    root.querySelectorAll(`[data-lm="note-${i}"] .lm-note-line`).forEach((line, j) => {
      const [a, b] = s.lines[j];
      // The right inset ends past the line, so the last glyph's overhang is never cut.
      run(line, [{ clipPath: "inset(-2px 100% -2px -2px)" }, { clipPath: "inset(-2px -6px -2px -2px)" }], a, b - a, `steps(${COMMENTS[i].words[j].length}, end)`);
    });
  });
  return anims;
}

export function MarkupScreen({ t, frameRef }: { t: number; frameRef: Ref<HTMLDivElement> }) {
  const tool = toolAt(t);
  const saved = MARKUP.steps.filter(s => t >= s.saved).length;
  const pressed = t >= MARKUP.press;
  const card = t >= MARKUP.card;
  const sending = t >= MARKUP.send && t < MARKUP.sent;
  const sent = t >= MARKUP.sent;
  return (
    <figure className="landing-shot lm">
      <div className="landing-shot-frame lm-viewer" ref={frameRef}>
        <div className="lm-head" aria-hidden="true">
          <span className="lm-close"><svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg></span>
          <span className="lm-title"><span className="lm-number">A-101</span>Ground floor plans, townhouses 1 to 6</span>
          <span className="lm-meta">Rev D · Axis Studio</span>
          <span className="lm-toggle"><IconComment /><span>Comment</span>{saved > 0 && <b>{saved}</b>}</span>
          <span className="lm-dots"><i /><i /><i /></span>
        </div>
        <div className="lm-body">
          <div className="lm-page">
            <Tools tool={tool} />
            <div className="lm-sheet"><div className="lm-pic">
              <img src={markupPng} width={view.width} height={view.height} alt="A-101, the ground floor plan of the sample's townhouses, zoomed on Townhouse 1. A revision cloud is drawn round its accessible bathroom and a box round its front door, where the path is RL 47.380 and the floor FFL 47.550. Three numbered comments sit in the margin with arrows: 1, Accessible bathroom door opens inward. Please confirm with the access consultant. 2, Path RL 47.380 to FFL 47.550 is a 170 mm step. TH1 is meant to be step-free. 3, Show where the three 240 L bins are kept: garage or courtyard? The comments are then sent with the drawing to Axis Studio." />
              <svg className="lm-marks" viewBox={`0 0 ${VW} ${VH}`} preserveAspectRatio="none" aria-hidden="true">
                {COMMENTS.map((c, i) => {
                  const a = arrow(c);
                  return (
                    <g key={i}>
                      {c.kind === "cloud" && <path data-lm={`shape-${i}`} d={cloudPath(CLOUD, STROKE)} pathLength={1} className="lm-stroke" strokeWidth={STROKE} />}
                      {c.kind === "box" && <path data-lm={`shape-${i}`} d={`M${BOX[0]} ${BOX[1]}h${BOX[2]}v${BOX[3]}h${-BOX[2]}z`} pathLength={1} className="lm-stroke" strokeWidth={STROKE} />}
                      <path data-lm={`shaft-${i}`} d={a.shaft} pathLength={1} className="lm-stroke" strokeWidth={ARROW} />
                      <polygon data-lm={`head-${i}`} points={a.head} fill={RED} stroke={RED} strokeWidth={ARROW / 4} strokeLinejoin="round" />
                    </g>
                  );
                })}
              </svg>
              {COMMENTS.map((c, i) => (
                <div key={i} className="lm-note" data-lm={`note-${i}`} aria-hidden="true"
                  style={{ left: `${(c.at[0] / VW) * 100}%`, top: `${(c.at[1] / VH) * 100}%` }}>
                  <span className="lm-no">{i + 1}</span>
                  <span className="lm-words">{c.words.map((w, j) => <span key={j} className="lm-note-line">{w}</span>)}</span>
                </div>
              ))}
            </div></div>
          </div>
          <div className="lm-column" aria-hidden="true">
            <div className="lm-band">Comments</div>
            <ol className="lm-list">
              {COMMENTS.slice(0, saved).map((c, i) => (
                <li key={i}><span className="lm-no">{i + 1}</span><span>{c.words.join(" ")}</span></li>
              ))}
            </ol>
            {!card && saved > 0 && <div className="lm-foot"><span className="lm-btn" data-pressed={pressed || undefined}>Send comments…</span></div>}
            {card && (
              <div className="lm-send">
                <p className="lm-send-to"><span>To</span>Mei Chen, Axis Studio</p>
                <p className="lm-send-doc"><span>A-101 Ground floor plans, townhouses 1 to 6 - comments.pdf</span><em>{COMMENTS.length} comments</em></p>
                <p className="lm-tick"><Tick />With my comments</p>
                <p className="lm-radio"><i />Commented sheets only</p>
                {sent
                  ? <p className="lm-sent"><Tick />Sent. A-101 itself is unchanged.</p>
                  : <span className="lm-btn lm-btn-primary" data-pressed={sending || undefined}>Send</span>}
              </div>
            )}
          </div>
        </div>
      </div>
    </figure>
  );
}

/** The pen set at the page's left edge, as in comment mode. */
function Tools({ tool }: { tool: "select" | Kind }) {
  const tools: { id: string; d: string }[] = [
    { id: "select", d: "M4 2.5v10.5l2.9-2.7 2 4.2 1.7-.8-2-4.1H12.5z" },
    { id: "comment", d: "M6.5 2.5h7v6h-7zM8.5 5.5h3M6.5 8.5l-4 5" },
    { id: "box", d: "M3 3.5h10v9H3z" },
    { id: "cloud", d: "M3 4.5A1.67 1.67 0 0 1 6.33 4.5A1.67 1.67 0 0 1 9.67 4.5A1.67 1.67 0 0 1 13 4.5A2 2 0 0 1 13 8.5A2 2 0 0 1 13 12.5A1.67 1.67 0 0 1 9.67 12.5A1.67 1.67 0 0 1 6.33 12.5A1.67 1.67 0 0 1 3 12.5A2 2 0 0 1 3 8.5A2 2 0 0 1 3 4.5z" },
    { id: "line", d: "M3 13L13 3" },
    { id: "polygon", d: "M3 12.5L4.5 4 11 2.5 13.5 9 8 13.5z" },
    { id: "snip", d: "M3 6V3h3M10 3h3v3M13 10v3h-3M6 13H3v-3" },
  ];
  return (
    <div className="lm-tools" aria-hidden="true">
      {tools.map(x => <span key={x.id} className="lm-tool" data-on={x.id === tool || undefined}><svg viewBox="0 0 16 16"><path d={x.d} /></svg></span>)}
      <span className="lm-rule" />
      <span className="lm-colour" data-on><i /></span>
      <span className="lm-colour" data-blue><i /></span>
      <span className="lm-rule" />
      <span className="lm-tool"><svg viewBox="0 0 16 16"><path d="M5.5 3.5l-3 3 3 3M2.5 6.5h7a3.5 3.5 0 0 1 0 7H7" /></svg></span>
      <span className="lm-tool"><svg viewBox="0 0 16 16"><path d="M1.5 13L5 3.5 8.5 13M2.8 9.8h4.4M9.5 13l2.25-5.5L14 13M10.3 11.2h2.9" /></svg></span>
    </div>
  );
}

function IconComment() {
  return <svg viewBox="0 0 16 16"><path d="M6.5 2.5h7v6h-7zM8.5 5.5h3M6.5 8.5l-4 5" /></svg>;
}

function Tick() {
  return <svg viewBox="0 0 16 16"><path d="m3.5 8.5 3 3 6-6.5" /></svg>;
}
