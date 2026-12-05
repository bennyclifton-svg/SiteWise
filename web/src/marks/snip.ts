// Snip (docs/plans/2026-12-05-document-comments.md, section 11): a region of
// a page, drawn afresh by PDF.js when the screen's pixels would be too few
// (else as the screen draws it), with its marks, made into a PNG with canvas
// calls (no data: or blob: URL, which the CSP refuses for anything but
// images), copied to the clipboard, and on the PM's click added to the
// project report. A snip saves no mark. Nothing here calls Jev or the model.

import { ApiError } from "../api";
import { reportApi, type ReportDraft } from "../reportApi";
import {
  COLOURS, cloudPath, commentArrow, commentBlock, commentWidth, polylinePath,
  snipTransform, type CommentShape, type PathShape, type RectShape, type SnipPlan,
} from "./geometry";
import { measureText, type Mark } from "./record";

/** The page's drawn canvas, as PDF.js left it in the viewer. */
export function pageCanvas(root: ParentNode, page: number): HTMLCanvasElement | null {
  return root.querySelector<HTMLCanvasElement>(`.page[data-page-number="${page}"] .canvasWrapper canvas`);
}

/** The marks' type, as the screen sets it (record.ts measures with the same). */
function family(): string {
  return getComputedStyle(document.documentElement).getPropertyValue("--sans").trim() || "sans-serif";
}

/** The image: the page canvas's region, then the page's marks over it, by
 * the rules MarkLayer draws them on screen. */
export function composeSnip(canvas: HTMLCanvasElement, plan: SnipPlan, marks: Mark[]): HTMLCanvasElement {
  const out = document.createElement("canvas");
  out.width = plan.width;
  out.height = plan.height;
  const ctx = out.getContext("2d");
  if (!ctx) throw new Error("no canvas");
  ctx.fillStyle = "#FFFFFF";
  ctx.fillRect(0, 0, plan.width, plan.height);
  ctx.imageSmoothingQuality = "high";
  const [sx, sy, sw, sh] = plan.source;
  ctx.drawImage(canvas, sx, sy, sw, sh, 0, 0, plan.width, plan.height);
  drawMarks(out, plan, marks);
  return out;
}

/** Draws a region of a page, in page points under `transform`, onto `out`
 * (PdfView's drawRegion). */
export type RegionDrawer = (page: number, out: HTMLCanvasElement, transform: number[]) => Promise<void>;

/** How long a fresh drawing may take before the screen's pixels are used. */
const SHARP_WAIT_MS = 5000;

/**
 * The image drawn afresh from the PDF at the plan's scale, then the marks
 * over it, so a snip is sharp at any zoom. Falls back to `fallback` (the
 * screen's pixels, made at the press) if the drawing fails or is slow.
 */
export async function sharpSnip(draw: RegionDrawer, page: number, plan: SnipPlan, marks: Mark[], fallback: HTMLCanvasElement): Promise<HTMLCanvasElement> {
  const out = document.createElement("canvas");
  out.width = plan.width;
  out.height = plan.height;
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    const slow = new Promise<never>((_, reject) => { timer = setTimeout(() => reject(new Error("slow")), SHARP_WAIT_MS); });
    await Promise.race([draw(page, out, snipTransform(plan)), slow]);
    drawMarks(out, plan, marks);
    return out;
  } catch {
    return fallback;
  } finally {
    clearTimeout(timer);
  }
}

/** The page's marks over an image of the plan's region. */
function drawMarks(out: HTMLCanvasElement, plan: SnipPlan, marks: Mark[]) {
  const ctx = out.getContext("2d");
  if (!ctx) throw new Error("no canvas");
  // From here on the units are page points, as the marks are kept.
  ctx.setTransform(...snipTransform(plan));
  const type = family();
  for (const m of marks) drawMark(ctx, m, type);
}

function drawMark(ctx: CanvasRenderingContext2D, m: Mark, type: string) {
  const colour = COLOURS[m.colour];
  ctx.lineJoin = "round";
  ctx.lineCap = "round";
  if (m.kind === "comment") {
    const c = m.shape as CommentShape;
    if (c.at) drawComment(ctx, c, colour, m.number, type);
    return;
  }
  const s = m.shape as RectShape | PathShape;
  const d = m.kind === "box" ? rectPath((s as RectShape).rect)
    : m.kind === "cloud" ? cloudPath((s as RectShape).rect, s.width)
    : polylinePath((s as PathShape).points);
  ctx.strokeStyle = colour;
  ctx.lineWidth = s.width;
  ctx.stroke(new Path2D(d));
}

const rectPath = ([x, y, w, h]: number[]) => `M${x} ${y}h${w}v${h}h${-w}z`;

function drawComment(ctx: CanvasRenderingContext2D, c: CommentShape, colour: string, number: number | null, type: string) {
  const width = commentWidth(c);
  const b = commentBlock(c.at, c.lines, c.size, measureText);
  const a = commentArrow(b, c.tip, width);
  if (a) {
    ctx.strokeStyle = colour;
    ctx.fillStyle = colour;
    if (a.shaft) {
      ctx.lineWidth = width;
      ctx.beginPath();
      ctx.moveTo(a.shaft[0][0], a.shaft[0][1]);
      ctx.lineTo(a.shaft[1][0], a.shaft[1][1]);
      ctx.stroke();
    }
    ctx.lineWidth = width / 4;
    ctx.beginPath();
    ctx.moveTo(a.head[0][0], a.head[0][1]);
    ctx.lineTo(a.head[1][0], a.head[1][1]);
    ctx.lineTo(a.head[2][0], a.head[2][1]);
    ctx.closePath();
    ctx.fill();
    ctx.stroke();
  }
  ctx.fillStyle = "#FFFFFF";
  ctx.fillRect(b.x, b.y, b.w, b.h);
  ctx.strokeStyle = colour;
  ctx.lineWidth = width / 2;
  ctx.lineJoin = "miter";
  ctx.strokeRect(b.x, b.y, b.w, b.h);
  ctx.fillStyle = colour;
  ctx.fillRect(b.square[0], b.square[1], b.line, b.line);
  ctx.textBaseline = "alphabetic";
  if (number !== null) {
    ctx.fillStyle = "#FFFFFF";
    ctx.textAlign = "center";
    ctx.font = `400 ${numberSize(number, c.size, b.line)}px ${type}`;
    ctx.fillText(String(number), b.square[0] + b.line / 2, b.baselines[0]);
  }
  ctx.fillStyle = colour;
  ctx.textAlign = "left";
  ctx.font = `400 ${c.size}px ${type}`;
  c.lines.forEach((line, i) => ctx.fillText(line, b.textX, b.baselines[i]));
}

/** The number is set at the text size, shrunk to at most 0.8 of its square (as MarkLayer). */
export function numberSize(number: number, size: number, line: number): number {
  const w = measureText(String(number), size);
  return w > 0.8 * line ? (size * 0.8 * line) / w : size;
}

export function pngOf(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => canvas.toBlob(b => (b ? resolve(b) : reject(new Error("no image"))), "image/png"));
}

/** Puts the PNG on the clipboard. Called in the press's own handler, with the
 * image still being made, so the browser counts it as the PM's act. False
 * when the browser refuses (not focused, no permission, not supported). */
export async function copyImage(png: Promise<Blob>): Promise<boolean> {
  try {
    if (!navigator.clipboard?.write || typeof ClipboardItem === "undefined") return false;
    await navigator.clipboard.write([new ClipboardItem({ "image/png": png })]);
    return true;
  } catch {
    return false;
  }
}

/**
 * Adds a snip to the project report, through the report's own image upload:
 * the project's report is found or made as opening Report does, the image
 * saved against it, and one row of the PM's own added at the end of 06
 * Design management (document | the image), where the PM finds it and can
 * move, type over or hide it like any row.
 */
export async function addSnipToReport(projectId: string, png: Blob, document: string, caption: string): Promise<void> {
  const list = await reportApi.list(projectId);
  const report = list.find(r => r.kind === "monthly") ?? await reportApi.create(projectId, "", "monthly");
  const draft: ReportDraft = await reportApi.ensure(report.id);
  const file = new File([png], `${caption.replace(/[\\/:*?"<>|]+/g, " ")}.png`, { type: "image/png" });
  const saved = await reportApi.image(report.id, file);
  const row = { table: "design", cells: { "0": document, "1": saved.line } };
  try {
    await reportApi.row(report.id, row, draft.version);
  } catch (e) {
    // The draft moved under it (another tab, an Update): once more on the
    // version as it now stands.
    if (!(e instanceof ApiError && e.status === 409)) throw e;
    const now = await reportApi.read(report.id);
    if (!now.draft) throw e;
    await reportApi.row(report.id, row, now.draft.version);
  }
}
