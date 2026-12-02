import { describe, expect, it } from "vitest";
import { planHead, stepViews, storedStatus, openSteps, type Plan } from "./chatPlan";

const plan: Plan = { say: "", steps: [
  { prepared_id: "a", line: "Respond on RFI-003", act: "Respond", final: true },
  { prepared_id: "b", line: "Send \"RFI-003 answer\" to info@axis.example", act: "Send", final: true },
  { prepared_id: "c", line: "Add an action to the register. It can be undone." },
] };

describe("plan steps", () => {
  it("is ready with every step waiting", () => {
    const v = stepViews(plan, {});
    expect(v.map(s => s.shown)).toEqual(["waiting", "waiting", "waiting"]);
    expect(planHead(v)).toBe("3 steps ready");
    expect(openSteps(v)).toHaveLength(3);
  });

  it("stops at a refusal: the steps after it did not run and can still be pressed", () => {
    const v = stepViews(plan, {
      a: { state: "done", open: false, lines: ["Responded on RFI-003."] },
      b: { state: "refused", open: false, note: "This changed since the card was made, so nothing went." },
    });
    expect(v.map(s => s.shown)).toEqual(["done", "refused", "not_run"]);
    expect(planHead(v)).toBe("Stopped at step 2");
    expect(openSteps(v).map(s => s.step.prepared_id)).toEqual(["c"]);
  });

  it("reads Done once every step is done", () => {
    const done = { state: "done", open: false } as const;
    expect(planHead(stepViews(plan, { a: done, b: done, c: done }))).toBe("Done");
  });

  it("comes back from a reload as it was left", () => {
    expect(storedStatus("applied", { card: { lines: ["Sent \"RFI-003 answer\" to info@axis.example. It is in Messages."], change_id: "x", undo: "none" } }))
      .toEqual({ state: "done", open: false, lines: ["Sent \"RFI-003 answer\" to info@axis.example. It is in Messages."], change_id: "x", undo: "none" });
    // A route's refusal reopens the step; a stale card is spent.
    expect(storedStatus("waiting", { refused: "Mail is not set up." })).toEqual({ state: "refused", open: true, note: "Mail is not set up." });
    expect(storedStatus("dismissed", { refused: "This changed since the card was made." }).open).toBe(false);
    expect(storedStatus("dismissed")).toEqual({ state: "dismissed", open: false });
    expect(storedStatus("waiting").state).toBe("waiting");
  });
});
