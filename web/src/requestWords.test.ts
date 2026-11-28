import { describe, expect, it } from "vitest";
import { requestWords } from "./requestWords";
import { clarificationNote, clarificationSubject } from "./tenderPeriodApi";

// F61: an RFP is answered with a proposal; an RFT's words are unchanged.
describe("requestWords", () => {
  it("words an RFP as a proposal", () => {
    const w = requestWords("rfp");
    expect([w.one, w.many, w.firm, w.decided]).toEqual(["proposal", "Proposals", "invited firm", "This request for proposal has been decided."]);
    expect(clarificationSubject("Structural", "rfp")).toBe("Clarification: Structural proposal");
    const note = clarificationNote("Acme", "Structural", "rfp");
    expect(note).toContain("We are reviewing your proposal for Structural");
    expect(note).not.toContain("tender");
  });
  it("words an RFT, or no request, as a tender", () => {
    for (const kind of ["rft", undefined]) {
      const w = requestWords(kind);
      expect([w.one, w.many, w.firm, w.decided]).toEqual(["tender", "Tenders", "tenderer", "This tender has been decided."]);
      expect(clarificationSubject("Main Works", kind)).toBe("Clarification: Main Works tender");
      expect(clarificationNote("Acme", "Main Works", kind)).toContain("about your own tender only");
    }
  });
});
