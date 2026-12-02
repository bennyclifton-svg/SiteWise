import { describe, expect, it } from "vitest";
import { handOffTo, needsPlaceholder, takeHandOff } from "./chatBrief";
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
