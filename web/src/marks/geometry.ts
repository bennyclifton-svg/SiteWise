// How a mark is laid out and drawn, in page points (PDF.js's viewport at
// scale 1: origin top left, y down). The copy SiteWise sends
// (internal/markup) draws from the same saved numbers by the same rules, so
// these follow docs/plans/2026-12-05-document-comments.md section 7, "How a
// mark is drawn", exactly. Nothing here touches the DOM.

export type Kind = "comment" | "box" | "cloud" | "line" | "pen";
export type Colour = "red" | "blue";
export type Pt = [number, number];
export type Rect = [number, number, number, number];

export const COLOURS: Record<Colour, string> = { red: "#D32F2F", blue: "#1565C0" };

export interface PageSize { page_w: number; page_h: number }
export interface CommentShape extends PageSize {
  tip: Pt | null; at: Pt; lines: string[]; size: number; width: number;
  /** The width its words break at, in text sizes; absent is WRAP_EMS. */
  wrap?: number;
  /** Its text size against the zoom's own (textSize); absent is 1. */
  scale?: number;
}
export interface RectShape extends PageSize { rect: Rect; width: number }
export interface PathShape extends PageSize { points: Pt[]; width: number }
export type Shape = CommentShape | RectShape | PathShape;

/** The width of a text in points at the given size. */
export type Measure = (text: string, size: number) => number;

const clamp = (v: number, lo: number, hi: number) => Math.min(Math.max(v, lo), Math.max(lo, hi));

/** About 2 px of line on screen at the zoom the mark is made, in points,
 * held within [0.75, page_w / 300]. */
export function strokeWidth(pxPerPt: number, pageW: number): number {
  return round2(clamp(2 / pxPerPt, 0.75, pageW / 300));
}

/** About 13 px of words on screen at the zoom the mark is made, in points,
 * held within [8, page_w / 40]. */
export function textSize(pxPerPt: number, pageW: number): number {
  return round2(clamp(13 / pxPerPt, 8, pageW / 40));
}

/** Points are saved to a hundredth: finer than any pen, and a shape stays small. */
export const round2 = (v: number) => Math.round(v * 100) / 100;
export const roundPt = (p: Pt): Pt => [round2(p[0]), round2(p[1])];

// ---------- A comment's block ----------

/** A comment's lines break at this many text sizes, unless the PM breaks them first. */
export const WRAP_EMS = 22;

/** The three widths the PM picks from, in text sizes: a slender note down
 * the margin, today's block, and a wide one. No free resizing. */
export const WRAPS = { narrow: 12, normal: WRAP_EMS, wide: 34 } as const;
export type WrapStep = keyof typeof WRAPS;
/** The three text sizes, against the zoom's own (textSize). */
export const TEXT_SCALES = { small: 0.7, normal: 1, large: 1.4 } as const;
export type TextStep = keyof typeof TEXT_SCALES;
/** No comment's words are set smaller than this, in points. */
export const TEXT_MIN = 4;

export const wrapOf = (c: { wrap?: number }) => (c.wrap && c.wrap > 0 ? c.wrap : WRAP_EMS);
export const scaleOf = (c: { scale?: number }) => (c.scale && c.scale > 0 ? c.scale : 1);

/** The step nearest a saved value, so a comment shows which it was given. */
export function wrapStep(ems: number): WrapStep {
  return nearest(WRAPS, ems);
}
export function textStep(scale: number): TextStep {
  return nearest(TEXT_SCALES, scale);
}
function nearest<K extends string>(steps: Record<K, number>, v: number): K {
  return (Object.keys(steps) as K[]).reduce((a, b) => (Math.abs(steps[b] - v) < Math.abs(steps[a] - v) ? b : a));
}

/** A text size at a scale: the zoom's own size times it, never below TEXT_MIN. */
export const scaledSize = (base: number, scale: number) => round2(Math.max(TEXT_MIN, base * scale));

/** A placed comment set at another width or text size: its words broken
 * again, its top left kept, the block moved only as far as it must to stay
 * on the page. The line width stays. */
export function restyleComment(c: CommentShape, body: string, change: { wrap?: number; scale?: number }, measure: Measure): CommentShape {
  const wrap = change.wrap ?? wrapOf(c), scale = change.scale ?? scaleOf(c);
  const size = scaledSize(c.size / scaleOf(c), scale);
  const lines = wrapLines(body, size, measure, wrap * size);
  const b = commentBlock(c.at, lines, size, measure);
  return { ...c, size, lines, wrap, scale, at: roundPt(keepOnPage(c.at, b.w, b.h, c)) };
}

export interface BlockLayout {
  x: number; y: number; w: number; h: number;
  /** One line height: the number's square and each line of words. */
  line: number;
  pad: number;
  /** The number's square, top left. */
  square: Pt;
  /** Where the words start. */
  textX: number;
  /** Each line's baseline. */
  baselines: number[];
  /** The widest line's measure. */
  textW: number;
}

/** The block a comment's lines make at `at`: padding 0.35 size, a square of
 * one line height for the number, 0.35 size, then the lines at 1.3 size. */
export function commentBlock(at: Pt, lines: string[], size: number, measure: Measure): BlockLayout {
  const line = 1.3 * size, pad = 0.35 * size;
  const rows = Math.max(1, lines.length);
  const textW = Math.max(0, ...lines.map(l => measure(l, size)));
  const textX = at[0] + pad + line + 0.35 * size;
  const w = textX - at[0] + textW + pad;
  const h = 2 * pad + rows * line;
  // Each line's baseline is its top plus one text size (as the copy sets it).
  const baselines = Array.from({ length: rows }, (_, i) => at[1] + pad + i * line + size);
  return { x: at[0], y: at[1], w, h, line, pad, square: [at[0] + pad, at[1] + pad], textX, baselines, textW };
}

/** The words as the screen breaks them: the PM's own breaks, then greedy
 * wrapping at `maxWidth` points. A word wider than a line is broken. */
export function wrapLines(text: string, size: number, measure: Measure, maxWidth = WRAP_EMS * size, trim = true): string[] {
  const out: string[] = [];
  for (const para of text.replace(/\r\n?/g, "\n").split("\n")) {
    const words = para.split(/ +/).filter(Boolean);
    if (!words.length) { out.push(""); continue; }
    let current = "";
    for (const word of words) {
      const tried = current ? `${current} ${word}` : word;
      if (measure(tried, size) <= maxWidth) { current = tried; continue; }
      if (current) out.push(current);
      current = word;
      // A word longer than the line is broken where it reaches the edge.
      while (measure(current, size) > maxWidth && current.length > 1) {
        let n = current.length - 1;
        while (n > 1 && measure(current.slice(0, n), size) > maxWidth) n--;
        out.push(current.slice(0, n));
        current = current.slice(n);
      }
    }
    out.push(current);
  }
  // Blank lines at either end carry nothing once the words are saved.
  while (trim && out.length > 1 && out[out.length - 1] === "") out.pop();
  while (trim && out.length > 1 && out[0] === "") out.shift();
  return out;
}

/** Keeps a block of w by h on the page: a block dropped at the edge moves in. */
export function keepOnPage(at: Pt, w: number, h: number, page: PageSize): Pt {
  return [clamp(at[0], 0, page.page_w - w), clamp(at[1], 0, page.page_h - h)];
}

// ---------- The arrow ----------

/** The point on a rectangle's border nearest p; p itself when it is inside. */
export function nearestOnRect(r: Rect, p: Pt): Pt {
  const [x, y, w, h] = r;
  const cx = clamp(p[0], x, x + w), cy = clamp(p[1], y, y + h);
  if (cx !== p[0] || cy !== p[1]) return [cx, cy];
  // Inside: no arrow is drawn, so p stands.
  return p;
}

export interface Arrow {
  /** The shaft, from the block's border to the head's base; null when the head fills it. */
  shaft: [Pt, Pt] | null;
  /** The filled head: its point at the tip, then its two base corners. */
  head: [Pt, Pt, Pt];
}

/** A straight line of `width` from `from` to `tip`, ending in a filled head
 * 5 width long with a half angle of 25 degrees. Null when there is no length. */
export function arrow(from: Pt, tip: Pt, width: number): Arrow | null {
  const dx = tip[0] - from[0], dy = tip[1] - from[1];
  const len = Math.hypot(dx, dy);
  if (len < 1e-6) return null;
  const ux = dx / len, uy = dy / len;
  const headLen = 5 * width, half = headLen * Math.tan((25 * Math.PI) / 180);
  const base: Pt = [tip[0] - ux * headLen, tip[1] - uy * headLen];
  const head: [Pt, Pt, Pt] = [tip, [base[0] - uy * half, base[1] + ux * half], [base[0] + uy * half, base[1] - ux * half]];
  return { shaft: len > headLen ? [from, base] : null, head };
}

/** The comment's arrow from its block, or null for words alone or a tip
 * inside the block. */
export function commentArrow(block: BlockLayout, tip: Pt | null, width: number): Arrow | null {
  if (!tip) return null;
  const from = nearestOnRect([block.x, block.y, block.w, block.h], tip);
  if (from === tip) return null;
  return arrow(from, tip, width);
}

// ---------- Box, cloud, line, polygon, pen ----------

/** A rectangle from two corners, in either order. */
export function rectFrom(a: Pt, b: Pt): Rect {
  return [Math.min(a[0], b[0]), Math.min(a[1], b[1]), Math.abs(b[0] - a[0]), Math.abs(b[1] - a[1])];
}

/** How many scallops a side of length L takes: max(2, round(L / (6 width))). */
export function scallops(length: number, width: number): number {
  return Math.max(2, Math.round(length / (6 * width)));
}

/** A cloud's outline: each side cut into equal chords, each a semicircle
 * bulging outward. Walked clockwise on screen from the top left, so every
 * arc turns clockwise (sweep 1) and bulges out. */
export function cloudPath(r: Rect, width: number): string {
  const [x, y, w, h] = r;
  const corners: Pt[] = [[x, y], [x + w, y], [x + w, y + h], [x, y + h]];
  let d = `M${f(x)} ${f(y)}`;
  for (let s = 0; s < 4; s++) {
    const a = corners[s], b = corners[(s + 1) % 4];
    const L = Math.hypot(b[0] - a[0], b[1] - a[1]);
    if (L === 0) continue;
    const n = scallops(L, width), radius = L / n / 2;
    for (let i = 1; i <= n; i++) {
      const p: Pt = [a[0] + ((b[0] - a[0]) * i) / n, a[1] + ((b[1] - a[1]) * i) / n];
      d += `A${f(radius)} ${f(radius)} 0 0 1 ${f(p[0])} ${f(p[1])}`;
    }
  }
  return `${d}Z`;
}

/** A polyline through the points, no smoothing. One that ends where it
 * began (a polygon) is closed, so its first corner joins as the others do;
 * the copy closes it the same way (internal/markup draw.go). */
export function polylinePath(points: Pt[]): string {
  const shut = closed(points);
  const open = shut ? points.slice(0, -1) : points;
  return open.map((p, i) => `${i ? "L" : "M"}${f(p[0])} ${f(p[1])}`).join("") + (shut ? "Z" : "");
}

/** Whether a line ends exactly where it began, with a corner between: a polygon. */
export function closed(points: Pt[]): boolean {
  if (points.length < 3) return false;
  const a = points[0], z = points[points.length - 1];
  return a[0] === z[0] && a[1] === z[1];
}

/** A polygon's points as saved: the corners, then the first again. Corners
 * on top of the one before are dropped, and so is a last corner on top of
 * the first. Null when fewer than three corners are left. */
export function closePolygon(corners: Pt[], near: (a: Pt, b: Pt) => boolean): Pt[] | null {
  const kept = corners.filter((p, i) => i === 0 || !near(p, corners[i - 1]));
  while (kept.length > 1 && near(kept[kept.length - 1], kept[0])) kept.pop();
  if (kept.length < 3) return null;
  const out = kept.map(roundPt);
  return [...out, out[0]];
}

const f = (v: number) => String(Math.round(v * 100) / 100);

/** With Shift held, a line's next point keeps to the nearest 45 degrees. */
export function snap45(from: Pt, to: Pt): Pt {
  const dx = to[0] - from[0], dy = to[1] - from[1];
  const len = Math.hypot(dx, dy);
  const angle = Math.round(Math.atan2(dy, dx) / (Math.PI / 4)) * (Math.PI / 4);
  return [from[0] + Math.cos(angle) * len, from[1] + Math.sin(angle) * len];
}

/** A comment's line when its shape saved none, as the copy takes it:
 * size * 2 / 13 held within [0.75, page_w / 300]. */
export function commentWidth(c: { size: number; width?: number; page_w: number }): number {
  return c.width && c.width > 0 ? c.width : clamp((c.size * 2) / 13, 0.75, c.page_w / 300);
}

/** Ramer-Douglas-Peucker: drops points that lie within `epsilon` of the
 * line their neighbours make. The ends always stay. */
export function simplify(points: Pt[], epsilon: number): Pt[] {
  if (points.length < 3) return points.slice();
  const keep = new Uint8Array(points.length);
  keep[0] = keep[points.length - 1] = 1;
  const stack: [number, number][] = [[0, points.length - 1]];
  while (stack.length) {
    const [a, b] = stack.pop()!;
    let far = -1, worst = epsilon;
    for (let i = a + 1; i < b; i++) {
      const d = distanceToSegment(points[i], points[a], points[b]);
      if (d > worst) { worst = d; far = i; }
    }
    if (far >= 0) { keep[far] = 1; stack.push([a, far], [far, b]); }
  }
  return points.filter((_, i) => keep[i]);
}

/** A pen stroke made small enough to save: simplified at `epsilon`, and
 * coarser until it has at most `max` points. */
export function simplifyStroke(points: Pt[], epsilon: number, max = 2000): Pt[] {
  let eps = epsilon, out = simplify(points, eps);
  while (out.length > max) { eps *= 2; out = simplify(out, eps); }
  return out;
}

export function distanceToSegment(p: Pt, a: Pt, b: Pt): number {
  const dx = b[0] - a[0], dy = b[1] - a[1];
  const len2 = dx * dx + dy * dy;
  if (len2 === 0) return Math.hypot(p[0] - a[0], p[1] - a[1]);
  const t = clamp(((p[0] - a[0]) * dx + (p[1] - a[1]) * dy) / len2, 0, 1);
  return Math.hypot(p[0] - (a[0] + t * dx), p[1] - (a[1] + t * dy));
}

// ---------- Moving and resizing ----------

/** A shape moved by dx, dy. A comment's block moves and its tip stays on
 * its spot, unless `all` moves the tip too. */
export function moveShape<S extends Shape>(kind: Kind, shape: S, dx: number, dy: number, all = false): S {
  if (kind === "comment") {
    const c = shape as unknown as CommentShape;
    return { ...c, at: roundPt([c.at[0] + dx, c.at[1] + dy]), tip: c.tip && all ? roundPt([c.tip[0] + dx, c.tip[1] + dy]) : c.tip } as unknown as S;
  }
  if (kind === "box" || kind === "cloud") {
    const r = (shape as unknown as RectShape).rect;
    return { ...shape, rect: [round2(r[0] + dx), round2(r[1] + dy), r[2], r[3]] };
  }
  const p = shape as unknown as PathShape;
  return { ...shape, points: p.points.map(q => roundPt([q[0] + dx, q[1] + dy])) };
}

/** A rectangle's corners, as its handles: nw, ne, se, sw. */
export type Corner = "nw" | "ne" | "se" | "sw";
export function corners(r: Rect): Record<Corner, Pt> {
  const [x, y, w, h] = r;
  return { nw: [x, y], ne: [x + w, y], se: [x + w, y + h], sw: [x, y + h] };
}

/** The rectangle with one corner dragged to p; the opposite corner stays. */
export function resizeRect(r: Rect, corner: Corner, p: Pt): Rect {
  const c = corners(r);
  const opposite = { nw: c.se, ne: c.sw, se: c.nw, sw: c.ne }[corner];
  return rectFrom(opposite, p).map(round2) as Rect;
}

/** A shape's bounds, for selection. */
export function bounds(kind: Kind, shape: Shape, measure: Measure): Rect {
  if (kind === "comment") {
    const c = shape as CommentShape;
    const b = commentBlock(c.at, c.lines, c.size, measure);
    const xs = [b.x, b.x + b.w], ys = [b.y, b.y + b.h];
    if (c.tip) { xs.push(c.tip[0]); ys.push(c.tip[1]); }
    return [Math.min(...xs), Math.min(...ys), Math.max(...xs) - Math.min(...xs), Math.max(...ys) - Math.min(...ys)];
  }
  if (kind === "box" || kind === "cloud") return (shape as RectShape).rect;
  const pts = (shape as PathShape).points;
  const xs = pts.map(p => p[0]), ys = pts.map(p => p[1]);
  return [Math.min(...xs), Math.min(...ys), Math.max(...xs) - Math.min(...xs), Math.max(...ys) - Math.min(...ys)];
}

/** Whether a shape still lies on its page within the server's 10 percent margin. */
export function withinPage(points: Pt[], page: PageSize): boolean {
  return points.every(p => p[0] >= -0.1 * page.page_w && p[0] <= 1.1 * page.page_w && p[1] >= -0.1 * page.page_h && p[1] <= 1.1 * page.page_h);
}

// ---------- Snip ----------

/** A snip's long side is held to about this many pixels. */
export const SNIP_MAX_PX = 4000;

/** How a snip is made from the page canvas: the region in the canvas's own
 * pixels, the image's size, and how a page point lands on the image, so the
 * marks drawn over it sit where the screen shows them. */
export interface SnipPlan {
  /** The region in the page canvas's pixels: x, y, w, h, whole pixels. */
  source: Rect;
  width: number;
  height: number;
  /** Image pixels per page point, across and down. */
  scaleX: number;
  scaleY: number;
  /** The image's top left, in page points. */
  origin: Pt;
}

/** The snip of `region` (page points) from a page canvas of `canvas`
 * pixels: at the canvas's own resolution, the long side held to `max`.
 * Null when the region holds no whole pixel. */
export function planSnip(region: Rect, page: PageSize, canvas: { width: number; height: number }, max = SNIP_MAX_PX): SnipPlan | null {
  if (page.page_w <= 0 || page.page_h <= 0 || canvas.width < 1 || canvas.height < 1) return null;
  const kx = canvas.width / page.page_w, ky = canvas.height / page.page_h;
  const x0 = clamp(region[0], 0, page.page_w), y0 = clamp(region[1], 0, page.page_h);
  const x1 = clamp(region[0] + region[2], 0, page.page_w), y1 = clamp(region[1] + region[3], 0, page.page_h);
  // Whole pixels that hold the region, kept on the canvas.
  const sx = Math.floor(x0 * kx + 1e-6), sy = Math.floor(y0 * ky + 1e-6);
  const sw = Math.min(canvas.width, Math.ceil(x1 * kx - 1e-6)) - sx, sh = Math.min(canvas.height, Math.ceil(y1 * ky - 1e-6)) - sy;
  if (sw < 1 || sh < 1) return null;
  const fit = Math.min(1, max / Math.max(sw, sh));
  const width = Math.max(1, Math.round(sw * fit)), height = Math.max(1, Math.round(sh * fit));
  return { source: [sx, sy, sw, sh], width, height, scaleX: (width / sw) * kx, scaleY: (height / sh) * ky, origin: [sx / kx, sy / ky] };
}

/** A snip narrower than this on its long side is drawn afresh from the PDF
 * at a scale that gives it this many pixels: a sheet opened to fit its page
 * would otherwise give an image too small to read in a report. */
export const SNIP_SHARP_PX = 1600;

/** The same region, enlarged so its long side is `min` pixels (never past
 * `max`); a plan already that large is returned as it is. The region, its
 * origin and its proportions do not change, only the pixels per point. */
export function sharpenSnip(plan: SnipPlan, min = SNIP_SHARP_PX, max = SNIP_MAX_PX): SnipPlan {
  const long = Math.max(plan.width, plan.height);
  if (long >= min) return plan;
  const f = Math.min(min, max) / long;
  const width = Math.max(1, Math.round(plan.width * f)), height = Math.max(1, Math.round(plan.height * f));
  return { ...plan, width, height, scaleX: plan.scaleX * (width / plan.width), scaleY: plan.scaleY * (height / plan.height) };
}

/** The transform from page points to a snip's image pixels, for a drawing
 * that works in page points (PDF.js's viewport at scale 1, the marks). */
export function snipTransform(plan: SnipPlan): [number, number, number, number, number, number] {
  return [plan.scaleX, 0, 0, plan.scaleY, -plan.origin[0] * plan.scaleX, -plan.origin[1] * plan.scaleY];
}

/** Where a page point lands on a snip's image. */
export function onSnip(plan: SnipPlan, p: Pt): Pt {
  return [(p[0] - plan.origin[0]) * plan.scaleX, (p[1] - plan.origin[1]) * plan.scaleY];
}

/** A point held on the page. */
export function onPage(p: Pt, page: PageSize): Pt {
  return [clamp(p[0], 0, page.page_w), clamp(p[1], 0, page.page_h)];
}
