import { describe, expect, it } from "vitest";
import { askChat, handOffTo, listenForAsks, needsPlaceholder, takeHandOff, type Ask } from "./chatBrief";
import { readBack } from "./voice";

describe("the hand-off", () => {
  it("is taken once, by the project it names", () => {
    handOffTo("p1", " add a contingency line ", true);
    expect(takeHandOff("p2")).toBeNull();
    expect(takeHandOff("p1")).toEqual({ project: "p1", text: "add a contingency line", spoken: true });
    expect(takeHandOff("p1")).toBeNull();
  });
  it("carries nothing for empty words", () => {
    handOffTo("p1", "  ", false);
    expect(takeHandOff("p1")).toBeNull();
  });
});

describe("the placeholder", () => {
  it("says the count only when there is one", () => {
    expect(needsPlaceholder(0)).toBe("");
    expect(needsPlaceholder(undefined)).toBe("");
    expect(needsPlaceholder(1)).toBe("1 thing needs you. Say brief me.");
    expect(needsPlaceholder(3)).toBe("3 things need you. Say brief me.");
  });
});

describe("the brief read back", () => {
  it("reads Go's own words for the ear, not the lines", () => {
    const heard = { cards: [], answer: { text: "LTR-3 Crane is overdue with you: 5 working days late.\nClaim 4 needs its payment schedule by Friday.", say: "Two things need you. LTR-3 is five working days overdue with you." } };
    expect(readBack(heard).text).toBe("Two things need you. L T R 3 is five working days overdue with you.");
  });
});

describe("askChat", () => {
  it("sends once, to the strip that listens, and settles when the turn ends", async () => {
    const got: Ask[] = [];
    const stop = listenForAsks(a => got.push(a));
    let settled = false;
    const asked = askChat("Draft a reply to RFI-003 and put it in the reply box.").then(() => { settled = true; });
    expect(got.map(a => [a.text, a.fill])).toEqual([["Draft a reply to RFI-003 and put it in the reply box.", false]]);
    await Promise.resolve();
    expect(settled).toBe(false);
    got[0].done();
    await asked;
    expect(settled).toBe(true);
    stop();
  });
  it("waits for a strip that has not loaded, and is taken once", async () => {
    const asked = askChat("Summarise this document.", { fill: true });
    const first: Ask[] = [];
    const stop = listenForAsks(a => first.push(a));
    stop();
    // A second strip (React's second mount, or another project) gets nothing old.
    const second: Ask[] = [];
    const stop2 = listenForAsks(a => second.push(a));
    expect(first.map(a => [a.text, a.fill])).toEqual([["Summarise this document.", true]]);
    expect(second).toEqual([]);
    first[0].done();
    await asked;
    stop2();
  });
  it("lets an earlier waiting ask go unsent, and sends nothing for no words", async () => {
    const early = askChat("one");
    const late = askChat("two");
    await early;
    await askChat("   ");
    const got: Ask[] = [];
    const stop = listenForAsks(a => got.push(a));
    expect(got.map(a => a.text)).toEqual(["two"]);
    got[0].done();
    await late;
    stop();
  });
});
