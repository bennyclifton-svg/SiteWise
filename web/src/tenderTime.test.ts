import { describe, expect, it } from "vitest";
import { closedWords, closingWords, daysUntil, receiptWords, sydneyInputs } from "./tenderTime";

// 5:00 pm on Friday 12 December 2026 in Sydney is 06:00 UTC (AEDT, +11).
const closes = "2026-12-12T06:00:00Z";

describe("tender times in Sydney", () => {
  it("names the closing with its zone", () => {
    expect(closingWords(closes)).toBe("Saturday 12 December 2026 at 5:00 pm AEDT");
  });
  it("gives a receipt to the minute", () => {
    expect(receiptWords("2026-12-01T04:46:30Z")).toBe("3:46 pm, Tuesday 1 December 2026");
  });
  it("counts Sydney calendar days", () => {
    expect(daysUntil(closes, new Date("2026-12-03T01:00:00Z"))).toBe("in 9 days");
    expect(daysUntil(closes, new Date("2026-12-11T14:00:00Z"))).toBe("today");
    expect(daysUntil(closes, new Date("2026-12-11T01:00:00Z"))).toBe("tomorrow");
  });
  it("says when tenders closed and fills the closing inputs", () => {
    expect(closedWords(closes)).toBe("5:00 pm on 12 December");
    expect(sydneyInputs(closes)).toEqual({ on: "2026-12-12", time: "17:00" });
  });
});
