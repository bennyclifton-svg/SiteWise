import { describe, expect, it } from "vitest";
import { daysAgo } from "./ChatThreads";

describe("daysAgo", () => {
  const now = new Date(2026, 11, 5, 9, 0);
  it("counts calendar days, not 24-hour spans", () => {
    expect(daysAgo(new Date(2026, 11, 5, 0, 5).toISOString(), now)).toBe("today");
    expect(daysAgo(new Date(2026, 11, 4, 23, 50).toISOString(), now)).toBe("1d");
    expect(daysAgo(new Date(2026, 10, 25, 12, 0).toISOString(), now)).toBe("10d");
  });
  it("shows nothing for a bad date", () => {
    expect(daysAgo("not a date", now)).toBe("");
  });
});
