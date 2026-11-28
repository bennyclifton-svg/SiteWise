import { describe, expect, it } from "vitest";
import { blockerID, checkGo, checkWhere } from "./RfpEditor";
import type { RfpCheck, RfpControl, RfpControls } from "./reportApi";

const control = (key: string, more: Partial<RfpControl> = {}): RfpControl => ({ key, label: key, kind: "text", value: null, source: "none", set: false, ...more });
const controls = {
  discipline: "bca-certification", title: "Certifier", status: "draft",
  scale: { value: "simple", source: "default", why: "", set: false },
  boundary: { start: "", end: "", source: "", confirmed: false, set: false, stages: [] },
  decisions: [], checks: [],
  groups: [
    { id: "project", title: "Project", section: "project", controls: [control("fact:address", { home: "site" }), control("fact:flag.heritage", { kind: "tristate", home: "link" }), control("fact:budget", { home: "cost_plan" }), control("fact:storeys", { locked: true })] },
    { id: "appointment", title: "Appointment and service-level inputs", section: "positions", controls: [control("fact:flag.bca_fire_referrals", { kind: "tristate", home: "detail", target: "position:fire_referrals" })] },
    { id: "terms", title: "Terms", section: "terms", controls: [control("field:agreement")] },
    { id: "issue", title: "Issue", section: "issue_dates", controls: [control("field:issued", { kind: "date" })] },
  ],
} as unknown as RfpControls;
const check = (id: string, key?: string): RfpCheck => ({ id, label: id, text: "", blocking: true, control: key });

// Every blocking item's action goes somewhere (owner, 28 Nov 2026).
describe("checkGo", () => {
  it("jumps to a control the RFP sets: page one, issue dates, terms, scope", () => {
    for (const key of ["fact:address", "field:issued", "field:agreement", "fact:flag.bca_fire_referrals"]) expect(checkGo(controls, check(key, key))).toBe("jump");
  });
  it("opens Profile for a fact only Profile sets, and the Cost Plan for the budget", () => {
    expect(checkGo(controls, check("h", "fact:flag.heritage"))).toBe("profile");
    expect(checkGo(controls, check("s", "fact:storeys"))).toBe("profile");
    expect(checkGo(controls, check("x", "fact:unlisted"))).toBe("profile");
    expect(checkGo(controls, check("b", "fact:budget"))).toBe("costs");
  });
  it("removes an orphaned setting, and has no action without a control", () => {
    expect(checkGo(controls, check("orphan:x", "position:x"))).toBe("remove");
    expect(checkGo(controls, check("discipline_review"))).toBe("");
  });
});

describe("checkWhere", () => {
  it("names where a control not on screen is set", () => {
    expect(checkWhere(controls, check("h", "fact:flag.heritage"))).toBe("Set it in Project Profile.");
    expect(checkWhere(controls, check("f", "fact:flag.bca_fire_referrals"))).toBe("Set it under Appointment and service-level inputs.");
  });
  it("gives each check a safe element id", () => {
    expect(blockerID("fact:flag.bca_fire_referrals")).toBe("rfp-blocker-fact-flag-bca_fire_referrals");
  });
});
