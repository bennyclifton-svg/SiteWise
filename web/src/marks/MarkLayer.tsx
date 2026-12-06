// The marks on one page: an SVG whose viewBox is the page in points, so a
// mark stays on its spot through zoom, scroll and redraw for free. In
// comment mode it takes the pointer (a tablet pen too) and draws; outside
// it, only the marks take a click, which opens comment mode on one. Snip
// drags a region and hands it on; it draws nothing that is kept. There is no
// freehand pen any more (owner, 6 December 2026): a pen mark made before
// still shows, moves, deletes and sends as it did.

import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import {
  COLOURS, arrow, bounds, closePolygon, cloudPath, commentArrow, commentBlock, corners, moveShape, onPage, polylinePath, rectFrom, resizeRect,
  commentWidth, roundPt, scaleOf, scaledSize, snap45, strokeWidth, textSize, wrapLines, wrapOf,
  type Colour, type CommentShape, type Corner, type PathShape, type Pt, type Rect, type RectShape, type Shape,
} from "./geometry";
import type { Content } from "./history";
import { MARK_FONT, contentOf, fontMetrics, isSent, measureText, type Mark } from "./record";
import type { MarksStore } from "./useMarks";

export type Tool = "select" | "comment" | "box" | "cloud" | "line" | "polygon" | "snip";

/** A comment being typed: a new one, or an existing one's words (key set).
 * The block sits on `anchor` by `align`: [0, 0] puts its top left there,
 * [1, 1] its bottom right, so the words sit on the side the drag went. */
export interface Draft {
  key?: string;
  page: number;
  page_w: number;
  page_h: number;
  tip: Pt | null;
  anchor: Pt;
  align: [0 | 1, 0 | 1];
  size: number;
  /** The width the words break at, in text sizes (WRAPS). */
  wrap: number;
  /** The text size against the zoom's own (TEXT_SCALES); size already carries it. */
  scale: number;
  width: number;
  colour: Colour;
  report: boolean;
  text: string;
}

export interface Marking {
  store: MarksStore;
  /** Comment mode. */
  on: boolean;
  hidden: boolean;
  tool: Tool;
  colour: Colour;
  /** A new comment's width (in text sizes) and text scale, as last picked. */
  wrap: number;
  scale: number;
  selected: string | null;
  select: (key: string | null) => void;
  /** Outside comment mode: a click on a mark opens comment mode on it. */
  openOn: (key: string) => void;
  draft: Draft | null;
  setDraft: (draft: Draft | null) => void;
  commitDraft: (draft: Draft) => void;
  /** Something half drawn that Escape cancels; null when nothing is. */
  setPending: (cancel: (() => void) | null) => void;
  /** Snip: a region dragged on a page, in page points. It saves no mark. */
  snip: (page: number, region: Rect) => void;
  /** The region last snipped, outlined while its note shows. */
  snipped: { page: number; region: Rect } | null;
}

type Gesture =
  | { type: "comment"; tip: Pt; now: Pt; screen: Pt; moved: boolean }
  | { type: "rect"; kind: "box" | "cloud"; from: Pt; now: Pt }
  | { type: "snip"; from: Pt; now: Pt }
  // A line or a polygon, a corner a click. A line pressed and dragged is drawn
  // at once (down, screen); a polygon closes on its first corner.
  | { type: "line"; polygon: boolean; points: Pt[]; hover: Pt | null; down: Pt | null; screen: Pt | null }
  | { type: "move"; key: string; from: Pt; before: Content; all: boolean; moved: boolean; screen: Pt }
  | { type: "corner"; key: string; corner: Corner; before: Content }
  | { type: "tip"; key: string; before: Content };

/** A press that travels less than this many pixels is a click. */
const CLICK = 4;
/** A polygon's click this near its first corner, in pixels, closes it. */
const CLOSE = 8;

export function MarkLayer({ page, width: pageW, height: pageH, marks, ctl }: { page: number; width: number; height: number; marks: Mark[]; ctl: Marking }) {
  const svg = useRef<SVGSVGElement>(null);
  const [pxPerPt, setPxPerPt] = useState(1);
  const [gesture, setGestureState] = useState<Gesture | null>(null);
  const gestureRef = useRef<Gesture | null>(null);
  const setGesture = (g: Gesture | null) => { gestureRef.current = g; setGestureState(g); };
  const size = { page_w: round(pageW), page_h: round(pageH) };

  // The page's scale on screen, for handle sizes and for a new mark's line and words.
  useLayoutEffect(() => {
    const el = svg.current;
    if (!el) return;
    const measure = () => { const w = el.getBoundingClientRect().width; if (w > 0) setPxPerPt(w / pageW); };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [pageW, ctl.hidden && !ctl.on]);

  // Escape cancels what is half drawn; Enter ends a line or closes a polygon;
  // Backspace takes back a line's or a polygon's last corner.
  const drawing = !!gesture && gesture.type !== "move" && gesture.type !== "corner" && gesture.type !== "tip";
  useEffect(() => {
    if (!drawing) return;
    ctl.setPending(() => setGesture(null));
    return () => ctl.setPending(null);
  }, [drawing]);
  useEffect(() => {
    if (gesture?.type !== "line") return;
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented) return;
      if (e.key === "Enter") { e.preventDefault(); finishLine(); }
      else if (e.key === "Backspace") { e.preventDefault(); dropCorner(); }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  });

  // A tool change ends a line or a polygon half drawn.
  useEffect(() => {
    const g = gestureRef.current;
    if (g?.type === "line" && ctl.tool !== (g.polygon ? "polygon" : "line")) finishLine();
  }, [ctl.tool]);

  if (ctl.hidden && !ctl.on) return null;

  const point = (e: { clientX: number; clientY: number }): Pt => {
    const r = svg.current!.getBoundingClientRect();
    return [((e.clientX - r.left) / r.width) * pageW, ((e.clientY - r.top) / r.height) * pageH];
  };
  const far = (a: Pt, b: Pt) => Math.hypot(a[0] - b[0], a[1] - b[1]) > CLICK;
  const markOf = (key: string) => marks.find(m => m.key === key);
  const lineWidth = () => strokeWidth(pxPerPt, pageW);
  const base = { ...size };

  // Two points within a pixel on screen are one.
  const same = (a: Pt, b: Pt) => Math.hypot(a[0] - b[0], a[1] - b[1]) * pxPerPt <= 1;
  const finishLine = () => {
    const g = gestureRef.current;
    if (g?.type !== "line") return;
    setGesture(null);
    // A polygon is saved as a line that ends on its first corner: the server
    // and the copy take it as a line, closed (no new kind, no migration).
    if (g.polygon) {
      const points = closePolygon(g.points, same);
      if (points) ctl.store.create({ kind: "line", page, shape: { ...base, points, width: lineWidth() } as PathShape, body: "", colour: ctl.colour, report: false });
      return;
    }
    // A double-click lands its point twice; a point on top of the last adds nothing.
    const points = g.points.filter((p, i) => i === 0 || !same(p, g.points[i - 1]));
    if (points.length >= 2) ctl.store.create({ kind: "line", page, shape: { ...base, points: points.map(roundPt), width: lineWidth() } as PathShape, body: "", colour: ctl.colour, report: false });
  };
  // Backspace: the last corner goes; with none left, so does the line.
  const dropCorner = () => {
    const g = gestureRef.current;
    if (g?.type !== "line") return;
    if (g.points.length <= 1) { setGesture(null); return; }
    setGesture({ ...g, points: g.points.slice(0, -1), down: null, screen: null });
  };

  const down = (e: ReactPointerEvent<SVGSVGElement>) => {
    if (e.button !== 0) return;
    const target = e.target as Element;
    const handle = target.closest<SVGElement>("[data-handle]");
    const hit = target.closest<SVGElement>("[data-mark-key]");
    if (!ctl.on) {
      // Only a mark takes a press outside comment mode.
      if (hit) { e.preventDefault(); e.stopPropagation(); ctl.openOn(hit.dataset.markKey!); }
      return;
    }
    e.preventDefault();
    const p = onPage(point(e), size);
    const screen: Pt = [e.clientX, e.clientY];
    const g = gestureRef.current;
    if (g?.type === "line") {
      const last = g.points[g.points.length - 1];
      // A click on a polygon's first corner closes it.
      if (g.polygon && g.points.length >= 3 && Math.hypot(p[0] - g.points[0][0], p[1] - g.points[0][1]) * pxPerPt <= CLOSE) { finishLine(); return; }
      const next = e.shiftKey ? onPage(snap45(last, p), size) : p;
      setGesture({ ...g, points: [...g.points, next], hover: next, down: null, screen: null });
      return;
    }
    svg.current?.setPointerCapture(e.pointerId);
    // Snip takes the region as drawn, marks and all: a press on a mark starts one too.
    if (ctl.tool === "snip") {
      ctl.select(null);
      setGesture({ type: "snip", from: p, now: p });
      return;
    }
    if (handle && hit) {
      const key = hit.dataset.markKey!, m = markOf(key);
      if (!m || isSent(m)) return;
      setGesture(handle.dataset.handle === "tip" ? { type: "tip", key, before: contentOf(m) } : { type: "corner", key, corner: handle.dataset.handle as Corner, before: contentOf(m) });
      return;
    }
    if (hit) {
      const key = hit.dataset.markKey!, m = markOf(key);
      ctl.select(key);
      if (m && !isSent(m) && m.state !== "failed") setGesture({ type: "move", key, from: p, before: contentOf(m), all: !!target.closest("[data-part='arrow']"), moved: false, screen });
      return;
    }
    ctl.select(null);
    switch (ctl.tool) {
      case "comment": setGesture({ type: "comment", tip: p, now: p, screen, moved: false }); break;
      case "box": case "cloud": setGesture({ type: "rect", kind: ctl.tool, from: p, now: p }); break;
      case "line": setGesture({ type: "line", polygon: false, points: [p], hover: p, down: p, screen }); break;
      case "polygon": setGesture({ type: "line", polygon: true, points: [p], hover: p, down: null, screen: null }); break;
    }
  };

  const move = (e: ReactPointerEvent<SVGSVGElement>) => {
    const g = gestureRef.current;
    if (!g) return;
    const p = onPage(point(e), size);
    switch (g.type) {
      case "comment": setGesture({ ...g, now: p, moved: g.moved || far(g.screen, [e.clientX, e.clientY]) }); break;
      case "rect": case "snip": setGesture({ ...g, now: p }); break;
      case "line": {
        const last = g.points[g.points.length - 1];
        setGesture({ ...g, hover: e.shiftKey ? onPage(snap45(last, p), size) : p });
        break;
      }
      case "move": {
        const moved = g.moved || far(g.screen, [e.clientX, e.clientY]);
        if (!moved) return;
        const m = markOf(g.key);
        if (!m) return;
        ctl.store.preview(g.key, moveShape(m.kind, g.before.shape as Shape, p[0] - g.from[0], p[1] - g.from[1], g.all));
        if (!g.moved) setGesture({ ...g, moved: true });
        break;
      }
      case "corner": {
        const r = (g.before.shape as RectShape).rect;
        ctl.store.preview(g.key, { ...(g.before.shape as RectShape), rect: resizeRect(r, g.corner, p) });
        break;
      }
      case "tip": ctl.store.preview(g.key, { ...(g.before.shape as CommentShape), tip: roundPt(p) }); break;
    }
  };

  const up = (e: ReactPointerEvent<SVGSVGElement>) => {
    const g = gestureRef.current;
    if (!g) return;
    const p = onPage(point(e), size);
    const width = lineWidth();
    if (g.type === "line") {
      // A press dragged to its end draws a straight line at once.
      if (g.down && g.screen && far(g.screen, [e.clientX, e.clientY])) {
        setGesture(null);
        const end = e.shiftKey ? onPage(snap45(g.down, p), size) : p;
        ctl.store.create({ kind: "line", page, shape: { ...base, points: [roundPt(g.down), roundPt(end)], width } as PathShape, body: "", colour: ctl.colour, report: false });
      } else setGesture({ ...g, down: null, screen: null });
      return;
    }
    setGesture(null);
    switch (g.type) {
      case "comment": {
        const dragged = g.moved || far(g.screen, [e.clientX, e.clientY]);
        const at = dragged ? p : g.tip;
        ctl.setDraft({
          page, ...size, tip: dragged ? roundPt(g.tip) : null, anchor: at,
          align: dragged ? [p[0] < g.tip[0] ? 1 : 0, p[1] < g.tip[1] ? 1 : 0] : [0, 0],
          size: scaledSize(textSize(pxPerPt, pageW), ctl.scale), wrap: ctl.wrap, scale: ctl.scale, width, colour: ctl.colour, report: false, text: "",
        });
        break;
      }
      case "rect": {
        const r = rectFrom(g.from, p);
        if (r[2] * pxPerPt < CLICK || r[3] * pxPerPt < CLICK) break;
        ctl.store.create({ kind: g.kind, page, shape: { ...base, rect: r.map(v => Math.round(v * 100) / 100) as Rect, width } as RectShape, body: "", colour: ctl.colour, report: false });
        break;
      }
      case "snip": {
        const r = rectFrom(g.from, p);
        if (r[2] * pxPerPt < CLICK || r[3] * pxPerPt < CLICK) break;
        ctl.snip(page, r);
        break;
      }
      case "move": case "corner": case "tip": {
        const m = markOf(g.key);
        if (!m || (g.type === "move" && !g.moved)) break;
        ctl.store.update(g.key, contentOf(m), g.before);
        break;
      }
    }
  };

  const doubleClick = (e: React.MouseEvent<SVGSVGElement>) => {
    if (!ctl.on || ctl.tool === "snip") return;
    if (gestureRef.current?.type === "line") { finishLine(); return; }
    // The press took the pointer, so the double-click lands on the layer: look beneath it.
    const hit = document.elementFromPoint(e.clientX, e.clientY)?.closest<SVGElement>("[data-mark-key]");
    const m = hit ? markOf(hit.dataset.markKey!) : undefined;
    if (!m || m.kind !== "comment" || isSent(m) || !("at" in m.shape)) return;
    const c = m.shape as CommentShape;
    ctl.setDraft({ key: m.key, page, ...size, tip: c.tip, anchor: c.at, align: [0, 0], size: c.size, wrap: wrapOf(c), scale: scaleOf(c), width: commentWidth(c), colour: m.colour, report: m.report, text: m.body });
  };

  const handlePx = 9 / pxPerPt;
  const editing = ctl.draft?.key;
  const shown = marks.filter(m => m.key !== editing);
  const selected = ctl.on ? shown.find(m => m.key === ctl.selected) : undefined;

  return <svg
    ref={svg}
    className="marks-layer"
    viewBox={`0 0 ${pageW} ${pageH}`}
    preserveAspectRatio="none"
    data-mode={ctl.on ? "on" : undefined}
    data-tool={ctl.on ? ctl.tool : undefined}
    data-page={page}
    onPointerDown={down}
    onPointerMove={move}
    onPointerUp={up}
    onPointerCancel={() => setGesture(null)}
    onDoubleClick={doubleClick}
  >
    {shown.map(m => <MarkShape key={m.key} mark={m} hitWidth={12 / pxPerPt} />)}
    {gesture && <GestureShape g={gesture} colour={COLOURS[ctl.colour]} width={lineWidth()} handle={9 / pxPerPt} />}
    {ctl.on && ctl.snipped?.page === page && !gesture && <path className="snip-region" d={rectPath(ctl.snipped.region)} />}
    {selected && <Selection mark={selected} handle={handlePx} />}
    {marks.filter(m => m.state === "failed").map(m => <NotSaved key={`f-${m.key}`} mark={m} pxPerPt={pxPerPt} onRetry={() => ctl.store.retry(m.key)} />)}
    {ctl.draft && ctl.draft.page === page && <DraftEditor draft={ctl.draft} number={ctl.draft.key ? marks.find(m => m.key === ctl.draft!.key)?.number ?? null : ctl.store.nextNumber} ctl={ctl} />}
  </svg>;
}

const round = (v: number) => Math.round(v * 100) / 100;

/** One saved mark, drawn by the rules the copy follows. */
export function MarkShape({ mark, hitWidth }: { mark: Mark; hitWidth: number }) {
  const colour = COLOURS[mark.colour];
  const common = { "data-mark-key": mark.key, "data-kind": mark.kind, "data-state": mark.state === "saved" ? undefined : mark.state, "data-sent": isSent(mark) || undefined, className: "mark" };
  if (mark.kind === "comment") {
    const c = mark.shape as CommentShape;
    if (!c.at) return null;
    return <g {...common} data-number={mark.number ?? undefined}><CommentBlock shape={c} colour={colour} number={mark.number} hitWidth={hitWidth} /></g>;
  }
  if (mark.kind === "box" || mark.kind === "cloud") {
    const s = mark.shape as RectShape;
    const d = mark.kind === "cloud" ? cloudPath(s.rect, s.width) : rectPath(s.rect);
    return <g {...common}>
      <path d={d} className="mark-hit" strokeWidth={Math.max(hitWidth, s.width)} />
      <path d={d} fill="none" stroke={colour} strokeWidth={s.width} strokeLinejoin="round" strokeLinecap="round" />
    </g>;
  }
  const s = mark.shape as PathShape;
  const d = polylinePath(s.points);
  return <g {...common}>
    <path d={d} className="mark-hit" strokeWidth={Math.max(hitWidth, s.width)} />
    <path d={d} fill="none" stroke={colour} strokeWidth={s.width} strokeLinejoin="round" strokeLinecap="round" />
  </g>;
}

function blockRect(c: CommentShape): Rect {
  const b = commentBlock(c.at, c.lines, c.size, measureText);
  return [b.x, b.y, b.w, b.h];
}

const rectPath = ([x, y, w, h]: Rect) => `M${x} ${y}h${w}v${h}h${-w}z`;

/** The number is set at the text size, shrunk to at most 0.8 of its square. */
function numberSize(number: number, size: number, line: number): number {
  const w = measureText(String(number), size);
  return w > 0.8 * line ? (size * 0.8 * line) / w : size;
}

/** A comment: its block (white ground, a border of half the width, the
 * number in a filled square, then the lines) and its arrow to the spot. */
function CommentBlock({ shape, colour, number, hitWidth, hideText }: { shape: CommentShape; colour: string; number: number | null; hitWidth?: number; hideText?: boolean }) {
  const { size } = shape;
  const width = commentWidth(shape);
  const b = commentBlock(shape.at, shape.lines, size, measureText);
  const a = commentArrow(b, shape.tip, width);
  return <>
    {a && <g data-part="arrow">
      {hitWidth && a.shaft && <line className="mark-hit" x1={a.shaft[0][0]} y1={a.shaft[0][1]} x2={shape.tip![0]} y2={shape.tip![1]} strokeWidth={Math.max(hitWidth, width)} />}
      {a.shaft && <line x1={a.shaft[0][0]} y1={a.shaft[0][1]} x2={a.shaft[1][0]} y2={a.shaft[1][1]} stroke={colour} strokeWidth={width} strokeLinecap="round" />}
      <polygon points={a.head.map(p => p.join(",")).join(" ")} fill={colour} stroke={colour} strokeWidth={width / 4} strokeLinejoin="round" />
    </g>}
    <rect x={b.x} y={b.y} width={b.w} height={b.h} fill="#FFFFFF" stroke={colour} strokeWidth={width / 2} />
    <rect x={b.square[0]} y={b.square[1]} width={b.line} height={b.line} fill={colour} />
    {number !== null && <text className="mark-text" x={b.square[0] + b.line / 2} y={b.baselines[0]} textAnchor="middle" fill="#FFFFFF" fontSize={numberSize(number, size, b.line)}>{number}</text>}
    {!hideText && shape.lines.map((line, i) => <text key={i} className="mark-text" x={b.textX} y={b.baselines[i]} fill={colour} fontSize={size} xmlSpace="preserve">{line}</text>)}
  </>;
}

/** What a press is drawing, before it is saved. */
function GestureShape({ g, colour, width, handle }: { g: Gesture; colour: string; width: number; handle: number }) {
  const stroke = { fill: "none", stroke: colour, strokeWidth: width, strokeLinejoin: "round" as const, strokeLinecap: "round" as const };
  switch (g.type) {
    case "comment": {
      if (!g.moved) return null;
      const a = arrow(g.now, g.tip, width);
      return a && <g className="mark-drawing">
        {a.shaft && <line x1={a.shaft[0][0]} y1={a.shaft[0][1]} x2={a.shaft[1][0]} y2={a.shaft[1][1]} {...stroke} />}
        <polygon points={a.head.map(p => p.join(",")).join(" ")} fill={colour} />
      </g>;
    }
    case "rect": {
      const r = rectFrom(g.from, g.now);
      return <path className="mark-drawing" d={g.kind === "cloud" ? cloudPath(r, width) : rectPath(r)} {...stroke} />;
    }
    // The region being snipped: a quiet outline, never a mark.
    case "snip": return <path className="snip-region" d={rectPath(rectFrom(g.from, g.now))} />;
    case "line": {
      const d = polylinePath(g.hover ? [...g.points, g.hover] : g.points);
      if (!g.polygon) return <path className="mark-drawing" d={d} {...stroke} />;
      // A polygon shows the edge that would close it, faintly, and a ring on
      // its first corner to click.
      const first = g.points[0], last = g.hover ?? g.points[g.points.length - 1];
      return <g className="mark-drawing">
        <path d={d} {...stroke} />
        {g.points.length >= 2 && <line className="mark-closing" x1={last[0]} y1={last[1]} x2={first[0]} y2={first[1]} stroke={colour} strokeWidth={width} strokeDasharray={`${2 * width} ${2 * width}`} />}
        {g.points.length >= 3 && <circle className="mark-polygon-start" data-polygon-start="" cx={first[0]} cy={first[1]} r={handle / 2} />}
      </g>;
    }
    default: return null;
  }
}

/** A selected mark: a quiet outline and, on one that can change, its handles. */
function Selection({ mark, handle }: { mark: Mark; handle: number }) {
  // A comment's outline is its block; its tip has a handle of its own.
  const c = mark.shape as CommentShape;
  const [x, y, w, h] = mark.kind === "comment" && c.at ? blockRect(c) : bounds(mark.kind, mark.shape as Shape, measureText);
  const pad = handle * 0.6;
  const locked = isSent(mark);
  const box = (p: Pt, name: string) => <rect key={name} data-handle={name} className="mark-handle" data-corner={name} x={p[0] - handle / 2} y={p[1] - handle / 2} width={handle} height={handle} />;
  const handles: React.ReactNode[] = [];
  if (!locked && (mark.kind === "box" || mark.kind === "cloud")) {
    const c = corners((mark.shape as RectShape).rect);
    for (const k of ["nw", "ne", "se", "sw"] as Corner[]) handles.push(box(c[k], k));
  }
  if (!locked && mark.kind === "comment" && (mark.shape as CommentShape).tip) {
    const t = (mark.shape as CommentShape).tip!;
    handles.push(<circle key="tip" data-handle="tip" className="mark-handle" cx={t[0]} cy={t[1]} r={handle / 2} />);
  }
  return <g data-mark-key={mark.key} className="mark-selection" data-locked={locked || undefined}>
    <rect className="mark-outline" x={x - pad} y={y - pad} width={w + 2 * pad} height={h + 2 * pad} />
    {handles}
  </g>;
}

/** A mark whose save failed: it stays on the page with a way to try again. */
function NotSaved({ mark, pxPerPt, onRetry }: { mark: Mark; pxPerPt: number; onRetry: () => void }) {
  const [x, y] = bounds(mark.kind, mark.shape as Shape, measureText);
  const px = 1 / pxPerPt;
  return <foreignObject x={x} y={y - 26 * px} width={160 * px} height={24 * px} className="mark-failed">
    <button type="button" className="mark-retry" style={{ fontSize: `${12 * px}px` }} onPointerDown={e => e.stopPropagation()} onClick={onRetry}>
      {mark.failedDelete ? "Not removed" : "Not saved"} · Retry
    </button>
  </foreignObject>;
}

/** The words being typed, set where they will sit: the block grows as they
 * are typed and breaks its lines exactly as it will save them. */
function DraftEditor({ draft, number, ctl }: { draft: Draft; number: number | null; ctl: Marking }) {
  const area = useRef<HTMLTextAreaElement>(null);
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const lines = draftLines(draft);
  const block = commentBlock([0, 0], lines, draft.size, measureText);
  const at = draftAt(draft, block.w, block.h);
  const shape: CommentShape = { tip: draft.tip, at, lines: lines.length ? lines : [""], size: draft.size, width: draft.width, page_w: draft.page_w, page_h: draft.page_h };
  const placed = commentBlock(at, shape.lines, draft.size, measureText);
  const colour = COLOURS[draft.colour];
  // The browser sets a textarea's baseline from the type's own ascent; the
  // drawn comment's baseline is one text size below the line's top.
  const { ascent, descent } = fontMetrics();
  const lift = draft.size - ((placed.line - (ascent + descent) * draft.size) / 2 + ascent * draft.size);

  useEffect(() => {
    const el = area.current;
    if (!el) return;
    el.focus({ preventScroll: true });
    el.setSelectionRange(el.value.length, el.value.length);
    // A press anywhere else saves the words. A press on the page itself does
    // only that, so it never starts a new mark too.
    const away = (e: PointerEvent) => {
      const t = e.target as Element | null;
      if (!t || el.contains(t) || t.closest(".comment-tools")) return;
      if (t.closest(".marks-layer")) { e.preventDefault(); e.stopPropagation(); }
      ctl.commitDraft(draftRef.current);
    };
    // PDF.js redraws a page by taking its layers out and putting them back,
    // which can drop the focus; the typing carries on where it was.
    const layer = el.closest(".document-pdf-layer");
    const back = () => { if (document.activeElement !== el) el.focus({ preventScroll: true }); };
    document.addEventListener("pointerdown", away, true);
    layer?.addEventListener("sitewise:layer-attached", back);
    return () => { document.removeEventListener("pointerdown", away, true); layer?.removeEventListener("sitewise:layer-attached", back); };
  }, []);

  return <g className="mark-draft" data-mark-draft="">
    <CommentBlock shape={shape} colour={colour} number={number} hideText />
    <foreignObject x={placed.textX} y={at[1] + placed.pad + lift} width={Math.max(placed.textW, draft.size) + draft.size} height={placed.h - 2 * placed.pad}>
      <textarea
        ref={area}
        className="mark-input field-plain"
        aria-label={draft.key ? `Comment ${number ?? ""} words` : "Comment"}
        value={draft.text}
        rows={1}
        spellCheck
        wrap="soft"
        onChange={e => ctl.setDraft({ ...draftRef.current, text: e.target.value })}
        onKeyDown={e => {
          if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); ctl.commitDraft(draftRef.current); }
          else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); ctl.setDraft(null); }
        }}
        onBlur={() => requestAnimationFrame(() => {
          const el = area.current;
          // Only a press that saved the words closes the box; anything else gives the focus back.
          if (el && el.isConnected && ctl.draft && !document.activeElement?.matches("input, textarea, select, [contenteditable='true']")) el.focus({ preventScroll: true });
        })}
        style={{ width: `${Math.min(block.textW + 0.6 * draft.size, draft.wrap * draft.size + 0.01)}px`, height: `${lines.length * block.line}px`, fontSize: `${draft.size}px`, lineHeight: `${block.line}px`, color: colour, fontFamily: MARK_FONT }}
      />
    </foreignObject>
  </g>;
}

/** The lines a draft's words break into as they are typed: a line the PM
 * has just begun stays, even while it is empty. */
export function draftLines(draft: Draft): string[] {
  return wrapLines(draft.text, draft.size, measureText, draft.wrap * draft.size, false);
}

/** Where a draft's block sits, kept on its page. */
export function draftAt(draft: Draft, w: number, h: number): Pt {
  const at: Pt = [draft.anchor[0] - draft.align[0] * w, draft.anchor[1] - draft.align[1] * h];
  return roundPt([Math.min(Math.max(at[0], 0), Math.max(0, draft.page_w - w)), Math.min(Math.max(at[1], 0), Math.max(0, draft.page_h - h))]);
}
