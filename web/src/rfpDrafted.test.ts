import { expect, test } from "vitest";
import { draftedOf, draftedUnder } from "./RfpDrafted";

const marks = {
  "stage:brief": { source: "brief p2" },
  "stage:brief_concept": { source: "brief p3" },
  "line:brief.site_visit": { source: "survey" },
  "wording:brief.site_visit": { source: "survey", doubt: "the survey is dated 2019" },
  "custom:brief": { source: "brief p4" },
};

test("a closed stage counts its own changes, never a stage whose key only starts the same", () => {
  expect(draftedUnder(marks, ["stage:brief", "line:brief.", "wording:brief.", "custom:brief"]).sort())
    .toEqual(["custom:brief", "line:brief.site_visit", "stage:brief", "wording:brief.site_visit"]);
  expect(draftedUnder(marks, ["stage:brief_concept"])).toEqual(["stage:brief_concept"]);
  expect(draftedUnder(undefined, ["stage:brief"])).toEqual([]);
});

test("a line is orange while its tick or its words are drafted, and keep takes both", () => {
  const out = draftedOf(marks, ["line:brief.site_visit", "wording:brief.site_visit", undefined]);
  expect(out.keys).toEqual(["line:brief.site_visit", "wording:brief.site_visit"]);
  expect(out.mark?.source).toBe("survey");
  expect(draftedOf(marks, ["term:pi"]).mark).toBeUndefined();
});
