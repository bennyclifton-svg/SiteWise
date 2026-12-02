import { describe, expect, it } from "vitest";
import { capped, heardAction, isBarePress, mayReopen, numberWords, readBack, speakable, tidyHeard } from "./voice";

describe("tidyHeard", () => {
  it("joins register numbers into the form the app prints", () => {
    expect(tidyHeard("answer RFI 3 from the arborist report")).toBe("answer RFI-003 from the arborist report");
    expect(tidyHeard("answer RFI three")).toBe("answer RFI-003");
    expect(tidyHeard("R F I 003 is late")).toBe("RFI-003 is late");
    expect(tidyHeard("R.F.I. number twelve")).toBe("RFI-012");
    expect(tidyHeard("rfi oh three")).toBe("RFI-003");
    expect(tidyHeard("grant E O T two three days")).toBe("grant EOT-2 three days");
    expect(tidyHeard("EOT twenty one")).toBe("EOT-21");
    expect(tidyHeard("send TR 1 to Axis")).toBe("send TR-001 to Axis");
    expect(tidyHeard("V C 4 approved")).toBe("VC-4 approved");
    expect(tidyHeard("LTR five")).toBe("LTR-5");
    expect(tidyHeard("NOD 6")).toBe("NOD-6");
  });

  it("leaves everything else as heard", () => {
    expect(tidyHeard("set contingency to $50,000")).toBe("set contingency to $50,000");
    expect(tidyHeard("send the RFI to Axis")).toBe("send the RFI to Axis");
    expect(tidyHeard("the RFIs 3 and 4")).toBe("the RFIs 3 and 4");
    expect(tidyHeard("give RFI three ten days")).toBe("give RFI-003 ten days");
    expect(tidyHeard("nod 2 times")).toBe("nod 2 times");
    expect(tidyHeard("trees 3")).toBe("trees 3");
    expect(tidyHeard("RFI 0")).toBe("RFI 0");
  });
});

describe("a bare press heard", () => {
  it("knows the confirmation words", () => {
    expect(isBarePress("Send it.")).toBe(true);
    expect(isBarePress("yes, send it please")).toBe(true);
    expect(isBarePress("send it to Axis")).toBe(false);
  });

  it("holds a low-confidence press in the input and sends the rest", () => {
    expect(heardAction("send it", 0.42)).toBe("hold");
    expect(heardAction("send it", 0.93)).toBe("send");
    expect(heardAction("send it", 0)).toBe("send"); // the browser did not say
    expect(heardAction("send it", undefined)).toBe("send");
    expect(heardAction("add a contingency line", 0.3)).toBe("send");
    expect(heardAction("  ", 0.9)).toBe("none");
  });
});

describe("speakable", () => {
  const today = new Date(2026, 11, 2);

  it("reads addresses as names, or points at the card", () => {
    expect(speakable("To: Jane Smith <jane@axis.example>", today)).toBe("To: Jane Smith");
    expect(speakable("To: jane@axis.example", today)).toBe("To: the address on the card");
  });

  it("reads register numbers letter by letter", () => {
    expect(speakable("RFI-003 answered. EOT-2 granted.", today)).toBe("R F I 3 answered. E O T 2 granted.");
  });

  it("reads money and dates naturally", () => {
    expect(speakable("Contingency set to $50,000.", today)).toBe("Contingency set to fifty thousand dollars.");
    expect(speakable("Paid $1,234.50 on 2026-12-07.", today)).toBe("Paid one thousand two hundred and thirty-four dollars and fifty cents on 7 December.");
    expect(speakable("Due 2027-01-15", today)).toBe("Due 15 January 2027");
    expect(speakable("Stone is $1.2m", today)).toBe("Stone is 1.2 million dollars");
    expect(speakable("Joinery $45k", today)).toBe("Joinery forty-five thousand dollars");
  });

  it("never reads ids or marks", () => {
    expect(speakable("Changed **line** (3f9a2b1c4d) to $5", today)).toBe("Changed line to five dollars");
    expect(speakable("Row 0b7c1e9a-1111-4222-8333-123456789abc moved", today)).toBe("Row moved");
  });

  it("writes whole numbers in words", () => {
    expect(numberWords(250000)).toBe("two hundred and fifty thousand");
    expect(numberWords(1005)).toBe("one thousand and five");
    expect(numberWords(21)).toBe("twenty-one");
  });

  it("caps at two sentences", () => {
    expect(capped("One. Two. Three.")).toBe("One. Two. The rest is on screen.");
    expect(capped("One. Two.")).toBe("One. Two.");
  });
});

describe("readBack", () => {
  const today = new Date(2026, 11, 2);

  it("reads an answer short", () => {
    const r = readBack({ answer: { text: "The budget is $2,400,000. It moved last week. Structure went up." }, cards: [] }, today);
    expect(r.text).toBe("The budget is two million four hundred thousand dollars. It moved last week. The rest is on screen.");
    expect(r.asks).toBe(false);
    expect(readBack({ answer: { text: "Which RFI do you mean?", question: true }, cards: [] }, today).asks).toBe(true);
  });

  it("reads an applied change with its undo", () => {
    const r = readBack({ cards: [{ kind: "change", lines: ["Contingency set to $50,000", "Was $40,000", "A third line"], undo: "change" }] }, today);
    expect(r.text).toBe("Contingency set to fifty thousand dollars. Was forty thousand dollars. Say undo to take it back.");
    expect(r.asks).toBe(true);
    expect(readBack({ cards: [{ kind: "change", lines: ["Sent TR-004."], undo: "none" }] }, today)).toEqual({ text: "Sent T R 4.", asks: false });
  });

  it("reads a press as who, what and the first sentence", () => {
    const r = readBack({
      cards: [{ kind: "prepared", act: "Send", head: "Ready to send", lines: ["To: Ann Lee <ann@axis.example>", "Subject: RFI-003"], words: "The tree protection zone is 6 m. See section 4." }],
    }, today);
    expect(r.text).toBe("Ready to send. To Ann Lee. The tree protection zone is 6 m. Say send it, or cancel.");
    expect(r.asks).toBe(true);
  });

  it("reads a plan by Go's own words, and a step run by its answer", () => {
    expect(readBack({ plan: { say: "3 steps are ready. Say do all, or cancel." }, cards: [] }, today)).toEqual({ text: "3 steps are ready. Say do all, or cancel.", asks: true });
    expect(readBack({ answer: { text: "Done: all 3 steps." }, cards: [] }, today)).toEqual({ text: "Done: all 3 steps.", asks: false });
  });
});

describe("mayReopen", () => {
  it("reopens once after a read-back that asks, never twice without the PM speaking", () => {
    expect(mayReopen(true, 0)).toBe(true);
    expect(mayReopen(true, 1)).toBe(false);
    expect(mayReopen(false, 0)).toBe(false);
  });
});
