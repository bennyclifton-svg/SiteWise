import { describe, expect, it } from "vitest";
import { onSnip, planSnip, sharpenSnip, SNIP_MAX_PX, SNIP_SHARP_PX, snipTransform, type Rect } from "./geometry";
import { filledTo } from "../SendDialog";

// Snip (plan section 11): the region of the page canvas a snip copies, the
// image's size, and where a mark's points land on it, so the snip matches
// the screen.

const A1 = { page_w: 2384, page_h: 1684 };

describe("a snip's plan", () => {
  it("takes the region at the page canvas's own resolution", () => {
    // An A1 sheet drawn at 1.5 canvas pixels a point.
    const canvas = { width: 3576, height: 2526 };
    const plan = planSnip([100, 200, 400, 300], A1, canvas)!;
    expect(plan.source).toEqual([150, 300, 600, 450]);
    expect([plan.width, plan.height]).toEqual([600, 450]);
    expect(plan.scaleX).toBeCloseTo(1.5, 6);
    expect(plan.scaleY).toBeCloseTo(1.5, 6);
    // The region's corners land on the image's corners.
    expect(onSnip(plan, [100, 200])).toEqual([0, 0]);
    const far = onSnip(plan, [500, 500]);
    expect(far[0]).toBeCloseTo(600, 6);
    expect(far[1]).toBeCloseTo(450, 6);
  });

  it("holds the long side to about 4,000 px and keeps the region's shape", () => {
    const canvas = { width: 9536, height: 6736 }; // 4 px a point
    const plan = planSnip([0, 0, 2384, 842], A1, canvas)!;
    expect(plan.source).toEqual([0, 0, 9536, 3368]);
    expect(plan.width).toBe(SNIP_MAX_PX);
    expect(plan.height).toBe(Math.round(3368 * (SNIP_MAX_PX / 9536)));
    // A mark at the page's middle lands at the image's middle across.
    const mid = onSnip(plan, [1192, 421]);
    expect(mid[0]).toBeCloseTo(SNIP_MAX_PX / 2, 6);
    expect(mid[1]).toBeCloseTo(plan.height / 2, 0);
  });

  it("takes whole pixels that hold a region between pixels", () => {
    const plan = planSnip([10.2, 20.7, 30.1, 40.2], { page_w: 100, page_h: 100 }, { width: 100, height: 100 })!;
    expect(plan.source).toEqual([10, 20, 31, 41]);
    // A point maps through the pixel the source starts at.
    expect(onSnip(plan, [10, 20])).toEqual([0, 0]);
  });

  it("keeps a region dragged past the page's edge on the page", () => {
    const region: Rect = [-50, 1600, 300, 400];
    const plan = planSnip(region, A1, { width: 2384, height: 1684 })!;
    expect(plan.source).toEqual([0, 1600, 250, 84]);
  });

  it("is nothing for a region with no whole pixel, or a page not drawn", () => {
    expect(planSnip([10, 10, 0, 50], A1, { width: 2384, height: 1684 })).toBeNull();
    expect(planSnip([3000, 10, 50, 50], A1, { width: 2384, height: 1684 })).toBeNull();
    expect(planSnip([10, 10, 50, 50], A1, { width: 0, height: 0 })).toBeNull();
  });
});

describe("a snip drawn afresh when the screen's pixels are too few", () => {
  // An A1 sheet fit to the page: about 0.2 canvas pixels a point.
  const canvas = { width: 477, height: 337 };

  it("enlarges a small region to about 1,600 px, same region, same shape", () => {
    const plan = planSnip([400, 300, 800, 500], A1, canvas)!;
    const sharp = sharpenSnip(plan);
    expect(Math.max(sharp.width, sharp.height)).toBe(SNIP_SHARP_PX);
    expect(sharp.width / sharp.height).toBeCloseTo(plan.width / plan.height, 2);
    expect(sharp.origin).toEqual(plan.origin);
    expect(sharp.source).toEqual(plan.source);
    // The region's far corner lands on the same fraction of the image.
    const far: [number, number] = [plan.origin[0] + plan.width / plan.scaleX, plan.origin[1] + plan.height / plan.scaleY];
    const [x, y] = onSnip(sharp, far);
    expect(x / sharp.width).toBeCloseTo(1, 2);
    expect(y / sharp.height).toBeCloseTo(1, 2);
    // The transform for PDF.js and the marks is the same mapping.
    const [a, , , d, e, f] = snipTransform(sharp);
    expect(a * far[0] + e).toBeCloseTo(x, 6);
    expect(d * far[1] + f).toBeCloseTo(y, 6);
  });

  it("leaves a plan that is already large enough as it is", () => {
    const plan = planSnip([0, 0, 2384, 1684], A1, { width: 4768, height: 3368 })!;
    expect(sharpenSnip(plan)).toBe(plan);
  });

  it("never passes the cap", () => {
    const plan = planSnip([400, 300, 800, 500], A1, canvas)!;
    const sharp = sharpenSnip(plan, 9000);
    expect(Math.max(sharp.width, sharp.height)).toBe(SNIP_MAX_PX);
  });
});

describe("Send's To after a fill while it is open", () => {
  it("keeps what the PM typed against SiteWise's suggestion", () => {
    expect(filledTo("pm-typed@consult.test", { to: "origin@firm.test", to_suggested: "yes" })).toBe("pm-typed@consult.test");
  });
  it("takes the suggestion while To is empty", () => {
    expect(filledTo("  ", { to: "origin@firm.test", to_suggested: "yes" })).toBe("origin@firm.test");
  });
  it("takes a To the PM gave chat, over what was there", () => {
    expect(filledTo("pm-typed@consult.test", { to: "named@firm.test" })).toBe("named@firm.test");
  });
  it("leaves To alone when the fill names none", () => {
    expect(filledTo("pm-typed@consult.test", { note: "Words" })).toBe("pm-typed@consult.test");
  });
});
