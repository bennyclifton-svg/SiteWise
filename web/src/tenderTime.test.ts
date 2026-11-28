import { describe, expect, it } from "vitest";
import { cellClosing, cellDay, closedWords, closingWords, daysUntil, receiptWords, sydneyInputs } from "./tenderTime";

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
  it("writes short table dates, with the year only when it is not this one", () => {
    const now = new Date("2026-11-29T01:00:00Z");
    expect(cellDay("2026-11-29T01:00:00Z", now)).toBe("29 Nov");
    expect(cellDay("2027-01-05", now)).toBe("5 Jan 2027");
    expect(cellClosing(closes, now)).toBe("12 Dec, 5 pm");
    expect(cellClosing("2026-12-12T05:30:00Z", now)).toBe("12 Dec, 4:30 pm");
    expect(cellClosing("2099-12-11T06:00:00Z", now)).toBe("11 Dec 2099, 5 pm");
  });
});
