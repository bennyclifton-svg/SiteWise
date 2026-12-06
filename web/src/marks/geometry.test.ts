import { describe, expect, it } from "vitest";
import {
  TEXT_SCALES, WRAPS, WRAP_EMS, arrow, closePolygon, closed, cloudPath, commentArrow, commentBlock, keepOnPage, moveShape, nearestOnRect,
  polylinePath, resizeRect, restyleComment, scaleOf, scallops, simplify, simplifyStroke, snap45, strokeWidth, textSize, textStep,
  wrapLines, wrapOf, wrapStep, type CommentShape, type Measure, type PathShape, type Pt, type RectShape,
} from "./geometry";

// Every character half a text size wide: easy sums.
const half: Measure = (text, size) => text.length * 0.5 * size;
const A1 = { page_w: 2384, page_h: 1684 };

describe("line and text size from the zoom a mark is made at", () => {
  it("is about 2 px of line and 13 px of words on screen", () => {
    // An A1 sheet fitted to a 1100 px pane: 0.46 px a point.
    const px = 1100 / 2384;
    expect(strokeWidth(px, 2384)).toBeCloseTo(2 / px, 1);
    expect(textSize(px, 2384)).toBeCloseTo(13 / px, 1);
  });
  it("holds within its bounds when zoomed far in or out", () => {
    expect(strokeWidth(10, 595)).toBe(0.75);
    expect(strokeWidth(0.05, 595)).toBeCloseTo(595 / 300, 2);
    expect(textSize(10, 595)).toBe(8);
    expect(textSize(0.05, 595)).toBeCloseTo(595 / 40, 1);
  });
});

describe("a comment's block", () => {
  it("is padded 0.35 size, with a square of one line height, then the lines at 1.3 size", () => {
    const b = commentBlock([100, 200], ["abcd", "ab"], 10, half);
    expect(b.line).toBe(13);
    expect(b.pad).toBe(3.5);
    expect(b.square).toEqual([103.5, 203.5]);
    expect(b.textX).toBeCloseTo(100 + 3.5 + 13 + 3.5);
    expect(b.textW).toBe(20);
    expect(b.w).toBeCloseTo(3.5 + 13 + 3.5 + 20 + 3.5);
    expect(b.h).toBeCloseTo(2 * 3.5 + 2 * 13);
    expect(b.baselines[1] - b.baselines[0]).toBeCloseTo(13);
  });
  it("is kept on its page", () => {
    expect(keepOnPage([2380, -5], 100, 40, A1)).toEqual([2284, 0]);
  });
});

describe("breaking the words into lines", () => {
  it("keeps the PM's own breaks and wraps greedily at the width", () => {
    expect(wrapLines("one two three\nfour", 10, half, 50)).toEqual(["one two", "three", "four"]);
  });
  it("breaks a word longer than a line", () => {
    expect(wrapLines("abcdefghijkl", 10, half, 25)).toEqual(["abcde", "fghij", "kl"]);
  });
  it("drops blank lines at either end once saved, but keeps them while typing", () => {
    expect(wrapLines("\nwords\n\n", 10, half, 100)).toEqual(["words"]);
    expect(wrapLines("words\n", 10, half, 100, false)).toEqual(["words", ""]);
  });
});

// The server refuses a placed comment whose lines are not its words
// (internal/store/document_marks.go sameWords): both, with every space
// removed, must be the same, U+FFFD and characters outside the BMP aside.
// These pin the screen's side, so a real save is never refused.
describe("the lines hold the words the server keeps", () => {
  // What Go reads: JSON.stringify sends a lone surrogate as \udXXX, which Go
  // decodes as U+FFFD.
  const asGoReads = (s: string) => s.replace(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/g, "�");
  // Go's rule: no space of any kind, no U+FFFD, nothing outside the BMP.
  const squeeze = (s: string) => asGoReads(s).replace(/[\uD800-\uDBFF][\uDC00-\uDFFF]/g, "").replace(/[\s\u0085�]/g, "");
  const cases: [string, string][] = [
    ["a long word", "supercalifragilisticexpialidocious and more"],
    ["tabs", "Grid\tC to\t\tgrid D"],
    ["repeated spaces", "Check   the  fall    to the outlet"],
    ["blank lines", "First\n\n\nSecond\n"],
    ["trimmed ends", "   \n  words at the ends  \n\n "],
    ["Windows breaks", "One\r\nTwo\rThree"],
    ["a long word with an emoji in it", "abcdefgh😀ijklmnopqrstu😀vwxyz"],
    ["characters drawings use", "Ø150 at 1:100 – 2° fall, 3 m² × 2 “typ.”"],
    ["no break space", "100 mm"],
  ];
  for (const [name, text] of cases) {
    it(`keeps every word for ${name}`, () => {
      // The saved words are trimmed (DocumentWorkspace commitDraft), the
      // lines broken from them at several widths.
      const words = text.trim();
      for (const width of [15, 25, 50, 500]) {
        const lines = wrapLines(words, 10, half, width);
        expect(squeeze(lines.join(""))).toBe(squeeze(words));
        // And from the untrimmed words, as reword passes them.
        expect(squeeze(wrapLines(text, 10, half, width).join(""))).toBe(squeeze(words));
      }
    });
  }
});

describe("the arrow", () => {
  it("leaves the block from the border point nearest the tip", () => {
    expect(nearestOnRect([0, 0, 100, 50], [150, 20])).toEqual([100, 20]);
    expect(nearestOnRect([0, 0, 100, 50], [-10, -10])).toEqual([0, 0]);
  });
  it("has a head 5 widths long with a half angle of 25 degrees, the shaft ending at its base", () => {
    const a = arrow([0, 0], [100, 0], 2)!;
    expect(a.head[0]).toEqual([100, 0]);
    expect(a.shaft![1][0]).toBeCloseTo(90);
    const half = Math.abs(a.head[1][1]);
    expect(Math.atan2(half, 10) * (180 / Math.PI)).toBeCloseTo(25);
  });
  it("is not drawn when the tip is inside the block or there is none", () => {
    const b = commentBlock([0, 0], ["x"], 10, half);
    expect(commentArrow(b, [5, 5], 1)).toBeNull();
    expect(commentArrow(b, null, 1)).toBeNull();
  });
});

describe("a cloud", () => {
  it("takes max(2, round(L / 6w)) scallops a side", () => {
    expect(scallops(60, 2)).toBe(5);
    expect(scallops(5, 2)).toBe(2);
  });
  it("is a semicircle per chord, turning clockwise so each bulges out", () => {
    const d = cloudPath([0, 0, 60, 24], 2);
    const arcs = d.match(/A[^A Z]+ [^A Z]+ 0 0 1 [^A Z]+ [^A Z]+/g)!;
    // 5 along each 60 side, 2 along each 24 side.
    expect(arcs).toHaveLength(14);
    expect(arcs[0]).toBe("A6 6 0 0 1 12 0");
    expect(d.startsWith("M0 0")).toBe(true);
    expect(d.endsWith("Z")).toBe(true);
  });
});

describe("pen strokes", () => {
  it("drop points that lie on the line their neighbours make", () => {
    const straight: Pt[] = Array.from({ length: 50 }, (_, i) => [i, i * 2]);
    expect(simplify(straight, 0.5)).toEqual([[0, 0], [49, 98]]);
  });
  it("keep a corner", () => {
    expect(simplify([[0, 0], [5, 0], [10, 0], [10, 5], [10, 10]], 0.5)).toEqual([[0, 0], [10, 0], [10, 10]]);
  });
  it("come down to the server's 2,000 points however long the stroke", () => {
    // Ten minutes of scribble at a pen's sampling rate.
    const wiggle: Pt[] = Array.from({ length: 20000 }, (_, i) => [i / 20, Math.sin(i / 7) * 30 + Math.sin(i / 3) * 4]);
    const out = simplifyStroke(wiggle, 0.01, 2000);
    expect(out.length).toBeLessThanOrEqual(2000);
    expect(out[0]).toEqual([0, 0]);
    expect(out[out.length - 1]).toEqual(wiggle[wiggle.length - 1]);
  });
});

describe("moving and resizing", () => {
  const comment: CommentShape = { tip: [10, 10], at: [100, 100], lines: ["x"], size: 10, width: 1, ...A1 };
  it("moves a comment's block and leaves its tip on its spot", () => {
    expect(moveShape("comment", comment, 5, -5)).toMatchObject({ at: [105, 95], tip: [10, 10] });
    expect(moveShape("comment", comment, 5, -5, true)).toMatchObject({ at: [105, 95], tip: [15, 5] });
  });
  it("resizes a box from a corner, the opposite corner staying put, in either direction", () => {
    const box: RectShape = { rect: [10, 10, 100, 50], width: 1, ...A1 };
    expect(resizeRect(box.rect, "se", [150, 80])).toEqual([10, 10, 140, 70]);
    expect(resizeRect(box.rect, "se", [0, 0])).toEqual([0, 0, 10, 10]);
  });
  it("keeps a line to 45 degrees with Shift", () => {
    const p = snap45([0, 0], [10, 1]);
    expect(p[1]).toBeCloseTo(0);
    const q = snap45([0, 0], [10, 9]);
    expect(q[0]).toBeCloseTo(q[1]);
  });
});

describe("a comment's three widths and three text sizes", () => {
  const words = "Check the slab set-down at the wet areas against the hydraulic falls before pour, and confirm the membrane turn-up at every door threshold with the waterproofer";
  const shape = (extra: Partial<CommentShape> = {}): CommentShape =>
    ({ tip: null, at: [100, 100], lines: wrapLines(words, 10, half), size: 10, width: 1.5, ...A1, ...extra });

  it("Normal is today's 22 text sizes; Narrow and Wide sit either side", () => {
    expect(WRAPS.normal).toBe(WRAP_EMS);
    expect(WRAPS.narrow).toBeLessThan(WRAP_EMS);
    expect(WRAPS.wide).toBeGreaterThan(WRAP_EMS);
    expect(TEXT_SCALES.normal).toBe(1);
    expect(TEXT_SCALES.small).toBeLessThan(1);
    expect(TEXT_SCALES.large).toBeGreaterThan(1);
  });
  it("a comment saved before them reads as Normal and Normal", () => {
    expect(wrapOf(shape())).toBe(WRAP_EMS);
    expect(scaleOf(shape())).toBe(1);
    expect(wrapStep(wrapOf(shape()))).toBe("normal");
    expect(textStep(scaleOf(shape()))).toBe("normal");
  });
  it("Narrow breaks the words at 12 text sizes, each line within it, and keeps the words", () => {
    const c = restyleComment(shape(), words, { wrap: WRAPS.narrow }, half);
    expect(c.wrap).toBe(WRAPS.narrow);
    expect(c.size).toBe(10);
    expect(c.lines.length).toBeGreaterThan(shape().lines.length);
    for (const l of c.lines) expect(half(l, c.size)).toBeLessThanOrEqual(WRAPS.narrow * c.size);
    expect(c.lines.join(" ")).toBe(words);
    expect(wrapStep(c.wrap!)).toBe("narrow");
  });
  it("Wide takes fewer, longer lines", () => {
    const c = restyleComment(shape(), words, { wrap: WRAPS.wide }, half);
    expect(c.lines.length).toBeLessThan(shape().lines.length);
    for (const l of c.lines) expect(half(l, c.size)).toBeLessThanOrEqual(WRAPS.wide * c.size);
  });
  it("Small sets the words at 0.7 of the zoom's size, and back to Normal returns it", () => {
    const small = restyleComment(shape(), words, { scale: TEXT_SCALES.small }, half);
    expect(small.size).toBe(7);
    expect(small.scale).toBe(TEXT_SCALES.small);
    expect(textStep(small.scale!)).toBe("small");
    // The width in text sizes stays, so a small note is narrower in points too.
    for (const l of small.lines) expect(half(l, small.size)).toBeLessThanOrEqual(WRAP_EMS * small.size);
    const back = restyleComment(small, words, { scale: TEXT_SCALES.normal }, half);
    expect(back.size).toBe(10);
    expect(back.lines).toEqual(shape().lines);
  });
  it("keeps its top left, unless the block would leave the page, and keeps its tip and line", () => {
    const c = restyleComment(shape({ tip: [50, 50] }), words, { scale: TEXT_SCALES.large }, half);
    expect(c.at).toEqual([100, 100]);
    expect(c.tip).toEqual([50, 50]);
    expect(c.width).toBe(1.5);
    const edge = restyleComment(shape({ at: [2300, 100] }), words, { wrap: WRAPS.wide }, half);
    const b = commentBlock(edge.at, edge.lines, edge.size, half);
    expect(b.x + b.w).toBeLessThanOrEqual(A1.page_w + 1e-9);
  });
});

describe("a polygon", () => {
  const near = (a: Pt, b: Pt) => Math.hypot(a[0] - b[0], a[1] - b[1]) <= 1;
  it("is saved as a line whose last point is its first", () => {
    expect(closePolygon([[0, 0], [100, 0], [100, 50]], near)).toEqual([[0, 0], [100, 0], [100, 50], [0, 0]]);
  });
  it("drops a double-click's second corner and a last corner on the first", () => {
    expect(closePolygon([[0, 0], [100, 0], [100, 50], [100.4, 50.2], [0.5, 0.3]], near)).toEqual([[0, 0], [100, 0], [100, 50], [0, 0]]);
  });
  it("needs three corners", () => {
    expect(closePolygon([[0, 0], [100, 0]], near)).toBeNull();
    expect(closePolygon([[0, 0], [100, 0], [0.2, 0.2]], near)).toBeNull();
  });
  it("is drawn closed, so its first corner joins as the others do; an open line is not", () => {
    expect(polylinePath([[0, 0], [100, 0], [100, 50], [0, 0]])).toBe("M0 0L100 0L100 50Z");
    expect(polylinePath([[0, 0], [100, 0], [100, 50]])).toBe("M0 0L100 0L100 50");
    expect(closed([[0, 0], [0, 0]])).toBe(false);
  });
  it("moves whole, still closed", () => {
    const s: PathShape = { points: [[0, 0], [100, 0], [100, 50], [0, 0]], width: 1, ...A1 };
    expect(closed(moveShape("line", s, 10.005, 3).points)).toBe(true);
  });
});
