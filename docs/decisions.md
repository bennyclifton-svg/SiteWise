# Decisions and open questions

This is the record of what the plans in `docs/plans/` decided, for the code
that is now built. It was digested from those plans on 29 November 2026, and
the built plans were then deleted. Each section is named after the plan it
came from; knowledge files cite a section as `docs/decisions.md#<section>`.

Read the section for a surface before changing it. `AGENTS.md` still rules
where the two differ.

How far to trust it: it is a summary written by an agent and checked against
the code, not the owner's own words. "Owner" marks a decision the plan
recorded as the owner's; "plan states" or "plan default" marks one the plan
made and nobody overruled. The full plans are in git at commit `6fedaa1`
(`git show 6fedaa1:docs/plans/<name>.md`); 32 older plans that nothing
cited were deleted one commit earlier and are at `19c08d0`.
Two are not in git at all, because they carry a real client's figures:
`2026-11-26-payment-schedules.md` and
`2026-11-26-project-report-golden-format.md` are kept beside the owner's
PDFs in `docs/paysch-report-golden/`, which is ignored and never pushed.

## Plans still open

These are not finished, so they stay in `docs/plans/`:

- `2026-10-12-asmm-natspec-scope-views.md`: Nothing is built: there is no `knowledge/classifications/` and no classification loader.
- `2026-10-13-residential-specification-schema.md`: It is superseded by the 14 Oct general plan, which is still in flight (KEEP below). That plan names this one's 38-section Newham gap analysis as supporting evidence. Moving that analysis to `docs/evidence/` would settle it.
- `2026-10-14-project-specification-schema.md`: Only the first vertical slice exists. Specifications is off the nav until it is ready, and the evidence note's "Remaining target work" lists six open items.
- `2026-10-21-source-to-cost-plan-design.md`: Parts 1 and 2 are built (commits 114971c and 5ceda66, `knowledge/costs/budget_splits.yaml`, `TestBriefFiguresInTheCostPlan`). Part 4, risk lines, has no code.
- `2026-10-28-synthetic-test-corpus.md`: in flight. `testing/synthetic/STATUS.md` shows T15, T16, T18, T19 and T20 not started, T07, T08 and T14 at map review, and most types waiting at owner gate 3.
- `2026-11-10-trades-catalogue.md`: T1 is built (`internal/knowledge/trades.go`) and T3 is drafted (49 `trade-*.yaml`). T2, T4, T5 and T6 are not built: `main-works.yaml` still uses row-level `separate:`, and `package_groups.go` still refuses non-consultant rows.
- `2026-11-14-email-intake.md`: The code is built (`internal/mailin`, the mail tables, `MailIn.tsx`), but Task 0 (Mailgun behaviour check) and Task 11 (go-live) have never run, and AGENTS.md tells readers to start with this plan's "Task 0 findings" section.
- `2026-11-23-correspondence-between-parties.md`: Slices 1 and 2 plus the 25 Nov raised-by-us and Correspondence nav are built. Slices 3 to 5 (outside people, partners, list views and export) are not built, and the plan holds the owner's direction for them.
- `2026-12-05-document-comments.md`: Slices 1 to 6 are built (section `2026-12-05-document-comments` below). The plan is kept until the owner has used it.
- `2026-drawing-intelligence.md`: Only step 1 is built: image assets and the opt-in header in `internal/jev/client.go`, tested in `images_test.go`. The title-block locator eval, symbol counting, spec gap check and the rest are not built, and every owner decision is open.

## Intake

### 2026-drawing-intelligence

Status: not finished; the plan is kept at `docs/plans/2026-drawing-intelligence.md`. Only step 1 is built: image assets and the opt-in header in `internal/jev/client.go`, tested in `images_test.go`. The title-block locator eval, symbol counting, spec gap check and the rest are not built, and every owner decision is open.

**Decisions still binding:**

- Plan states, a recommendation and not owner-approved: code finds, reads and counts; Jev names and locates; Jev never transcribes, measures or counts. Image work is background only, never on the filing path. Every image-derived value starts amber. Each step needs its own design note and benchmark.

**Open questions:**

- All eight owner decisions are open: use Dreamer-ready Images and Box at all; the model strategy (filing on jev-1.13.0, 1.14 for Box); a background latency and token budget; the pilot discipline and sheets; who labels the gold set and how many sheets; gate thresholds for steps 2 and 4; whether drawings feed the profile without per-document opt-in; whether OCR stays Tesseract with Box-aimed crops.

**Not built:**

- Steps 2 to 7: the title-block locator eval, the Box-filtered runs and aimed OCR, the one-discipline symbol pilot, the spec gap check and revision flags, profile, procurement and cost quantities, and fills and hatches.

## Profile

### 2026-10-12-asmm-natspec-scope-views

Status: not finished; the plan is kept at `docs/plans/2026-10-12-asmm-natspec-scope-views.md`. Nothing is built: there is no `knowledge/classifications/` and no classification loader.

**Decisions still binding:**

- O1 (owner, 12 Oct 2026): the scheme is ANZSMM 2018 (id `asmm`). Its codes come only from the owner's paid PDF, never from memory or unofficial uploads.
- O2 (owner): NATSPEC National Classification List, April 2026. It was already transcribed, git-ignored, to `data/reference/classifications/natspec-2026-04.yaml`. `aus_spec` workgroups are never shown.
- O3 (owner): two views, ANZSMM and NATSPEC, with ANZSMM the default, replacing the 0–13 rail on screen. System ids stay as the internal engine (recommended, pending the owner's confirmation).
- O4 (owner): commit codes and titles only. Usage notes are written in our own words, and source PDFs stay git-ignored.
- The crosswalk is classified once per system, offline, with one Jev fan-out per system. The toggle never calls Jev (plan states).

**Open questions:**

- O5: list each system once under its primary code with the others as tags. This was explained to the owner and is awaiting a final answer.
- Task 0: the owner has not yet supplied the ANZSMM PDF.
- O3: confirmation is pending that system ids stay internal.

**Not built:**

- All phases.

### 2026-11-04-synthetic-findings-fixes

Status: built, plan deleted. the fixes are merged and re-run (STATUS.md, 4 to 6 Nov), and `lopsidedChoice` is in `internal/profile/reconcile.go`.

**Decisions still binding:**

- Plan states (F10): on a Class 1 project the certifier package defaults to certification (principal certifier). Other classes keep the advisory default.
- Plan states (F4): the procurement-route question is asked wherever its cue words appear, inside the existing fan-out.

**Deviations worth keeping:**

- F15's rule (3 sources, 3 times the rest) was replaced by R12 in the 7 Nov plan: 3 distinct documents and twice the rest.

**Not built:**

- Out of scope, known gaps: lifecycle answers are never applied, and supersession is never written.

### 2026-11-06-knockdown-two-buildings

Status: built, plan deleted. D2 is built (`oldBuildingAction` in `internal/profile/existing.go`, `action_test.go`), and profile-12 and profile-13 are in `internal/profile/questions.go`.

**Decisions still binding:**

- Owner approved D1 to D5 on 6 Nov 2026. Demolishing an existing building affirms `existing_building`. On a part whose work type is `new`, `investigate` and `remove` readings do not replace the default action. The building type is the building being delivered. An unknown residential subclass suggests only the systems common to every residential list. A header condition limited to other categories is dropped unless the user set it.
- Owner ruling, 6 Nov 2026: a dual occupancy is a house, because there is no strata scheme. Townhouses are a registered strata or community scheme with common property.

**Open questions:**

- Owner decision: whether to add a knock-down work type or an old-building part. Until one exists, the structural "existing assessment" stage turns on for a knock-down.

**Not built:**

- F24, F26 and F29 were deferred. F27 was later fixed by R12.

### 2026-11-07-synthetic-findings-f31-f42

Status: built, plan deleted. merged and re-run (STATUS.md, 7 Nov; `lopsidedRatio = 2`). Rulings R11 to R14 are in `testing/synthetic/reference/OWNER_RULINGS.md`.

**Decisions still binding:**

- Owner R12 (7 Nov 2026): choices, flags and free text settle on a strong majority, counted by documents (one document, one vote). Numbers and money keep the old rule. The ratio was lowered from 3x to 2x after the first re-run (d314652).
- Owner R13: the architect's brief is always priced. The masterplan only on a large project (`flag.multi_building` or `flag.staged`).
- Owner R14: mixed-use apartment count and shop area must be read. Podium and tower levels stay unasked (`read_by_design: false`).

**Not built:**

- STATUS.md lists these as still open after the re-run: missed "no" flags, `proj.regulated_design`, the survey site-area line, F6, F24, F26 and F29.

### 2026-11-08-unit-mix

Status: built, plan deleted. `units_1_bed` and the others are in `knowledge/profile/taxonomy.yaml`; memory records a live Jev check of 9/9.

**Decisions still binding:**

- Plan states: a count is a candidate only when it is written against a type phrase. Percent mixes and bare type phrases give no candidate. The mix text is built from known counts only, and no total is invented from a partial mix.

**Not built:**

- Out of scope: unit sizes, accessible or adaptable counts, a mix editor and cost or program use of the mix.

### 2026-11-11-accommodation-and-full-capture

Status: built, plan deleted. `knowledge/profile/spaces.yaml` (now version 2) and the details it lists are built. The 11 Nov schedule-lines plan replaced its table.

**Decisions still binding:**

- Plan states: `proj.budget_aspiration` (a feasibility allowance) is never the construction budget and is never spread.
- Owner ruling, 24 Oct 2026, restated here: the landlord stays a user choice. Plan states: vacant possession of the works floors alone is not "vacant".

**Deviations worth keeping:**

- Two reconciliation merges apply only to their fields: a floor run inside a wider run is one answer (`proj.works_levels`), and the same sums written two ways are one contribution (`proj.contributions_stated`).

**Not built:**

- Not captured, by choice: HVAC design figures, SSD and CC assessment periods, the rent-free period, ROM assumptions, and who provides sprinklers and exits between landlord and tenant.

### 2026-11-11-accommodation-schedule-lines

Status: built, plan deleted. `internal/profile/accommodation.go`, migration 054 and the `accommodation_edit` budget exist.

**Decisions still binding:**

- Owner, 11 Nov 2026: one line per room, columns Space | Level | Area | Comment, placed below the Consultant team. An area is never divided. A typed cell, a deleted line or a deleted placeholder stays as the user left it. Lines are flagged in words, never removed, when the documents list fewer rooms.
- Plan states: no area or rule number comes from the schedule sources. A minimum set by an instrument would come later as a rule with `verified: false`.

**Not built:**

- Totals, use in RFPs, the Cost Plan and the Program, drawing room tags, NCC sanitary counts from the occupant load, and undo.
- `spec_home_profile_edit` had no headroom against its 50 ms budget (measured 50.9 to 59.2 ms p50) and "needs its own look". `project_delete` rose to about 950 ms.

## Cost Plan

### 2026-10-10-cost-plan-autofill

Status: built, plan deleted. It is built and then superseded by default-inclusion: `knowledge/costs/elements.yaml`, `starter_lines.yaml` and migration `021p` exist.

**Decisions still binding:**

- Owner, 10 Oct 2026:
  - C2: one construction line per top-level building system.
  - C3: access and egress is itemised as a group of costed sub-items.
  - C4: trades map to systems through data (`elements.yaml`), and anything unmapped goes to Main Works.
  - C6: tender breakdowns land as children of the package line.
- Draft catalogue structure may suggest labels only, never money and never reviewed status. Starter lines carry no percentages or amounts (plan states).
- An unknown `applies_when` value never removes a starter line (plan states).

**Deviations worth keeping:**

- C1 (suggest, then accept or dismiss) is superseded by default inclusion.

**Not built:**

- Owner-supplied $/m² rates per element.
- Contingency as a percentage, once the owner confirms the rate.
- Reading an uploaded QS cost plan.
- A class-specific starter list (for example HIA groupings) is left as an owner call.

### 2026-10-10-cost-plan-default-inclusion

Status: built, plan deleted. It is built: `POST /cost-plan/prepare` is in `internal/httpapi/projects.go`, and the four sections are in `web/src/CostGrid.tsx`.

**Decisions still binding:**

- Owner (10 Oct 2026): four sections in a fixed order (Fees and charges, Consultants, Construction, Contingency).
- Default lines are saved automatically when you open Costs. There is no Keep or Dismiss step.
- Owner approved:
  - Legacy `other` and `exclusions` rows sit at the end of Contingency.
  - Deleting a group needs one confirmation that names the child count.
- GET routes stay read-only. Preparation is an explicit POST, and freezing a baseline reconciles defaults first (plan states).
- A deleted line's source key is suppressed so preparation never recreates it (plan states).

### 2026-10-10-cost-plan-grid

Status: built, plan deleted. It is built: migration `021o_cost_retire_estimate.sql` and `web/src/CostGrid.tsx`.

**Decisions still binding:**

- Owner, 10 Oct 2026: `estimate` is retired as a metric and budget is the one planning figure. Frozen baselines keep their old estimates so their totals do not move.
- Budget Variance on a line is budget minus forecast, positive when under budget (QS convention). The `totals.variance` used by the PMP keeps forecast minus budget (plan states).
- Remaining stays unknown until Claimed to Date is entered (plan states).

**Deviations worth keeping:**

- The owner's decision 2 (Variations and This Month as placeholder columns) is presumably superseded by the variations and claims work.

### 2026-10-11-cost-plan-direct-editing

Status: built, plan deleted. It is built: there is an inline contract editor, and `internal/costs` `ResolveCostPackage` gives the "Head contractor" fallback.

**Decisions still binding:**

- Owner approved, 11 Oct 2026:
  - An unmatched construction line displays "Head contractor" as a planning label only. Its cost stays unallocated in package totals until a real package resolves.
  - When several packages match, the line stays Unassigned.
- On Construction, Category is the contractor package and Item is the physical scope. Changing Category never changes the physical scope (plan states).
- The No. column is display-only and is not an invoice or variation matching key. Links store the item ID (plan states).

### 2026-10-15-invoice-intake

Status: built, plan deleted. It is built (migration `031_invoices.sql`, `internal/invoices`) and later extended by the claims and invoices plans.

**Decisions still binding:**

- Answered 15 Oct 2026:
  - An invoice split across lines shows as one row per activity line.
  - The month is the period it is certified in, defaulting to the upload month.
  - Invoices link to packages; there is no supplier table.
- Every check runs in code, flags the row amber, and never blocks entry (plan states).

**Open questions:**

- The owner never supplied the field list. The implementation took the provisional columns.

**Not built:**

- Scanned invoices are stored but not read.
- A multi-invoice PDF is not split.
- Foreign currency is not converted.

### 2026-10-16-invoice-intake-implementation

Status: built, plan deleted. It is built: `031_invoices.sql`, `internal/invoices` and `cmd/invoice-eval`.

**Decisions still binding:**

- Assumed by the agent while the owner was away; any of these can be reversed:
  - `packages.supplier_abn` is set only by a user act, never by Jev.
  - On an `inc_tax` plan, remaining and % spent are unknown.
  - Invoices are not in the document register in v1.
- No excelize. The .xlsx is written with the standard library (plan states, Lane C reasoning).

**Deviations worth keeping:**

- Assumption 4 (claims are not invoices: no retention, no SOP dates) is superseded by the later claims plans.

### 2026-10-21-source-to-cost-plan-design

Status: not finished; the plan is kept at `docs/plans/2026-10-21-source-to-cost-plan-design.md`. Parts 1 and 2 are built (commits 114971c and 5ceda66, `knowledge/costs/budget_splits.yaml`, `TestBriefFiguresInTheCostPlan`). Part 4, risk lines, has no code.

**Decisions still binding:**

- Owner, 21 Oct 2026: the stated construction budget is spread across the construction lines by a split. Editing a line does not rebalance the others; the difference is shown instead. The budget lives in the cost plan's totals area and in the Profile, not as a line.
- Owner, 21 Oct 2026: there is no "suggested" state on Procurement. Default consultant rows are real packages, the Engaged by column is gone, each row has Firm 1 to 3 slots, and a bin replaces the ⋯ menu.
- Plan states: a spread fills only lines whose budget is unknown. A changed budget re-spreads only lines still holding an unedited proposal from the earlier spread. When the GST basis is not stated, the totals area says so and nothing is converted.
- Plan states: a feasibility allowance is never the construction budget.

**Deviations worth keeping:**

- Owner decision 7 said an accepted engagement letter awards automatically. The build reads the appointment's fee and awards it in one click (955623c, `internal/proposals/appointment.go`).

**Not built:**

- Part 4, owner decision 8: a cost risk a document names ("allow for excavation difficulty", "build-over") becomes an unpriced child line with a Risk tag and the source sentence. Nothing in `internal/costs` or `internal/store` does this.
- The "separate small defects" list (client cue `**Client:**`, `sig.*-stated` reconciliation, false "not included" readings) is unverified.

### 2026-11-11-cost-plan-bulk-actions

Status: built, plan deleted. `internal/store/cost_bulk.go`, the route, `web/tests/cost-bulk.spec.ts` and the `costs_bulk` budget exist.

**Decisions still binding:**

- Plan states: Duplicate copies the label "(copy)", category, quantities and budget allowance, never the contract amount or what has been claimed. A group line is not copied; its lines are.

**Not built:**

- Out of scope: undo, copy and paste, and editing an amount across several lines.

### 2026-11-17-variations-progress-claims

Status: built, plan deleted. `variations`, `progress_claim_lines`, `internal/invoices/claim.go`, `sopa.go` and `knowledge/contracts/security_of_payment.yaml` exist. The screen side is superseded by the payment-schedules and claims-in-one-table plans.

**Decisions still binding (plan defaults unless noted):**

- A progress claim is an invoice of kind `progress_claim`, with its own question version `claim-1`, so the calibrated `invoice-1` thresholds are untouched.
- Due-date fallbacks always err early, never late. A missing holiday year gives "serve by"; an unverified Act gives the contract's date and "the Act may set an earlier date"; with no state the date is "unknown". Business days for Security of Payment never use the project calendar's rostered days off or shutdowns.
- Forecast Variations is the PM's estimate, else the claimed amount, labelled "claimed". Forecast Final Cost on an awarded line is contract plus approved plus forecast variations. Frozen baselines keep what they froze.
- Not legal advice: the screen names the inputs used.

**Open questions:**

- Decision 2, public holidays: `calendars.yaml` holds none, so every date is "serve by" or "to check".
- Decision 7: the claim answer key (`data/eval/claim/`) is empty, so Jev's claim picks stay blank.

**Deviations worth keeping:**

- The plan recorded QLD as `verified: true` (read 17 Nov 2026). The knowledge file has QLD `verified: false` ("not re-read for this file"), and only NSW is verified (owner, 20 Nov 2026).

**Not built:**

- Extension-of-time assessment that moves Program dates. Adjudication, interest, retention trusts. Jev reading a variation claim letter.

### 2026-11-26-payment-schedules

Status: built, plan deleted. All eight slices are built: `internal/invoices/schedule.go`, `internal/store/breakdown.go`, migrations 090 to 093, `export` schedule layout. The four-tab screen was later folded into one table by the 29 Nov plan.

**Decisions still binding (owner, 27 Nov 2026: every recommended answer in section 14 taken as the owner's):**

- An unplaced invoice on a contract with a claim waiting for its invoice does not count until placed. This reverses "a flag never keeps an invoice out of the ledger".
- Payment list totals are the sum of the rows, even where the owner's golden prints a cent less.
- Retention: a rate and base typed once per contract, the movement typed per claim, no default rate, no release rule. The first base offered is the Works sub total.
- A provisional sum over its allowance is flagged, not blocked; the excess is a variation. A provisional sum is final only when the PM marks it so.
- Schedules apply on every live contract. On a services contract the Act line is off unless the PM switches it on. The Act is named only from a verified row, with no section number on the sheet. A late issue is red on screen, and the sheet itself does not say it is late.
- The approval block is a typed name and a blank signature line. A signature image or logo is a later Lane C change.
- The late-claim defect was fixed: a claim lapses (counts at the claimed amount) only past a verified Act row's own date.
- Rejected designs: counting the tax invoice instead of the claim; claims with their own pipeline; reading `tender_lines` live for the breakdown (a re-read deletes non-PM lines).

**Open questions:**

- For the owner, from their own papers: was the full retention ever held on the golden's contract (section 2.3), and is V02 a second quantity or the same work as its provisional sum (section 2.4)?

**Deviations worth keeping:**

- The operations are `claims.breakdown_*`, not `contracts.*`, to avoid a new change-log area. The contract sum stays the cost lines' own, and the breakdown supplies only the provisional adjustment. Retention may be moved in dollars as well as percent. There is no `claim_no` field (the existing `number` is used).

**Not built:**

- The grown bench fixture (12 contracts of 80 breakdown lines), a live chat run, a real claim, and Mailgun.

### 2026-11-29-claims-invoices-one-table

Status: built, plan deleted. Committed in `19c08d0`. `claimKindEdited` is in `internal/store/claims.go`, `web/src/claimWords.ts` exists, and `ProgressClaims.tsx` is gone.

**Decisions still binding:**

- Owner, 29 Nov 2026: three tabs (Cost Plan, Claims / Invoices, Variations) and one PAY SCH chip per row on a live contract. The chip's title and accessible name state its state in words.
- An invoice made its own claim gets no retention row (an empty one would block Issue). Its kind cannot change once a schedule is issued. Between creating a schedule and Issue the invoice is out of the totals.

**Open questions:**

- A first claim from a firm whose ABN SiteWise has not seen is filed as an invoice, and its chip makes a one-line schedule. Options, none built: (a) leave it; (b) Go reads the claim's own table from the stored file on the chip's click, with no Jev; (c) when "progress claim" or "payment claim" is printed and the project has one works contract, take that contract.

**Not built:**

- Out of scope: retention held and paid on the Cost Plan grid; grouping the table by contract; due and past-due tags in the table.

## Procurement

### 2026-10-10-procurement-table

Status: built, plan deleted. It is built (the completion record of 10 Oct, `web/src/Procurement.tsx`). Its layout was later changed by the tender plans.

**Decisions still binding:**

- Owner, 10 Oct 2026:
  - P2: a consultant discipline makes an RFP and a trade discipline makes an RFT. There is no report-type choice, and suppliers cannot be added.
  - P3: choosing a discipline saves the package. Each discipline has one live package.
  - P4: profile suggestions show as suggested rows.
- Create on a package that already has a report returns that report (200), not a second one (plan states).

**Deviations worth keeping:**

- The table loads with three parallel reads (packages, reports and work titles) plus the catalogue, not the two the plan outlined.

**Not built:**

- P6: the PMP's own tab.
- The owner's acceptance check on the live Petersham structural row was outstanding when the plan was recorded.

### 2026-10-11-procurement-cost-removal

Status: built, plan deleted. It is implemented (the plan's status line), and AGENTS.md restates the rule.

**Decisions still binding:**

- Only cost lines explicitly assigned to the package, and their descendants, are offered for deletion. An automatic construction-category match alone never selects a line (plan states).

### 2026-10-11-procurement-default-disciplines

Status: built, plan deleted. It is built despite its header saying "nothing built": migration `021q_package_novation_state.sql`, `facade_type` in `knowledge/determinants.yaml`, and `scope_additions` in `package_defaults.yaml`.

**Decisions still binding:**

- Owner, 11 Oct 2026:
  - D1: there is no single "Services Engineer" suggestion. Electrical, Hydraulic, Mechanical and Fire Services are suggested separately.
  - D2: work type alone is enough to suggest packages.
  - D3: every known building class adds its top-up.
  - D4: scope drives specialists.
  - D6: a removed row is not suggested again on that project.
- D10 (raised by the owner, 11 Oct 2026): a Facade engineer is triggered by a complexity reading (`facade_type`), never by the facade being in scope.
- D11 (owner, 11 Oct 2026): Design & Construct does not mean novated. Novation is `no`, `option` (the D&C default) or `yes`, and only `yes` lets the RFP say the appointment is novated.

**Open questions:**

- The D8 default lists are the agent's proposal and still need owner review (they are draft).

**Not built:**

- Trade suggestions from scope.
- Comms/security and structure scope adding ICT, Security and Structural.
- A "why suggested" hint.

### 2026-10-16-procurement-process-to-award

Status: built, plan deleted. It is built per its implementation plan (migration `032_procurement_award.sql`, `internal/proposals`), and Phase 4 is superseded by the tender comparison LLM work.

**Decisions still binding:**

- Answered 16 Oct 2026:
  - Award sets the parent's contract value and leaves the budget as set.
  - The PM chooses which items to roll up at award.
  - Ratings are qualitative only (Strong, Acceptable, Concern), with no weights or scores.
  - The firm directory is shared across the organisation's projects.
- Price items come from the PM's RFP selections, never hard-coded per discipline. The owner will keep refining the scope by stage, so nothing may hard-code its rows.
- Extras a firm offered unasked are kept out of totals until award (plan states).

**Open questions:**

- The proposed budgets (`proposal_read`, `price_table`, `award_write`, `procurement_report`) were marked as needing owner sign-off.

### 2026-10-16-procurement-to-award-implementation

Status: built, plan deleted. Every task is ticked, and `032_procurement_award.sql`, the firms and submissions tables and `internal/proposals` exist.

**Decisions still binding:**

- Deviation, assumed: the proposal questions do not ride in the filing call. The filing replay compares requests byte for byte, so they run in their own fan-out straight after filing.
- Firm by rule: a checksum-valid ABN, or an exact normalised name match, settles the firm. Otherwise SiteWise creates a draft (amber) firm (assumed).
- A proposal priced inc GST is normalised by code (÷ 1.1 to the cent) with a note. A percentage fee is computed only from a known construction budget; otherwise it stays unknown (assumed).

**Open questions:**

- Threshold policy for `proposal-1`: Wilson lower bound z = 1.645, green ≥ 0.95, amber ≥ 0.70. This is the agent's proposal, "owner to sign off".

**Deviations worth keeping:**

- `schedule_items` are synced from the RFP draft only where they are used, not on every RFP edit, to save about 8 ms per setting click.
- A group cost line may hold a budget only.

### 2026-10-19-comparison-alignment

Status: built, plan deleted. AGENTS.md says the tender comparison (`docs/plans/2026-11-14-tender-comparison-plan.md`) replaces this plan.

**Decisions still binding:**

- Plan states: never divide a bundled fee by guess, never combine unknown amounts, and never combine rates into lump sums.

### 2026-11-07-combined-engagements-slice1

Status: built, plan deleted. `internal/store/package_groups.go`, migration 046 (not 045 as planned) and the `packages_combine` budget exist.

**Decisions still binding:**

- Plan states: a group is a services package with no discipline, and a discipline row belongs to at most one group. Combining or uncombining is refused while any member has a live award, and a member's own RFP cannot be issued while it is grouped.
- Plan states: a frozen baseline is untouched by combining; only live lines move.

**Not built:**

- The cost-plan group line may still not be relabelled when the group is renamed. Slices 2 to 5 call this a known gap. The code now only renames a group that still carries its default title (`followDefaultTitle`), and no line relabelling was found.

### 2026-11-07-combined-engagements-slice3

Status: built, plan deleted. merged at da3f4d2 (group price table, award under member lines, bench samples).

**Decisions still binding:**

- Owner decision 2: a lump sum is never split across disciplines by guesswork. An amount that cannot be placed stays unplaced and visible for the PM.
- Plan states: a priced line goes to a member only when the bid names that discipline (code match on labels and aliases). A bid that prices only some members leaves the others unknown, not zero.
- Plan states: members cannot be awarded alone while grouped.

### 2026-11-07-combined-engagements-slice4

Status: built, plan deleted. `internal/store/group_stages.go` and the `stage_sync_write_group` budget exist; merged at adb23c7.

**Decisions still binding:**

- Plan states: a group has one set of stage lines, the union of its members' stages in program order. Members' own stage lines stay inert while grouped and are never rewritten. Their stage sync, Update or Keep and stage edits are refused (`ErrPackageGrouped`, 409).
- Plan states: groups combined before this slice get no stage lines until combined again. There was no backfill, because the feature was unreleased.

### 2026-11-07-combined-engagements-slice5

Status: built, plan deleted. `internal/procurement/combine_prompts.go` and `errEngagedByRetired` (`internal/store/packages.go`) exist; merged at 0cb55b2.

**Decisions still binding:**

- Owner decision 3 (design): subconsultants are just a group. "Engaged by" is retired as a setting: setting it is refused, clearing it is allowed, the column and stored values stay, and combining clears it. Uncombining does not restore it.
- Plan states: the app never combines on its own. A dismissed combine prompt stays dismissed on that project for good, even if a new Services Engineer row appears later (the owner asked for "remembered").
- Plan states: a combined services filing that no group covers gets no Jev package question and waits unplaced.

### 2026-11-08-trade-rft

Status: built, plan deleted. `knowledge/rfp/skeleton-works.yaml`, `main-works.yaml`, `consultant-general.yaml` and `trade-general.yaml` exist, and Procurement has Consultants and Trades tables.

**Decisions still binding:**

- Owner, 8 Nov 2026: consultants get an RFP and trades get an RFT. There is no request-for-quote variant and no separate supplier document, and a supply is still a trade row with an RFT. Every RFT uses the consultant RFP format.
- Plan states: Main Works is proposed on every project that builds and can be dismissed. Main Works holds whatever is not let separately.
- Plan states: a trade's price rows are the systems it builds, each mapped to the Delivery stage. New knowledge files are draft, and issue stays blocked until the owner reviews them.

### 2026-11-10-trades-catalogue

Status: not finished; the plan is kept at `docs/plans/2026-11-10-trades-catalogue.md`. T1 is built (`internal/knowledge/trades.go`) and T3 is drafted (49 `trade-*.yaml`). T2, T4, T5 and T6 are not built: `main-works.yaml` still uses row-level `separate:`, and `package_groups.go` still refuses non-consultant rows.

**Decisions still binding:**

- Owner, 10 Nov 2026: the 55-trade list in `knowledge/works/trades.yaml` is agreed, commercial trades included. Trades combine like consultants, and suggested bundles are prompts only, never a limit.
- Owner, 10 Nov 2026 (was O1): Main Works carve-out moves to line level, keeping the head contract to about 15 price rows.
- Plan states: the trades list stays out of the filing vocabulary (`data/intake/disciplines.json` stays at 58 entries) so filing is unchanged.

**Not built:**

- T2: line-level `separate:` with "By separate contract: <trade or package>" and about 15 more Main Works lines.
- T4: combining trades. A group holds trades or consultants, never both. Main Works cannot join. The combined RFT prints one section per trade.
- T5: bundles as dismissable Combine prompts.
- T6: Cost Plan lines follow the new trades.
- Later: proposing trades from Profile scope through `builds`.

### 2026-11-11-procurement-invited-firms

Status: built, plan deleted. migration 052, `internal/store/package_invitations.go` (with `CorrectInvitation`) and the `procurement_invite` and `procurement_board` budgets exist.

**Decisions still binding:**

- Owner, 11 Nov 2026: a firm keeps the cell it first took on the row, invited or first received. Rows with no nominations order by first upload. An invited firm that never quotes stays visible as Invited after the award.
- Plan states: a nomination is never priced, compared or awarded. There is no fuzzy firm matching ("Smith Arch" and "Smith Architects Pty Ltd" stay two firms).
- Owner feedback, 11 Nov 2026: PI expiry is not shown on the board's firm cards. A proposal waiting for a package is the table's first row, not a strip.

**Not built:**

- Out of scope: more than three nominations, a "declined to tender" status, and filling nominations from the profile's tenderers detail.

### 2026-11-17-guest-access

Status: built, plan deleted. `guest_grants`, `internal/httpapi/guest.go`, `shares.go`, `ShareDialog.tsx` and `GuestPage.tsx` exist. The security review was done on 18 Nov 2026 per the evidence note.

**Decisions still binding:**

- The link model: a link with no account. A guest is never in `users`, `memberships`, `invites` or `sessions`, because a member session opens every project in the org. Two cookie names exist and only the `/guest` routes read `sitewise_guest`.
- Plan defaults: link life is 30 days for documents and reports and 21 days for an RFP/RFT (the PM sets 1 to 180; package links were later changed by tender D5). Any org member shares and revokes. No response-form workbook in v1, because it is built from the live draft. Quotes after award are refused. Archived projects pause their links. Forwarded links are not locked to one browser. One error sentence covers unknown, expired, revoked and archived links (no oracle).

**Open questions:**

- Owner decisions 1 (link model), 4 (a report link shows every issued version, newest first, never a draft) and 6 (Copy link only, versus SiteWise mailing it) were left to the owner. The plan does not record an answer. The code follows the defaults, and the index records 4 as an agreement.

**Deviations worth keeping:**

- Guest quote limits are 5 per link per hour and 10 per link lifetime, not the plan's 20 per hour.
- A guest quote skips every automatic per-document read (visual identity, register job, notice write, consent read, sheet split). Security review finding 2.
- Duplicate bytes are answered as a receipt and nothing is stored, so a rival's file is not confirmed.

## Tenders

### 2026-11-14-tender-comparison-plan

Status: built, plan deleted. `internal/tender/` (types, ops, reconciler) and `tender_sum_read_cents` in migration 055 exist. AGENTS.md still cites this file as the plan to read, so that citation needs repointing.

**Decisions still binding:**

- Convention, plan states: `testing/rft/` and `data/eval/tender/private/` hold real firms and prices. Never put a firm name or a real price into a tracked file, test, commit message or log line, because the repository is public. Tests use invented names and figures.
- Reserved keys: `tender:not_broken_down` is the system row. `ensureSchedule` and the RFP refresh must leave any `tender:` key alone.
- Old-style (non-tender-read) submissions on the same package must ignore the system row in totals.

**Open questions:**

- Covered in AGENTS.md: the slice 1 gate was not a clean pass, and the answer key is not owner-reviewed.

### 2026-11-14-tender-comparison-slice4

Status: built, plan deleted. `internal/tender/ops.go`, `web/tests/tender-edit.spec.ts` and `ApplyTenderOps` with change-log undo exist.

**Decisions still binding:**

- `check_column` is not in the change log: a batch holding only that returns no change id. An undo cannot put back a checked state or a re-read (plan states).
- `submission_prices` and `submissions` are not captured. They are rebuilt from the lines after every edit and every undo.

### 2026-11-26-tender-management

Status: built, plan deleted. All five slices are built and live (ee4a6b6): migrations 080 to 087, `QueueOutboundSet`, `tender_letters`, `TestTenderJourney`.

**Decisions still binding (owner, 26 Nov 2026):**

- D1: late tenders are a per-package switch, on by default; on means taken, flagged Late and compared. D2: the closing is nominated at Release; the date is optional and the time defaults to 5:00 pm Sydney. D7: figures are held and frozen until closing, by trigger, against PM, chat and Undo; with no closing date nothing is held. D11: delivery is by link, never attachment, with Download all and 200 MB uploads. D9: Sydney time, printed with the zone.
- Recommended defaults taken: D3 (queries on the link page), D4 (an addendum is a one-page notice; the RFT is re-issued only as an addendum's document), D5 (link life from Release to award plus 30 days, then read-only), D6 (no automatic reminders), D8 (a re-issue during a tender also needs an addendum), D10 (the award letter is queued before the unsuccessful notices).
- Built rules worth keeping: no addendum or extension after closing. One award letter per package and one close-out letter per firm, ever. Unsuccessful notices may not name another firm or carry an amount. Register numbers are never reused (`delivery_numbers`). Addendum answers carry a name-guard tick.

**Open questions:**

- D12, to confirm with the owner: an addendum issued after a firm's standing tender reads "issued after this tender" until closing, then "to check".
- A project time zone (later).

**Not built:**

- Emailed queries and tenders (need intake). The Jev addenda-acknowledgement noul (needs an answer key in `data/eval/addenda/`). A firm that tendered without being invited is sent no addendum.

### 2026-11-27-tender-simulation-suite

Status: built, plan deleted. `internal/httpapi/tender_journey_test.go` (including the late-off run), `web/tests/tender-journey.spec.ts`, `testing/synthetic/harness/tender.py`, `score_tender.py` and `ST01-base/tender/` exist.

**Decisions still binding:**

- Plan states: invariants (eight probity rules) are pass or fail; readings are scored as counts, with no blended score. No product code is changed to make a test easier; a step that needs one is a finding.

**Open questions:**

- Findings F55, F59 and F60 are open in `testing/synthetic/FINDINGS.md`. F55: no RFP or RFT can be issued while the knowledge is draft, which is an owner gate. F59: a Free org cannot run one six-firm tender under the send caps. F60: a fee proposal received before Release from an uninvited firm counts as a tender.

**Not built:**

- The `ST02-base` tender scenario (`testing/synthetic/scenarios/ST02-base/` has no `tender/`).

### 2026-11-29-tender-assembly

Status: built, plan deleted. Migrations 095 and 096, `internal/store/tender_assembly.go` and `web/tests/tender-assembly.spec.ts` exist, and the branch's commits are on `main`. AGENTS.md still says "not merged" and cites this plan.

**Decisions still binding (owner, 29 Nov 2026):**

- Each thing has one home: the tender page assembles and sends; the RFP or RFT is only the document's words. The transmittal, closing, questions close, late switch and firms live on the tender. The RFP no longer prints the closing or the questions close, and writes of those settings answer 409 `moved_to_tender`.
- Owner, after reviewing the built page: Procurement is one page (the Tenders tab is gone). New tender sits in the three dots. The Tender page reads Tender, Tenderers, Documents, with no Questions close row (SiteWise's default applies and chat can set it).
- A document on a tender is not a proposal. A tender's own document is commercial only on the PM's kind or a placed submission (F62).
- After Release a link admits only `released_document_ids` and issued addenda's documents.

**Open questions:**

- F55 (marking RFP knowledge reviewed) is owner-only.

**Deviations worth keeping:**

- The status words are Draft, Ready, Out to tender, Closed, Awarded; "issued" now means a tender document is chosen. Starting a tender that creates a new package waits for a click in chat, because packages have no capture trigger. A document Jev filed as commercial stays commercial until the PM corrects its kind.

## RFP

### 2026-10-09-consultant-rfp-build

Status: built, plan deleted. It is built: `internal/rfp`, `knowledge/rfp/*.yaml` (18 consultant disciplines plus trades), `data/eval/rfp/answer-keys/` and migration `021l_report_settings.sql`.

**Decisions still binding:**

- O1 (owner, 9 Oct 2026): the consultant RFP limit is three pages. Text is never shrunk below the minimum and scope is never dropped to fit.
- The RFP path has no Jev call. Every driver is a saved fact or an RFP setting (plan §2.10).
- Three-valued drivers (plan states):
  - An unknown becomes a decision or a printed assumption, never a silent "no".
  - An unverified statutory threshold may only raise a decision (`suggest:`). It never selects scope (`when:`).
- Plan recommendations O3 to O9:
  - O3: blank client allowances block issue.
  - O4: the discipline comes from `discipline_id`; a title only suggests one.
  - O5: regulated-design applicability is the user's recorded decision, never decided by class alone.
  - O6: an unsupported pathway (REF, modification, planning proposal) blocks issue.
  - O8: client defaults are never presented as market rates or statute.
- Issue is blocked while a discipline file is `status: draft`. Only the owner flips a file to `reviewed`.

**Open questions:**

- O7: the owner sets a review-time target after seeing the Phase A examples.
- O9: one project-level source for facts shared across RFPs is deferred to a later plan.

**Deviations worth keeping:**

- The appointment is one setting, `boundary:range`, so a range is never half-saved.
- When a shared module's activation is unknown, its rows are left out with an advisory check, unless the module says `ask`.
- Consultant RFP PDFs omit the citation list; it stays in the issue record.

**Not built:**

- Owner sign-off of the Phase A content, the 12 answer keys (`reviewed: false`), the task 7 source-fidelity comparison, and the flip of each discipline to `reviewed`. Every `knowledge/rfp` file is still draft.

### 2026-10-10-rfp-page-one-design

Status: built, plan deleted. It was built on branch `rfp/page-one` (the plan's "As built" section) and later refined by the RFP terms and table work.

**Decisions still binding:**

- Owner, 10 Oct 2026: page one is the project, the same on every RFP. Project facts edited in the RFP write to their home in the Profile (owner decision D1, `internal/rfp/homes.go`).
- Site conditions stay on page one, each printed with its answer (owner choice).

**Deviations worth keeping:**

- To hold three pages, conditions print as one line per answer state, not as a table.
- Heritage and existing building print as conditions, not grid rows.
- Scope-decision flags never print as conditions.

### 2026-10-11-consultant-audit-trade-rft-plan

Status: built, plan deleted. Its trade direction is superseded by the trades that were built (`knowledge/rfp/trade-*.yaml`, including formwork and steel fixing). The `docs/rft-library` per-trade ledger pilot was not followed; only `master-list.md` exists.

**Decisions still binding:**

- Formwork and steel fixing stay separate packages even when one contractor prices both (plan states).
- Trade RFT research leaves rates, productivity, quantities and commercial periods unfilled rather than inventing norms (plan states).

**Not built:**

- No dedicated consultant RFP template for façade, heritage or archaeology. The recommended next consultant work was these three, then acoustic, ESD/BASIX and waterproofing.
- 30 consultant filing labels have no dedicated template (a `consultant-general.yaml` exists).
- Open question: should heritage split into built heritage, historical archaeology and Aboriginal cultural heritage?

### 2026-10-13-house-rfp-brief

Status: built, plan deleted. It is built: migration `021r_package_engaged_by.sql`, plus `internal/rfp/house_test.go` and `house_certifier_test.go`.

**Decisions still binding:**

- Owner, 13 Oct 2026:
  - The construction budget is printed in the architect RFP by default.
  - A house uses the shared client default insurance limits (unverified).
  - Who engages each other consultant is a question for each package.
  - A Class 1 house gets one documentation set.
  - Who lodges the planning application (architect or owner) is a question. The certifier never lodges a CDC.
- A stated budget never overrides the cost plan (plan states).

**Not built:**

- Over-suggestion of consultants for a CDC house was left out of scope.
- The 103 planning questions shown for a house in the Profile (a separate relevance defect) were left out of scope.

### 2026-11-07-combined-engagements-slice2

Status: built, plan deleted. merged at a9b0f2b. The group RFP is built, and `RfpStages` on the group follows in slice 4.

**Decisions still binding:**

- Plan states (owner decision 2 of the design): the group fee schedule asks for a sum per discipline and allows a stage to be priced as one combined amount.
- Plan states: an item one member's template gives to another member's discipline is shown once, under the discipline that does it, marked "within this engagement", and never dropped.
- Plan states: uncombining keeps every member's report unchanged. An RFP issued before combining stays in history.

### 2026-11-07-rfp-role-purpose

Status: built, plan deleted. the role order is built, and `internal/rfp/sections.go:268` records that the owner removed the Design team table.

**Decisions still binding:**

- Owner direction, 7 Nov 2026: every role reads Purpose, Duties, Fit for purpose by building type, then Boundary. A fit sentence that names an instrument is NSW only and marked not verified.
- Owner, 7 Nov 2026: the Design team table is removed from every RFP, and the consultant team lives on the Profile. `design_team: true` is still in `architecture.yaml` and `town-planning.yaml`, but no table prints.

## Program

### 2026-10-18-program

Status: built, plan deleted. `internal/program/`, `internal/programread/`, `cmd/program-eval/`, migrations 035 to 040 and the `program_*` budgets are all in the tree.

**Decisions still binding:**

- Owner, 19 Oct 2026 (WP-P0): the approval pathway is the existing Profile condition `planning` and the procurement route is the existing condition `procurement_route`. No duplicate planning keys. `excavation_volume` waits until a reviewed `per_unit` row needs it (Q1).
- Q2: dragging a bar later sets `snet`. Dragging it earlier lowers or removes `snet` and never breaks a link.
- Q3: the R7 reading is its own job, `proposal_program`, with version `proposal-program-1`. `proposal-1` stays unchanged.
- Q5: the `other` catalogue stage is approved. A user may later set the real catalogue stage of a stage they made.
- Owner, 3 Nov 2026: a pending review change only lights Update program with a count. No banner opens by itself and no date moves. Every change is raised, with no size cut-off.
- Owner, 21 Oct 2026: library content may be drafted from general industry knowledge by a research agent, cited to `docs/research/`, and kept `status: draft` until the owner reviews it.
- Owner direction, 25 Oct 2026: a program opens complete. Packages add no program rows, and consultants follow the stage's own activities. A blank GFA is taken as 250 m². An uncovered activity takes `du.activity-default`. Assumed durations show "≈". The default duration rows are `status: reviewed` on the owner's direction; fragments stay draft. `2026-11-12-program-outline.md` (outside this slice) amends this.

**Open questions:**

- Q4 (the three starting project types), Q6 (calendar sources; `calendars.yaml` is still `calendars: []`) and Q7 (time–cost parameter sets) were all deferred to WP-P15.
- Q8: the program budgets are still marked "proposed" in `bench/budgets.json`, waiting for the owner's sign-off.

**Deviations worth keeping:**

- There is no construction synonym list, so label matching normalises without synonyms. No gold sets exist, so `program_row`, `program_stage_weeks` and `hold_point_release` ship uncalibrated and their answers stay blank (`data/program/thresholds.json` has no questions).
- A program with no start date counts working days from Monday 2001-01-01.
- The chart's x axis counts working days, so weekends take no width.
- The RFP fee table comes from the discipline's stage list, not from package stages.

**Not built:**

- Hold points: the authored `hold_point.before/after` values are free text, not system ids, so generation inserts none. No `release` question is authored.
- WP-P15 library content: calendars, the time–cost model and owner review of the fragments.

### 2026-11-07-common-project-stages

Status: built, plan deleted. `knowledge/works/stages.yaml` holds the seven stages, with migration 047 and `internal/program/common_stages_test.go`.

**Decisions still binding:**

- Owner, 7 Nov 2026: every consultant RFP, the Program and the Cost Plan use the same seven stages in order. Stage 7 is Delivery, not Contract administration. A discipline leaves out a stage it has no work in.
- Owner, 7 Nov 2026: design and construct keeps Design development before the tender (to about 70 to 80%), then design finalisation under the contractor. Interiors fold into Design development.
- Owner, 7 Nov 2026: existing projects are test data. Migration 047 re-points ids only so they do not error, and draft RFP choices saved under old stage keys are dropped.
- Plan states: issued RFP versions, priced cells, awards, cost lines and invoices keep their old stage keys.

**Open questions:**

- §7 Q1, whether services concept goes to Schematic design while landscape, access and cost concept go to Brief and concept, was built as proposed. No owner answer is recorded.

**Not built:**

- The D&C, ECI and managing-contractor "Design development" activity has no sourced duration and takes the default until the owner gives one.
- Out of scope: linking award lines to a project stage for cashflow.

### 2026-11-12-program-outline

Status: built, plan deleted. `GenInput.Outline` in `internal/program/generate.go`, `fallback_for` in `knowledge/program/fragments.yaml` and `internal/knowledge/program.go`.

**Decisions still binding:**

- Owner, 12 Nov 2026: when the NCC class is unknown, use a generic set of activities that ignores the class (Class 1a library lengths, marked assumed). A first program is 20 to 30 rows, stages included. Update program stays visible. The chart opens fitted to the program's full extent. The aim is "80 percent right with a logical stage flow the user edits".
- Owner, same day: pressing Update program is the user committing to every update. No review panel and no Adopt/Keep. It applies the whole difference in one version-pinned batch with one undo. Accept proposed values now offers only readings from a dropped program file.
- Construction length, first match: the user's value, an accepted reading, the Profile's construction duration, then the library trade chain's span. Nothing new is invented.

**Not built:**

- The detailed generation (`Outline` false) is kept and tested for a later "break Delivery into trades" action. That action is not built.

## Specifications

### 2026-10-13-residential-specification-schema

Status: not finished; the plan is kept at `docs/plans/2026-10-13-residential-specification-schema.md`. It is superseded by the 14 Oct general plan, which is still in flight (KEEP below). That plan names this one's 38-section Newham gap analysis as supporting evidence. Moving that analysis to `docs/evidence/` would settle it.

**Decisions still binding:**

- A builder's exclusion never removes the building's requirement. A PC heading never creates a zero allowance or a price (plan states).
- Unassigned finish schemes are alternatives, never the installed specification (plan states).
- The private `Newham Kit/Specification.pdf` must be registered separately from the existing `newham-spec` DOCX, which has a different hash (plan states).

**Open questions:**

- The whole document is marked "proposed direction, for owner review".

### 2026-10-14-coordinated-specification-workspace

Status: built, plan deleted. It is implemented (migrations 022 to 029, evidence `docs/evidence/2026-10-14-coordinated-specification-implementation.md`). AGENTS.md cites it as the Specifications note.

**Decisions still binding:**

- Coverage (managed here, covered externally, partial, not applicable) is the user's decision, never inferred from an upload (plan states).
- Confirming a reading does not select a product or transfer maintenance. A newer upload never automatically becomes the authority (plan states).
- Issue freezes the rows. A later document revision flags live references for review without rewriting what was issued (plan states).

### 2026-10-14-project-specification-schema

Status: not finished; the plan is kept at `docs/plans/2026-10-14-project-specification-schema.md`. Only the first vertical slice exists. Specifications is off the nav until it is ready, and the evidence note's "Remaining target work" lists six open items.

**Decisions still binding:**

- The owner authorised implementation on 14 Oct 2026.
- Importing a document and authoring directly are equal routes into the same records. Direct entry needs no document or consultant (plan states).
- Determinants answer only rule- or scope-driving questions. Colours, SKUs and finishes never become determinants or global defaults (plan states).
- A product sheet, quote or source claim is never verified compliance. Choosing a product does not accept a contract (plan states).

**Not built:**

- Slices 2 to 5 in full:
  - room/zone hierarchy and multi-source reconciliation;
  - schemes, assemblies, ordered coatings and conditional alternatives;
  - structured quotes;
  - visual schedules, room and work-section views, and revision comparison;
  - Profiler summaries and RFP/RFT projections;
  - calibrated import evaluation on both private golden PDFs.

## Register

### 2026-11-17-consent-conditions

Status: built, plan deleted. `internal/consent/` (split, read, key), `cmd/consent-eval`, `internal/program/consent.go` (`SourceConsent`, `consent_gate_open`) and `ops_consent.go` exist.

**Decisions still binding (plan defaults, decisions 1 to 8; decision 9 is the owner's via the index):**

- `condition` is its own kind, not `approval`. A notice is read automatically after filing when Go recognises it as a Statutory Instrument, with Read conditions for anything else. There is one hold point per gate, at most five, shown in the outline program too. There is no hold point for during-works, ongoing or throughout conditions. The RFP line is a scope line at the gate's stage, not a returnable. Only the PM marks a condition satisfied. Version 1 covers NSW development consents and s4.55 modifications. Money stays as the council's text.
- Notices over 600 conditions are refused. Condition text is kept up to 12,000 characters, and Jev sees the first 3,500.

**Open questions:**

- The answer key (`data/eval/consent/private/`) needs the owner's review. No Jev pick goes green until then.

**Not built:**

- Out of scope and still absent: approvals other than consents (s138, Sydney Water, CDCs), contributions or bonds into the Cost Plan, guest evidence uploads.

### 2026-11-17-rfis-review-comments

Status: built, plan deleted. Migration 066, `delivery_readings`, `internal/delivery/due.go`, the `register` job and `data/eval/register/answers.json` exist. The register later moved to Correspondence › Register.

**Decisions still binding (plan defaults 2 to 7):**

- RFI response time defaults to five working days, shown as typical, on the Program's calendar (Monday to Friday with no program). Jev answer suggestions stay hidden until the key and cut-off are approved; rule matches show from day one. LLM drafting is in chat only. Amended 5 December 2026 (section `2026-12-05-document-comments`): "with no register button" no longer holds. A Draft link sits beside a reply box and at the Send dialog's cover note, and is only a shortcut that sends a chat message; no screen handler reaches the model. RFI numbering runs RFI-001 per project and is never reused, with the sender's number shown as "Ref". An answered RFI stays open until the PM closes it.
- One table for unlike kinds: a kind's extra field goes in the detail strip first, and a seventh column needs "a reason stronger than one kind's convenience".

**Open questions:**

- The answer key for Question A must be owner-reviewed and needs at least 60 documents. The cut-off file (`data/register/thresholds.json`) does not exist.

**Not built:**

- Deferred: review comments by sheet import or a Jev call per comment, labelling Main Works exclusions by system, child systems, an RFI PDF form. Comments marked on a PDF were built 5 December 2026 (section `2026-12-05-document-comments`), with no Jev call.

### 2026-11-23-correspondence-between-parties

Status: not finished; the plan is kept at `docs/plans/2026-11-23-correspondence-between-parties.md`. Slices 1 and 2 plus the 25 Nov raised-by-us and Correspondence nav are built. Slices 3 to 5 (outside people, partners, list views and export) are not built, and the plan holds the owner's direction for them.

**Decisions still binding:**

- Owner decisions 1 to 35, 23 Nov 2026, are the direction for slices 3 to 5. Among them: SiteWise is the record, never run beside Procore. Outsiders get their own account and organisation and are never members of the host's org. A partner is whole-project or register-level. A party keeps read-only access and export for good. No contract register, and terms are optional. Handing a project to a D&C contractor is a partner grant, not a transfer of the host.
- Peer review answers, accepted 23 Nov 2026: decision 17 is narrowed, so a claim lapsed under a verified Security of Payment row still counts at the claimed amount. The agreed completion date is its own term, never `proj.target_completion`. Notification mail goes as account mail (the `SendTeamInvite` path), not through `queueOutbound`. No clause numbers on screen until the owner reads AS 4902.
- Answered open questions 1 to 9 (who settles, reassigning, deleting a project with parties, one firm with many organisations, the first link, reply defaults, claims as register rows, Free plan caps, a party's "what is due").

**Open questions:**

- Assumptions for the owner to confirm (section 15). Weather and wet-day allowances. Separable portions. A linked project per side. A true change of owner. What a principal may see of an assessment before issue. A lawyer to confirm that lodging in SiteWise counts as service.

**Not built:**

- Built 2 December 2026 from `docs/plans/2026-12-02-correspondence-remaining-slices.md` (evidence `docs/evidence/2026-12-02-correspondence-remaining-slices.md`): responses and results on every item, instructions and variation claims, the approval limit, pre-filled raising and "another like", the type list as data, Send for any raised item, grouping, last activity, one-item PDF export, outside people (off unless `SITEWISE_PARTIES=1`) and partners at two levels for the register only.
- Departures from the direction, each in that plan's section 3: a response is its own table, not `mail_messages`; signing in takes a second emailed link rather than one click; a whole-project partner reads the register and responses only, because "everything the host sees" and "no member route crosses organisations" cannot both hold (the owner's choice).
- Still not built: Cost Plan variations and progress claims as rows in the one list; a party's attachments; a party lodging a progress claim (decision 30); documents, Cost Plan, Procurement, Program and Report for a partner; an emailed reply to a notice landing on the item; joining one firm's people into one organisation; the builder's own time bar for lodging; wet-day allowances; separable portions.

## Mail

### 2026-11-14-email-intake

Status: not finished; the plan is kept at `docs/plans/2026-11-14-email-intake.md`. The code is built (`internal/mailin`, the mail tables, `MailIn.tsx`), but Task 0 (Mailgun behaviour check) and Task 11 (go-live) have never run, and AGENTS.md tells readers to start with this plan's "Task 0 findings" section.

**Decisions still binding:**

- Owner, 14 Nov 2026: one address per project, created with the project. Owner, 20 Nov 2026: the address is the project's name (migration 078, `store.MailLocalBase`). This supersedes the build's random `p-` address.
- Security review, 19 Nov 2026: no sender-written header is trusted (SPF and `X-Mailgun-*` included). A sender is authenticated only by a DKIM signature verified in Go over the raw message and aligned with the From domain. Anything else is held as "Could not confirm the sender".

**Open questions:**

- Task 0 findings 1 to 7 are all unobserved: `body-mime` on the mime route; whether the raw bytes are exact enough for DKIM; whether `body-plain` is filled on HTML-only mail; the largest message; how `recipient` is written for Bcc; whether a retry reuses its signature; field order in the multipart post; whether `X-Mailgun-Sflag` is present in `body-mime`; which headers Gmail and Microsoft 365 sign. Each finding maps to one `mailin` function.
- Go-live gate (Task 11): a Caddy rule limiting `/api/mail/inbound*` to Mailgun's source ranges; a signing key used only for this webhook; MX records; spam filtering on.

**Deviations worth keeping:**

- Every refusal answers the same 406. Every signed token is recorded (`mail_webhook_tokens`) to stop replay with a different body. Held reason `busy` applies past 60 filed messages per project per hour. The plan limit is checked once before recording, and a message never goes from filed back to held.

**Not built:**

- A Jev question for the kind of email (needs about 50 real emails). Message bodies as profile evidence. An outside-sender allow-list. Unpacking an attached message. Keeping the `.eml`. A receipt to the sender. The bench binary was not extended.

### 2026-11-17-correspondence-transmittals

Status: built, plan deleted. `internal/correspondence/` (mime, send, notice), `internal/httpapi/transmittals.go` and `SendDialog` exist. Task 8 is not built.

**Decisions still binding (plan defaults, the index's decisions 1 and 2):**

- Outside senders: file an authenticated message that replies to one SiteWise sent for this project, or that comes from a linked firm's exact address. A domain match links a firm but never admits it.
- From address: "Org name via SiteWise" at the project's address, with Reply-To the PM and the project address and Cc the PM. Fallback: `SITEWISE_MAIL_FROM`.
- One TR series per project for sent mail, never reused; received mail is unnumbered. Send cap: 100 messages and 500 recipients per org per day, and the sender's email must be confirmed. A member's copy is Out; "Fwd:"/"FW:" is In from the original sender.
- Contract time bars were cut (copyrighted forms, amended by special conditions). "Holds revision B" means sent, never "has".

**Open questions:**

- Whether an RFT sent by transmittal to an invited firm also gives that firm a package link. The plan's recommendation is no, until the owner decides.
- The notice pick stays hidden until the owner approves a cut-off. `data/mail/thresholds.json` does not exist, and `data/eval/notice/` holds only a README.

**Not built:**

- Task 8: links for sends over 10 MB (no `sent_as`). Sends over 10 MB are refused with the size.
- A failed-delivery (bounce) webhook. "Sent" means only that the mail service accepted it.
- The owner's live check: a real transmittal, a reply, and a supersession.

### 2026-12-05-messages-as-mail

Status: built 5 December 2026, lane B with one read added in Go; the design is `docs/design/2026-12-05-messages-as-mail.md`. The owner asked for Messages to move closer to Gmail's layout, not pixel for pixel, and gave a standing go-ahead while away; the choices are mine, against the owner's table rules, and open to change.

**What was decided:**

- One row per conversation (`thread_id`), newest activity first, at 32 px: the people ("me" for the team, a linked firm's name, else the address, never a name the sender wrote), the count, marks in words before the subject (Held, its reason on hover and read out; Not sent; Sending; Jev's pick only past the approved cut-off), the first message's subject with a grey preview of the newest's words, a paper clip, the package as grey words, the date. Pure rules in `web/src/mailThreads.ts`, tested in `mailThreads.test.ts`.
- One bar above: All · Received · Sent · Held (Held only when some is held), a search over what the row shows (people, subjects, previews, package, firm, TR numbers), and the project's address with Copy. New message is the view's one primary action (Send opened empty); New address… is in the three dots.
- A row drills in as a register row does: the breadcrumb back, "‹ n of m ›", Reply as the primary action, the thread oldest first with the newest open and the rest folded to one line. Files are tiles that open in the viewer; a received message's own words (part 0, Markdown) are never listed as a file. Forward is Send opened with "Fwd:", the message's filed files and the original quoted in the note, cut under Send's 10,000-byte limit.
- The message's acts (package, Add to register, Record EOT claim or Notice of delay, Read as progress claim…, Add variation…, Not one, Accept, Discard, Retry) moved from the row into the reading view. Cut: the In/Out and No. columns, the row's package dropdown, the "Replied" mark and the inline strip.
- Go adds `snippet` to the list read: `left(m.body, 300)` in the same query, folded to one line and cut to 160 characters (`store.mailSnippet`). Budget: the existing `mail_read` row. Nothing calls Jev or the model.
- Chat is unchanged: its `view` moves still name message ids; select and show only mark the conversations holding them, and open opens the conversation with that message unfolded. Reply, Forward and New message are all Send; no new operation or route.

**Not built:** read and unread (needs a per-person record), stars, labels other than the package, search inside bodies on the server.

### 2026-12-05-document-comments

Status: built 5 December 2026 from `docs/plans/2026-12-05-document-comments.md`, Slices 1 to 6 (lanes A, B and C), on local `main` (commits `a996908` to `90d7e82`), not deployed. The plan is kept until the owner has used it. Evidence: `docs/evidence/2026-12-05-document-comments.md`. Migration 104, `internal/markup`, `internal/store/document_marks.go`, `internal/store/document_marks_send.go`, `internal/httpapi/document_marks.go`, `ops_marks.go`, `transmittal_comments.go`, `chat_register_item.go`, `web/src/PdfView.tsx` and `web/src/marks/` exist.

**Decisions still binding (owner, 5 December 2026, in conversation):**

- The consultant gets the drawing itself with the marks on it. No separate comment sheet.
- No status codes. The cover note is the PM's own words.
- Send offers "Commented sheets only" (the default) or "Entire pack".
- A small pen set, not a Bluebeam. No DWG or DXF viewing.
- A kept summary is not a correspondence type.
- Chat drafts the cover note and a reply to a register item on request.

**Decisions still binding (engineering, plan section 2):**

- One record. A comment, a drawn shape and a kept summary are all rows of one table, `document_marks` (migration 104). A general comment has no page. Numbers run per document, 1 upwards, for marks with words; `document_mark_numbers` holds the highest given per document and has no capture trigger, so Undo never brings a number back into use. Every write is captured for Undo in the change log's new area `documents`.
- A review is a transmittal. No new register kind and no review table. A sent mark points at its `mail_messages` row and is frozen from then by trigger (`protect_document_mark`): only the report flag, the close (for Slice 7) and the row's own bookkeeping move, and it is deleted only with its document, project or organisation.
- No Notes tab. Flagged comments reach the project report as one table, `notes` ("Comments on documents", columns Document and Note, key `note:<mark id>`), in section 06 Design management between the design table and the surveys table. The table is left out when it has no rows, so a report with nothing flagged prints as before.
- One door for sending. There is no new row-menu item: the existing Send… offers the comments when a listed document has unsent ones. `POST /projects/{id}/transmittals` takes `comments` (`"marked"` or `"pack"`) and `track`. The marks drawn are frozen by id and version in the transaction that queues the message (`store.ErrMarksMoved`: a mark that moved refuses the send with 409). Every refusal freezes nothing and keeps no copy.
- The original file is never changed. A marked-up copy is a new blob made at Send by `internal/markup`: PDFium's page editing through `go-pdfium`, already in the build, with the marks added as page objects so the drawing underneath stays vector. No new Go dependency.
- PDF.js draws the pages (`pdfjs-dist` 6.5.438, Mozilla, Apache-2.0, pinned exactly and loaded on demand). Reason: the browser's own viewer tells the page neither its scroll position nor its scale, so nothing can be drawn over it. Its worker, standard fonts, cmaps and JavaScript image decoders are served from SiteWise's own origin; the CSP is unchanged and WebAssembly is off. The browser's own frame is the fallback when PDF.js cannot open a file, a password-protected one included, and the fallback takes no marks.
- Drafting is a chat turn. A Draft link beside a register item's reply box and at the Send dialog's cover note, and Ask SiteWise… on a document, send a chat message exactly as if the PM typed it (`askChat` in `web/src/chatBrief.ts`), or for Ask SiteWise place "Summarise this document." in the input, selected. No screen handler reaches the model; `TestOnlyChatReachesTheModel` is unchanged. This amends `2026-11-17-rfis-review-comments` ("LLM drafting is in chat only, with no register button"): the link exists and is only a shortcut to chat.
- The model never decides an outcome. A drafted reply or cover note is body text only: it never grants days, approves an amount, or states a result, a date or a figure it did not read (`knowledge/chat/system.md`, "# Summaries and drafts"). The PM edits and presses Record reply or Send.
- Sending is the PM's press: the Send button, or chat's `mail.send` press card, which gains `comments` and `track`, lists each marked document ("CC-A-144 Rev A: 3 comments") and the choice, and carries the id and version of every mark it will freeze unseen, so a comment added, removed or changed after the card was made refuses the press.
- Chat cannot draw. It reads comments (read area `comments`), and adds words, flags and removes them with Undo (`documents.comment`, `documents.comment_edit`, `documents.comment_remove`). The `comments` area is deliberately not one of Jev's read-ahead places: adding one would change Jev's request and void the fitted cut-off (`notPlaces` in `chat_pick_internal_test.go`).
- Chat reads one register item's words (`read area=delivery` with `item`): title, words, who raised it, each response and its documents. The read counts as outside text unless the host raised the item, and also whenever a response from another party or a filed document's title is listed. `respond` joined the `view` tool's dialogs.
- Neither Jev nor the LLM is called by the viewer, the marks' reads and writes, the copy, the send or the report table. Ask SiteWise only fills the chat input.

**Where the code departs from the plan:**

- In a narrow viewer the page and the comments column split the height, so the whole sheet stays in view. The plan had the column go over the page, as Filing does.
- The Comment button counts every comment with words, sent ones included; the documents row counts unsent ones with a place on a page only (6 December 2026).
- Undo and redo in comment mode cover create, delete, move and edit within the session. Redo is by keys only (Ctrl+Shift+Z or Ctrl+Y); there is no redo button. Undo after a delete brings the comment back under a new number.
- Comment mode stays on when the arrows step to the next document, so a set is reviewed without pressing Comment on each sheet. Hide comments is in the three dots only when the document has marks.
- A mark's line width and text size come from the zoom at which it is made and are saved with it, so the screen and the copy agree. A comment's shape may now carry its line width.
- The copy sets words in Go Regular (`golang.org/x/image/font/gofont/goregular`); a character the font lacks prints as "?". A page PDFium cannot write falls back to gopdf's page import, then to a 150 dpi image of the page (no longer vector). A file PDFium cannot open is refused with "SiteWise could not mark up <file>; send the original and your comments separately."
- A copy's message part carries no `document_id`, so Messages opens the copy itself, not the filed document.
- A comment with no place (a general comment, or one on a page with shape `{}`, the only kind chat makes) is not drawn, not sent and not frozen (changed 6 December 2026, below). The cover note's draft carries its words.
- `comments` or `track` with a clarification to one firm is refused, and so is `track` with an RFI (an RFI is tracked in the Register already); the Send dialog hides the tick on an RFI's send.
- To is filled from the sender of the message the document arrived on, else the firm of its first submission that has an email, else blank.
- The Send dialog's Draft link shows only while the note is empty, the model is on, and the comments group is shown with "With my comments" ticked.
- The report table's period is the executive summary's rule: comments flagged after the last issue's date, or every flagged comment on a first report.
- Ask SiteWise… shows for a filed, unsealed document only, and only when the org's model is on.
- Known limits: a copy of marked pages only drops an owner-restricted PDF's restrictions, and the file's permission bits are not checked. Copies share filing's single PDFium worker, so a send can make filing wait, at most for one send's 2 minutes (below). There is a small window between the press card's check and the route building the copies; the version check at freeze still catches a moved mark. Chat's done line does not mention a tracking letter that failed to be raised (the route's answer does).

**After an independent review, 6 December 2026** (lanes A and C):

- One send could hold the shared PDFium worker and a lot of memory. Now a document's unsent pen strokes hold at most 200,000 points (`store.MarkPenPointsMax`, checked under the write's lock when a pen mark is made or its shape changed); one send draws copies at a time in the process (`commentGate`, taken before the marks and originals are read); the whole of it, the wait included, runs under a 2 minute deadline that `markup.Build` honours between documents, between pages and every 64 objects within a page, and is refused past it with 503 and nothing frozen; originals drawn on are at most 64 MB each and 256 MB a send, and a pack already over Send's 10 MB is refused in Send's words, all from the recorded sizes before any file is read; a page that would pass the flatten fallback's pixel cap even at 50 dpi is refused as "cannot mark up" instead of rendered.
- Changing a placed comment's words without its shape (chat's `documents.comment_edit`, a PATCH of body alone) left the old words on the page and in the copy. `store.EditMark` now breaks the new words into lines in Go (as wide in characters as the widest line was, at least 16; the PM's breaks kept; a long word broken) and moves the block only as far as it must to stay on the page (0.6 size a character). At create and edit a placed comment's lines must hold its words, spaces aside (U+FFFD and characters outside the BMP aside too, since the screen breaks a long word by UTF-16 unit); the screen's side is pinned by a vitest.
- General comments were frozen as sent although their words never went out. Decision: Send carries and freezes only what is drawn on a page (`DocumentMark.Drawn`, used by `store.MarksToSend`, the send, the press card and its seal, and the documents list's `unsent_comments`). A comment with no place stays the PM's own note: never sealed, never shown as sent, and not counted. A document with only such comments is left out of commented sheets and goes as filed in a pack. Chat's `comments` read marks such a comment "not drawn, so not sent", and the cover note carries its words. The column's Send comments… shows only while a comment drawn on a page is unsent.
- Chat's recipient check took the origin of every listed document as already on the record; now only the origin of a document whose marks the send carries (and Go's own To suggestion takes the same documents).
- The report's "Comments on documents" table could name a tender sealed until closing; it now leaves such a document out, as the other reads do.
- A register item read from chat counted as outside text only when its words were printed; now whenever the host did not raise it (its title, From, reference and a condition's heading are another party's too).
- `isEvalSupported: false` was asked for at PDF.js's `getDocument`; the pinned 6.5.438 has dropped that option and holds no `eval` or `new Function`, so there is nothing to pass.

**Open questions:**

- Whether the two colours and six tools are the right set, after the owner has used them.
- Whether "Track a reply in the Register" should be on by default for a review.
- Whether the report table belongs under 06 Design management or needs its own place.
- Whether a copy of an owner-restricted PDF should be refused.
- The offline chat-eval cases `cm1` to `cm3` are draft and not owner-reviewed. Nothing was run against the live model, so the quality of a real drafted reply, cover note or summary is not measured.

**The last slice (plan section 11), built:**

- The next revision. In comment mode, a document that supersedes one with sent comments lists them under one fold, "From Rev A", each with a tick to close or reopen it (`closed_at`, through the existing PATCH route with `closed` sent alone, and chat's `documents.comment_close` with Undo). Only a sent comment can be closed. Clicking a line opens the earlier revision at that comment; nothing is copied or drawn on the new page. Only the revision immediately before is listed.
- Snip. A seventh tool (key S) copies a dragged region, with its marks, to the clipboard as a PNG; a region that would come out small is drawn again sharp at about 1,600 px. It saves no mark. A note at the region offers "Add to report" for about six seconds, which uploads the image and adds a row of the PM's own under 06 Design management, making the project report first if there is none.
- A To that Go filled in for Send is a suggestion (`to_suggested`) and never replaces a To the PM typed.

**After the owner's review of the viewer, 6 December 2026** (lane B):

- Filing left the header's row: it is the first item in the viewer's three dots ("Filing", ticked while its pane is open, with "N to check" beside it), and a small amber dot on the three dots says there is something to check. The Comment button stays.
- A comment has three widths and three text sizes, picked from one button at the foot of the pen set that opens a small flyout beside it (it shows while the Comment tool is on, a comment is being typed, or a comment is chosen). Widths break the words at 12, 22 (as before) or 34 text sizes; sizes are 0.7, 1 or 1.4 of the zoom's own (`textSize`), never below 4 pt. A pick applies to the comment being typed or the comment chosen (one edit, with Undo) and is kept for new comments in `localStorage` (`sitewise.comment.style.v1`). No handles. The comment's shape gains two optional numbers, `wrap` (text sizes, 4 to 80) and `scale` (0.25 to 4), checked in both `store.checkMark` and `markup.parseShape`; they only let the screen show and keep the pick when the words are typed again. The page and the copy still draw the saved lines at the saved size, so nothing in the copy changed for a comment, and a sent comment cannot change. No migration.
- The freehand Pen left the pen set; Polygon (key P) took its place. A click puts each corner, Shift keeps an edge to 45 degrees, Backspace takes the last corner back, and a click on the first corner, a double-click or Enter closes it; Escape cancels. It is saved as kind `line` whose last point is its first (no new kind, no migration), and both the screen (`polylinePath`) and the copy (`markup.polyline`) close such a path instead of drawing back to the start. A pen mark made before still shows, moves, deletes and sends as it did, and the server still takes kind `pen`.

**Not built:**

- From the last slice: a chain of revisions is not walked (only the one before); the earlier revision's comments load only in comment mode; Snip was checked in Chromium only, and its fallback to screen pixels is not tested.
- Plan section 12: measuring and scale, take-off, layers, stamps, overlaying two revisions, several people marking at once, DWG and DXF viewing, a consultant replying on the drawing, marks on files that are not PDFs, find within a document, Range requests on the file route, lifting a comment into an RFP or RFT by a button.
- PDF form fields are drawn, not editable.

## Report

### 2026-11-17-monthly-report

Status: built, plan deleted. Superseded by `2026-11-26-project-report-golden-format.md` (template version 2, built), which reuses this plan's engine. The `monthly` kind, `reports.Attention` and `report_monthly.go` exist.

**Decisions still binding (plan defaults; decision 11 is the owner's):**

- Decision 11, the money an outside reader sees: the client's own figures in full (contingency included) and each awarded firm's contract sum, never an unawarded firm's price. The internal-budget checkbox is hidden for this kind.
- "High risk": no ranking. Needs attention lists explicit states only. Status words are computed only where the rule is exact.
- Decision 12: the PMP stays untouched, and no screen opens it. Revisit after three issued project reports.
- The report reads Remaining from the invoice ledger (as the grid does), never from `costs.Derived.Remaining`.

**Deviations worth keeping:**

- Decision 3 (four pages) and the paragraph comments were reversed by the golden-format plan.

### 2026-11-26-project-report-golden-format

Status: built, plan deleted. Slices 0 to 6 are built: `internal/reports/golden.go`, migration 094 (`report_rows`, `report_images`, period), `web/src/ReportTable.tsx`.

**Decisions still binding (section 12 recommendations, taken as the owner's on 28 Nov 2026):**

- A PM may type over a SiteWise figure. It is marked theirs and re-checked when the record moves, and it holds issue until kept or replaced. It is never written back to the record.
- The screen keeps the app's origin colours, and only the PDF and Word file use the golden's blue, grey, green and yellow. Carried text is black, and grey italic is only for placeholders and TBD.
- There is no page limit for this report (this reverses the four-page rule). Today's eight sections are review lists on screen, never issued.
- Placeholder lists come from the golden and are draft, editable per project. Fund source on a variation is a report cell. Revisions are "Issue N", renameable. "Prepared by" is typed once and carried. The title is "Project report". Dropped images are stored with the report, never filed and never read by Jev.
- The code kind stays `monthly`, and the word "month" never appears where a user reads.

**Open questions:**

- Q1, EOT days, calendar or working: the golden counts working days and the register counts calendar days. The recommendation is an optional project term; it is not built.
- Q2: one agreed completion date per project. Per-contract dates are report cells until the correspondence plan's later slices.
- Q10: the disclaimer wording is to come from the owner. Until then the block prints nothing.
- The template stays `status: draft` until the owner reviews it.

**Deviations worth keeping:**

- Placeholder lists live in Go (`golden.go`), not the template. Section 06 does not count documents per system, because filings carry a discipline, not a system. Word shows an image's caption, not the picture. The page count is not shown after Update.

**Not built:**

- A golden-size bench fixture (20 pages, 8 images). A page of a filed PDF used as an image.

## Chat

### 2026-11-14-change-log-undo-operations

Status: built, plan deleted. Tasks 1 to 4 were built by the tender work (`internal/store/change.go`, `change_undo.go`, migration 056). Tasks 5 to 9 were absorbed into the chat plan's Task 3 and built (`internal/httpapi/ops.go`, `ops_routes.go`).

**Decisions still binding:**

- Owner, 14 Nov 2026: a chat change applies at once with Undo. Speed is the owner's condition: a screen write is not marked and does no new work beyond one trigger check per row.

**Deviations worth keeping:**

- A batch spans several store transactions. "Nothing stays applied" is achieved by undoing what was captured, not by one transaction.
- A write made outside a transaction is not captured. Each operation's apply-then-undo test is the guard.

**Not built:**

- Follow-ups listed: Undo for screen edits on the Cost Plan (marking the handlers' contexts).

### 2026-11-15-chat-agent

Status: built, plan deleted. `internal/agent`, `llm.Converse`, migration 061, `data/eval/chat/`, `cmd/chat-eval` and `Chat.tsx` exist. AGENTS.md cites this plan's "Amendments, Progress, Deviations", so the citation must move with this digest.

**Decisions still binding:**

- Owner, 15 Nov 2026 (Task 0 answers): rule 1 gains the fourth job (answering from records, messages and documents). A turn that read a message or document prepares its changes for a click. Replies are drafts. The one org switch covers passages and message bodies leaving the server.
- Owner amendments, 15 Nov 2026: one model round for a simple command (`final: true`); Go answers exact known reads with no model call; a Go `calc` tool does all arithmetic; vouching operations are `Click`; "no mention found" with the words and the coverage line, never a bare "no"; one org-wide switch (per-project is a follow-up).
- Live measurement must not touch the live server without the owner present.

**Open questions:**

- Owner still to: review the command key and the prompt (`knowledge/chat/`, all draft); choose Haiku or Sonnet (default Haiku, thinking off; `SITEWISE_CHAT_THINKING=1` is hidden thinking); set the key's floor for `tools/check.ps1`.
- `profile-run.spec.ts:120` (five scope rows on a laptop's first screen) fails because of the strip. The plan says this is the owner's to settle.
- The Account switch wording is draft and flagged for the owner (`web/src/Account.tsx`).

**Deviations worth keeping:**

- Operations forward to the screen's own handler (`ops_forward.go`) rather than calling the store directly. An operation whose tables are not captured is prepared, never applied. The delete-needs-a-click rule is stricter than the plan's: four or more lines, half the plan, every line, or a line with a contract or claimed amount. Award from chat opens the dialog and never awards.
- Earlier turns are replayed as text plus card lines, not as tool results. There is one `max_tokens` cap. The outline holds names and ids only.
- Figures fall in three classes: Go-tagged, "seen" (typed or returned this turn) and the model's own. Only the model's own counts as unchecked.
- A profile read marks the turn as outside text only when a document-read value runs past four words.

**Not built:**

- The live-server timing was never measured. The chat rows are not in `cmd/intake-bench`. Read-ahead for a command that needs a figure, and the cache re-warm after five minutes idle, are listed and not done. 32 write routes remain in `pendingOperation`, mostly report settings and package scope, stage and combine routes.

### 2026-11-18-chat-agency

Status: built, plan deleted. Merged to local main `3994871`. The `view` tool, `chatView.ts`, screen context and `chat_turns.declined` exist.

**Decisions still binding:**

- The rule table, plan states and the wave adopted it: moving the screen is done at once, with no Undo and no click, even after a document read. Sign-in, billing, team, the model switch, and deleting or archiving a project are never done from chat.
- Screen context sends ids and counts only, never titles (at most 200 ids), so it is not outside text. An operation on "these" with more than 200 selected is refused, never applied to a part.
- "Undo that" is answered by Go with no model call.

**Open questions:**

- Decision 2, a file dropped on the strip: not in this wave. If done later, it goes through the ordinary upload, never through the model.
- Decision 3, the decline log: counts for every org, message text read only for the owner's own org (plan default).
- The key's `screen` group floor is for the owner to set.

### 2026-11-29-chat-estimates

Status: built 29 November 2026 (lane A), not deployed. It amends rule 1. The owner decided it in conversation on 29 November 2026, after chat refused "make reasonable estimates then I will correct" on the accommodation schedule; there was no plan file.

**Decisions still binding:**

- Owner, 29 Nov 2026: a wrong but plausible first draft that the PM corrects is worth more than a blank table that takes hours to fill, so the model may draw on what it knows. Rule 1 now reads: the model never supplies a rule number, a statutory period, or any figure that belongs to a document or another party. It supplies an estimate of an area, a quantity, a rate, a cost or a duration only when the signed-in user asks for one in that message; each is recorded as an estimate, fills blanks only, is undone in one step, and is shown as to check until the user edits or confirms it.
- Go decides whether the message asked, not the model: `estimateAsked` in `internal/httpapi/chat_tools.go` matches the PM's words of this turn (estimate, guess, ballpark, rough, approximate, reasonable, indicative, assume, "your best"). An earlier message does not carry over.
- An operation says which of its figure fields may be estimated (`operation.Estimates`), and the call says so with `"estimate": true`. Today that is three places: a level or an area on the accommodation schedule (`profile.add_room`, `profile.accommodation`), a budget on a cost line (`cost_plan.add_line`, `cost_plan.set_amount`), and a duration on a Program row (`program.edit` add and update). Every other figure field is checked as before. A date, a contract amount, a claimed amount, a variation, a retention and a tender figure are never estimates.
- How each is recorded: `accommodation_lines.estimated` (the fields), `cost_values.origin = 'estimate'`, `program_activities.duration_origin = 'estimate'` (migration 097). The PM's own edit clears the mark. Confirming without retyping is `profile.accommodation` op `confirm`, `cost_plan.confirm_estimates`, entering the same amount again in the cost grid, and for a duration an update with the same duration.
- Fills blanks only: an estimate is refused over a value a document, the building type or the PM gave; it may replace an earlier estimate. On Program it is refused over a duration whose origin is `user` or `document`, and may replace a library, profile or calculated one, because the Program has no blank durations.
- An estimated budget counts as blank at award (`store.blankBudget`): the award adopts the contract sum over it, and undo puts the estimate back.
- Estimates count in the screens' totals and dates like any other value. Go still does all arithmetic; the model supplies inputs only.
- A request to fill a table reads that table ahead by rule (`fillAhead` in `chat_prefetch.go`), the one read made ahead of a command. Its three areas carry no text from outside.
- A whole schedule is filled by one operation, `profile.fill_rooms` (existing lines by id, missing spaces by name; with `estimate` it skips cells that hold a value and says how many it left). A figure in a list is checked like any other (`Figures` key `rooms.area`).
- The cap on one model reply went from 1,200 to 3,000 tokens (`internal/agent`): the first live run cut a schedule fill off twice. It bounds a runaway reply and does not slow a short one; no budget row changed.

**Where the code departs from what was agreed:**

- "Undone in one step" holds for up to 50 operations, one apply. A larger fill is several changes, each with its own Undo.
- A level estimated with an area is marked as an estimate too, although a level is not a figure.

**Not built:**

- Nothing marks an estimate on what leaves the building. The project report, the cost plan export and the Program export and print show an estimated budget or duration as any other figure. The owner agreed that issued documents should label estimates or hold until they are confirmed; that needs its own change. The accommodation schedule is read only by the Profile, so its estimates do not leave.
- Estimates in an answer's words (a question such as "what is typical") are not recorded; the prompt tells the model to say it is its own estimate.
- A quantity and a rate on a cost line are in the rule but chat has no operation that sets them.
- No answer key for the figures themselves: whether the model's estimates are any good is not measured. The command key has a draft `estimate` group (`es1` to `es9`, not owner-reviewed) that checks only when an estimate is made and that it is marked; `r17` no longer requires that chat offer no figure of its own. Live, 29 Nov 2026, `claude-haiku-5-5`, final prompt, five runs each: 43 of 45. Both misses were the model sending the same apply twice in one step (an empty one that was refused; a Program row added twice), which the estimate rule does not cause or catch.
- The screens' marks (italic with a dotted to-check underline on the schedule and the cost grid, a dashed bar on the Program, Confirm estimate in the schedule's menu) were type-checked and built but not looked at in a browser.

**Open questions:**

- Whether `reports.Attention` should list estimates to check.
- Whether the Program should offer Confirm for an estimated duration on the screen; today it is an edit or a chat instruction.

### 2026-12-02-chat-press-voice

Status: Slice 1 (the press) and Slice 2 (one instruction, several steps: the plan card) built 2 December 2026 (lanes A and C), not deployed; Slice 2's evidence is `docs/evidence/2026-12-02-chat-plans.md`. Slice 3 (voice) and Slice 4 (the brief and the Projects page strip) built 3 December 2026, below. The landing page is the plan's own and is not covered here; the plan stays open in `docs/plans/2026-12-02-chat-press-voice.md` until it is deployed. The owner decided it on 2 December 2026, in their words: "a click now, or a spoken 'send it' later, counts as our press for a frozen and outbound act."

**Decisions still binding:**

- Owner: a press is the PM's confirmation of a card that shows exactly what will happen. The card carries the frozen words, who receives them and what is attached. The confirmation is the card's button, or the PM's own message "send it" while that card is the one waiting. Nothing in a document, an email or a tool result is ever a confirmation.
- A press is an ordinary forwarded operation with `Press` (the verb) and `PressCard` (the card's lines and exact words) in `internal/httpapi/ops_press.go`. It is a click, never applied at once (even in a turn that read nothing), has no Undo and goes alone in its batch (`checkBatch`). Its run is the screen's own route, so the route's checks and store write stay the only ones.
- Built as presses: `delivery.respond` (`POST /delivery/{item}/messages`), `delivery.lodge` (`PUT /delivery/{item}/addressees` with notify; refused while `SITEWISE_PARTIES` is off), `mail.send` (`POST /transmittals`: documents, a reply, an issued report, a claim's issued schedule, or an RFI from its sheet), `procurement.release`, `procurement.issue_addendum`, `procurement.close_out`, `claims.issue_schedule` (`POST /invoices/{inv}/schedule`) and `reports.issue` (the project report only). Their routes left the never list in `ops_routes.go`.
- The card is worked out again at the press (`pressStale`, `decidePrepared` in `chat_press.go`): the stored card text must equal the card the records give now, or the press is refused in words, the card is dismissed and nothing goes. A refusal in words from the card's own checks (released already, every letter sent) is the answer too.
- Recipients: a press's to, cc and responder must be an address in the PM's message of that turn, the recorded address of a firm the message names, or one the record already holds for the act (the item's addressees and an RFI's saved To and Cc; the sender of the message replied to; the claim's parties). Otherwise the operation is refused before any card (`pressAddressCheck`). Firms on a tender's sends come from the tender's own list; chat names none.
- "send it" and "cancel" are Go's (`confirmation` and `pressByWords` in `chat_press.go`), with no model call, like "undo that". The whole message must be a confirmation (a leading yes, ok or no and a trailing please or thanks are allowed; "no" never presses). Only the latest turn's waiting press cards count: one is pressed or dismissed through the same function as the card's button, with the PM's session; two or more are named and the PM is asked to press the one meant; none sends the message to the model. A card older than the latest turn is never pressed by words.
- The card JSON gains `act` (the button's verb), `head` ("Ready to respond"; "Responded" once done), `words` (the exact words, shown whole) and `final` ("This cannot be undone."). A press decided by words writes a `pressed` or `dismissed` event naming the prepared id, so the earlier card shows as spent on reload.
- `view` keeps every dialog. `respond` (fields item and body) opens the item's sheet with the reply written in, through the same reading as the press (`readResponse`). The prompt says: the PM asked for the act, prepare the press; the PM asked to see or check, open the dialog.
- What stays off chat: sign-in, billing, the team, deleting or archiving a project, naming a partner organisation and recording the principal's approval.
- Slice 2, the plan. A turn that leaves two or more changes waiting (presses, and anything held for a click) ends with one `plan` event naming them in order, with a line per step (`Card.step`: a press's recipients each named) and `say`, the plan in Go's words. A turn leaving one keeps the Slice 1 card. A plan is not stored apart: it is the turn's own event, and each prepared row keeps its state and what came of its press in `chat_prepared.result` (in the table since 061, unused until now), so no migration. `GET /chat` returns each turn's prepared states (`turns[].prepared`).
- Order is Go's: once a turn has a waiting step, every later apply of the turn waits with it, even one that could be undone (its line says so). An apply before any waiting step applies at once with Undo as before, and shows above the plan card.
- One press runs the plan: `POST /chat/plans/{turn}/apply` streams a `step` event per step (done with Go's done card, or refused with the route's own words and whether it still waits), then an answer and done. Each step goes through `decidePrepared` exactly as its own button does (the press card worked out again and compared). It stops at the first refusal; the steps after it did not run and still wait, to press one by one or dismiss (`…/dismiss`). "send it", "do it" or "do all" on the latest turn's plan runs the same code with no model call; "cancel" dismisses its waiting steps.
- A later step names what an earlier one makes by a stable id (the claim, the item, the package; `issue: latest` for the project report). At prepare time a press's checks may count a waiting step before it in the same turn (`relyOn` in `chat_plan.go`, through the context): built for `mail.send` of a claim's schedule after `claims.issue_schedule` of that claim, and of the report's latest issue after `reports.issue`. The card gets a line "Uses the payment schedule issued in step 1, which runs first." that is not part of its stored text, so at the press, after the issue has really run, the card is worked out in full and must match.
- At most 12 steps: an apply that would make a thirteenth is refused, every change the turn left waiting is dismissed, and Go says so.
- "Remind me in five days": `calc add_days` (calendar days; `shift_date` for working days), counted from today, which calc now accepts as SiteWise's clock; then `delivery.add` kind action with `owner: me`, which Go makes the signed-in user's own row (`owner_user_id` from the session, never the model).

**Where the code departs from the plan:**

- `procurement.award` is still not a press. The award's lines are chosen in the dialog by rules the dialog holds in TypeScript (`AwardDialog.tsx`: one line per priced item, extras left out, a group's placed cells only, by stage or total); Go has no copy of them, and writing one would be a second set of rules. Chat opens the award dialog on the firm; the PM presses Award there.
- `shares.create` is not a press. A link's token is shown once to whoever presses Create link; a card or the chat's record must never hold it, so a link made from chat would be one nobody could pass on. Chat opens Share filled in.
- An addendum whose wording names a firm on the package is refused as a press: the PM's tick that the wording identifies no one is given in the dialog only.
- `reports.issue` issues the project report only, refuses while a typed-over cell holds issue or the sources have moved, and never sets "budget disclosed" (the project report never prints it). An RFP or RFT is issued on its own screen.
- An RFI sent by `mail.send` goes exactly as its sheet holds it (To, Cc, subject, question, transmittal); chat changes those with `delivery.edit` first. The sheet's own Send saves typed fields first; the press sends only what is saved.
- The response a chat card makes is not yet distinguished in the thread from one typed on the sheet; both are the PM's, under the PM's name.
- Slice 2 pairs not supported at prepare time: a press that needs a reversible step still waiting (because the turn read a document, or it came after a press), such as a release after assembly steps that wait, or issuing a schedule whose assessments wait. The press is refused when prepared, with words telling the model to say the PM can ask again once the card is pressed. A release after assembly steps applied at once (the usual case) needs nothing. Respond then send needs nothing either: the send carries the response's words.
- Starting a tender on a discipline with no package still waits for a click (its package would outlive Undo), so "start a hydraulics tender, invite three firms, release" is two turns when the package does not exist yet.
- "undo that" does not reach a plan step done by a press: the step's card is a `step` event, not a `change` event. A done step that can be undone has its own Undo on the plan card.

**Slice 3, voice (built 3 December 2026, lane B; the confirmation path lane C; evidence `docs/evidence/2026-12-02-chat-voice.md`):**

- Browser only. Hearing is the browser's `SpeechRecognition` (or `webkitSpeechRecognition`), `en-AU`, interim results on; reading back is `speechSynthesis`, an `en-AU` voice when the browser has one. No audio reaches SiteWise and the server calls no speech service; no dependency was added. The mic is absent where the browser has no recogniser; the read-back switch is absent where it cannot speak.
- The request carries `spoken: true`. Go adds one line, `<spoken>…</spoken>`, to the PM's own turn message before `<on_screen>` (after the cache breakpoint, so typed and spoken turns share the prefix), and `system.md` has a "Spoken messages" section: names and numbers may be misheard, match them to the outline, ask one short question rather than guess, answer in one or two sentences meant to be heard. Nothing else about the turn changes: the same figure guard, cards and presses. A spoken "send it", "cancel" or "undo that" is Go's, exactly as typed (`TestChatSpokenTurn`). The turn's log line says `spoken=`.
- The figure guard reads a run of number words as one number (`figures.spokenNumbers`: "fifty thousand" is 50000, "two hundred and fifty thousand", "a million", "twenty-five"), because a recogniser does not always write digits. Only runs of two or more words; a run that is not one English number is split ("one two three" adds nothing new); a run with "point" in it is not read at all, so "one point five million" never puts 5,000,000 in the book. Chrome usually writes "$50,000" itself; this covers the rest.
- What was heard is tidied before it is sent (`tidyHeard` in `web/src/voice.ts`): "RFI 3", "RFI three", "R F I 003" become "RFI-003"; "E O T two" "EOT-2"; "TR one" "TR-001". Prefixes are those `numberRef` resolves plus TR; widths are those Go prints (RFI and TR three wide, the others plain), and Go accepts either. Lower-case "nod", "ins", "tr", "vc" and "tq" are left alone unless spelled out, being words. Nothing else is rewritten.
- Tap: send on the recogniser's own end after a pause. Tap again or Esc (anywhere, while listening or speaking): stop, words stay in the input unsent. Space held in the empty input: push-to-talk, sent on release. Typing, tapping the mic or Esc stops speech at once.
- Read-back (`readBack`, `speakable`): only for a spoken turn, and only while "voice replies" is on (a quiet speaker toggle in the strip, remembered in `localStorage`, on by default). An answer is capped at two sentences then "The rest is on screen."; a change reads its first two lines then "Say undo to take it back." when it has Undo; a press reads its head, its To line and its words' first sentence, then "Say send it, or cancel." (issue it, release it, lodge it by verb); a plan reads Go's own `say`. Addresses read as the name or "the address on the card", register numbers letter by letter, money in words, ISO dates as "7 December"; ids are dropped.
- Safety (lane C): results that arrive while the app is speaking are dropped, and the mic never starts while it speaks (speech is cancelled first; a 300 ms gap follows a read-back before the mic reopens). After a read-back that asks (a question, or a "say …" prompt) the mic reopens for six seconds, at most once until the PM speaks again (`mayReopen`), so it cannot go round with itself. A final hearing that is only a confirmation phrase with a recogniser confidence above 0 and below 0.7 is put in the input with "Press Send if that's right." rather than sent; 0 means the browser gave none (Safari) and is not held. Go's `confirmation` stays the only judge of what a message presses.
- First use shows one line, once per browser: the browser's own speech service hears the audio (in Chrome and Edge, the browser maker's); SiteWise receives only the words. Denied permission, no microphone, no speech heard and a network failure are one plain line in the same place, never a dialog. The privacy page says the same in one sentence.
- Phone (≤ 640 px): the strip is fixed to the foot of the screen (the page gains bottom padding), open it fills the screen, the mic is the largest control (52 px, right, thumb side), the input is 16 px so it does not zoom, card buttons are taller. No other screen was reworked; the workbench stacks at that width already and is usable, if cramped.
- Delight: the landing page's strip, made real. While listening the app's pen ground line (`pen-ground.svg`) draws under the input, rises while the recogniser hears sound (its own `soundstart`/`soundend`, so no second microphone prompt and no `AudioContext`), and each heard word arrives soft and settles from grey into ink when the browser marks it final. All motion is off under `prefers-reduced-motion`.

**Slice 4, the brief and all my jobs (built 3 December 2026, lanes A and C; evidence `docs/evidence/2026-12-02-chat-brief.md`):**

- "Brief me" (also "morning brief", "what needs me (today)", "what needs my attention (today)", "what's on today"; the whole message, a leading ok or hey and a trailing please or thanks allowed: `briefAsked` in `chat_brief.go`) is Go's, beside "undo that" and "send it", with no model call. It reads at once the register (`ReadDelivery`: With, days late, due dates), `loadAttention`'s other records (the ledger with each claim's `invoices.ScheduleDue` date, the tenders, the rest), and the project's mail, and writes at most seven lines in this order: rows overdue with the PM (`reports.Overdue` and With "You", or the PM's own row), the worst named with its days late; open rows with the PM due in the next seven days (answered and assessed rows are left out: their date was the other party's); rows overdue with others, by who; claims with no schedule issued or served (`AttentionClaim.Waiting`, new), earliest due first; tenders closing within seven days, or closed in the last seven and not awarded (SiteWise keeps no record of the PM opening a closed tender, so this stands for "closed and unopened"); messages received since the PM's previous turn or in the last 24 hours, whichever is later, and how many are held; then `reports.Attention`'s first item no line above already says. A line with nothing to say is skipped; nothing at all is "Nothing is owed today." Dates are Go's words (today, tomorrow, a weekday within six days, else "5 December").
- The answer event carries `lines` (each with the `view` it makes or the area it opens; a click moves the screen and changes nothing) and `say` (how many things are the PM's, then the first two lines, for the ear). The read-back uses `say` when it is there.
- `GET /projects/{id}/chat` returns `needs`: the count of what is the PM's (overdue with them, due this week, claims waiting), only when something is overdue with them, from the same function reading the register and the ledger only. The strip's placeholder is then "N things need you. Say brief me." Nothing else on any screen changed.
- The Projects page has the strip at its foot (`ProjectsChat.tsx`, the same markup, CSS and voice controls; no history kept). It talks to `POST /chat` (`chat_home.go`), which imports neither the agent loop nor the model client and never touches `Deps.Chat` (`TestOnlyChatReachesTheModel` names the file). It answers, in Go: "brief me" across the org's projects that are not archived (the 30 most recently active, the Projects list's own query and order, six read at a time with the register, ledger, tenders and mail only), one line per project with something owed, worst first (overdue with the PM, overdue schedules, the worst days late, then the rest), at most eight then "and N more", each line opening its project; "open X" / "go to X" (exact name, else a unique prefix, else every word; two or more asks which with each a link; none says so); and "in X, …", "on X, …", "for X, …", "at X, …" or "X: …", which opens X and sends the rest, the PM's own words, to that project's chat as if typed there, `spoken` carried. Anything else: "Open a project and ask there, or start with the project's name."
- Lane C: the route takes the organisation from the session and reads only `ProjectSummaries(org)`, the Projects list's query; no project id comes from the request, and each project's reads are scoped to that org. `TestHomeChat` holds that a second organisation's project is never named, opened or counted.
- Budgets: `chat_brief` (p50 100 ms, p90 250 ms) and `chat_brief_all` (p50 250 ms, p90 600 ms), held by `TestChatBriefBudget` and `TestChatBriefAllBudget` (ten projects). `chat_press_words`, in `budgets.json` since Slice 1, is now listed in `TestCommittedBudgets` too, which had been failing without it.

**Sends prepared from chat (5 December 2026, lane A):**

- A recipient may come from any message the PM typed in the conversation (`agent.State.Said`), not only the latest: "send it to jo@…" then "you write the heading" kept failing on the second turn. The check is otherwise the same: an address the PM typed, the recorded address of a firm the PM named, or one already on the record; never one from a document, an email or a tool result (`pressAddressCheck`, `rfiAddressCheck`, `guardSendFields`). Held by `TestChatSendKeepsAnAddressFromAnEarlierMessage`.
- When the PM asks to send and gives no subject or words, the model writes them and prepares the card at once (`system.md`, Presses; `mail.send`'s field text). The card shows every word, so the PM's press is still the check.
- A reply never attaches the message it answers: Go refuses a `mail.send` whose documents hold the replied-to message's own body document (`MailMessage.BodyDocument`: part 0, Markdown, on a message SiteWise did not send). Held by `TestChatReplyNeverAttachesTheMessageItAnswers`.

**Not built:**

- Slice 4: no Playwright walk of a brief line's screen move (the walk covers the Projects page's hand-off); the Projects page's turns are not stored; the brief's "due this week" is the next seven days, not the calendar week. The PM's own open actions due today or before (reminders) are the brief's own line after "overdue with you", counted in its count and the placeholder; `reports.Overdue` and the report's attention list still have no rule for an action past its date.
- Voice: no chat eval key case for a spoken turn (the eval runner sends no `spoken`); no live check on a real phone or with a real microphone (the browser walk stubs both); dates said in words ("the seventh of December") rely on the existing date reader, which takes "7 December" but not ordinal words.
- Slice 2: no browser walk of the plan card; no live run of the new key cases (`pp6` to `pp8`).
- A Playwright walk of the RFI-003 story; the web side is type-checked, built and unit-tested only.
- A press card is not shown differently when a turn read outside text, beyond its `why` line asking the PM to check every word.

### 2026-12-06-drafting-with-the-model

Status: built 6 December 2026 (lane A for the figure guard and the drafted marks, lane B for the screens), not deployed. It amends rules 1 and 5. The owner decided it in conversation on 6 December 2026, after looking at New message, a raised EOT claim's sheet and Gmail's "Describe your message" bar; there was no plan file.

**Decisions still binding:**

- Owner, 6 Dec 2026, in their words: "I want the agent to attempt to get it right … they just need to flag it as orange as though they've made it up. Otherwise the user's then just got to go and figure out how to populate that. That's what we're using agents for." And: "having the clause number there is absolutely essential … I definitely want the option for the agent to be able to read a contract and then just summarize the contract, including the clause numbers." The PM checks before they press Send; that check is the guard, not a blank field.
- Rule 1 now reads, for drafting: when the signed-in user asks for a draft (the "Describe your message" bar, or their own words asking chat to draft, write or fill in an item or a message), the model may fill the item's words and its figures: dates, days, amounts, the subject, and clause numbers and periods it read or knows. Each figure it fills is recorded as drafted with where it came from (what it read and where, "Agent's estimate", or "standard form, not checked against your contract"), shown orange as to check until the PM edits or confirms it, and undone in one step.
- Rule 5 now reads: a clause number the model quotes from the project's own contract, with its place, may stand in a draft or an answer; one from memory is labelled "standard form, not checked against your contract". A statutory period from a verified row of `knowledge/contracts/` shows as normal; any other is orange and names its section. `verified: true` is still only the owner's.
- Guardrail 1: everything the model fills is orange with its source. The PM's edit of a field, or Confirm, clears it.
- Guardrail 2: Send (and Lodge) count what is still orange ("3 to check") and confirm them in one click. They warn; they do not block.
- Guardrail 3: on an item the host raised, recording what the other party decided ("Their result") stays the PM's click; a draft never fills it. On an item received, where the PM assesses, the model may propose the result (outcome, days granted, amount approved, reasons) in the result form, orange, unrecorded until the PM presses Record result.
- Go decides whether the message asked for a draft, not the model: `draftAsked` in `internal/httpapi/chat_tools.go` (draft, write it up, fill in, complete the …). An operation lists the fields a draft may fill (`operation.Drafts`); the call names each with its source in `"drafted": {field: source}`. A drafted field the message did not ask for is refused, as an unasked estimate is.
- A drafting apply is the PM's own request on an item not yet sent or lodged, every figure in it orange: it applies at once with Undo even after the turn read a document or a message, where any other change waits for a click. Nothing in a document is an instruction: the instruction is the PM's description; documents supply facts, and the PM reads every drafted word before pressing.
- The marks live on the item: `details.drafted` (field → source) on an RFI, a notice of delay, an EOT claim, a letter, an instruction and a variation claim. Only a chat change sets one (`store.ChangeOf(ctx).Via == "chat"`); any edit of that field from the screen clears it, and `confirm_drafted` clears some or all. No migration: details is JSON and each kind's own check holds the new key.
- A note chat writes into Send is marked drafted (`drafted` in the dialog's fields, with its sources when given) and shows orange until the PM edits it.
- Recipients are unchanged: an address still comes only from the PM's own words, a firm they named, or the record (`rfiAddressCheck`, `pressAddressCheck`).
- The bar is on every place the PM writes words that leave: New message, a reply or a forward, the reply box on a register item, and the item card of an RFI or an item the host raises. With the model off it shows, greyed, with a link to switch the model on in Account.
- Correspondence has "+ New" at the top right on both tabs: on Register it asks which kind and opens the new item's sheet; on Messages it is New message.

**Where the code departs:**

- A drafting apply lands at once only when every field it sets is drafted and named (`draftOnly`): item, the drafted fields and `drafted` itself. A field outside the draft (the model re-sending `direction`, say) makes the whole change a card for the PM's click, as any change after reading outside text is. The system prompt tells the model to send only what it drafted.
- The bar's turn is a quiet ask (`askChat(…, { quiet: true })`): the chat stays folded so the PM watches the draft land on the sheet, and the folded bar says "Drafted. Open the chat to undo it." The chat opens at the end only when the turn needs the PM: words from the model, a question, a card to click, a plan or a failure.
- Every drafted value is orange, a statutory period from a verified row included: the screen does not yet tell a verified period from another. The model's source names the row.
- "+ New" makes the item at once with a placeholder title ("New EOT claim", "Letter received") and today's date, opens its sheet and puts the cursor in the subject (an RFI: in the question). The model replaces a title that is still "New …" when it drafts.
- Send's check counts the drafted values when the PM presses Send on the sheet or in the dialog. A chat press card (`delivery.lodge`, `mail.send`) does not count them yet.

**Not built:**

- No case in the chat key (`data/eval/chat/`) for a draft; the behaviour is held by `TestChatDraftsAnItemWithItsFigures`, `TestChatDraftProposesAResultOnlyOnAClaimReceived` and `TestDraftAsked`.
- One live draft was played on 6 December 2026 on a scratch database: a raised EOT claim, rain 3 to 14 November. The model wrote the subject, a paragraph and the dates, and counted 11 calendar days for 3 to 14 November inclusive (12): the figure was orange with its working, which is the guard doing its job, but Go does not yet check days against dates.
- An issued PDF does not mark a drafted value; the marks clear on edit or Confirm before Send.

## Accounts

### 2026-11-03-accounts

Status: built, plan deleted. `internal/httpapi/accounts.go` (signup, signin, password forgot and reset), the `account_auth` budget, `SITEWISE_SMTP_USER` and `sitewise set-password` all exist.

**Decisions still binding:**

- Owner, 3 Nov 2026: sign-up is open, with no access codes and no approval; Jev readings run at the owner's cost. One person has one account and many projects, with no teammates, invites or sharing. A person belongs to one company.
- Plan states: someone who signs up with another person's email is accepted for now; the real owner takes the account back with Forgot password.
- Plan states: invite tokens stay in the code for dev login, the bench and browser tests.

**Deviations worth keeping:**

- The plan recommended Resend for mail. `docs/deployment.md` now uses Mailgun SMTP.

**Not built:**

- Out of scope, not built: email verification (though `POST /email/verify` routes now exist), Google or Microsoft sign-in, changing email, deleting an account, 2FA.

### 2026-12-04-openrouter-model-picks

Status: built 4 December 2026, lanes C (a second road to the model, a key) and B (the Account page). No plan file; the owner decided it in the session. Not deployed.

**Decisions still binding:**

- Owner, 4 Dec 2026: OpenRouter is a second way to reach the model. When the server sets `SITEWISE_OPENROUTER_KEY` every model call goes through it and the Anthropic key is not used; unset, nothing changes. This amends rule 1's "no other providers".
- Owner, 4 Dec 2026: the account owner picks from every model on OpenRouter's list that offers tool calling and answers to a JSON schema. Two picks, one for chat and one for tender reading. A blank pick is the server's default (`SITEWISE_CHAT_MODEL`, `SITEWISE_TENDER_MODEL`).
- The pick changes which model answers and nothing else: the org switch, the guard, the press cards, "to check" and every Go figure are as before. No new job for the model.
- Tender reading lists only models that read page images.
- Every call through OpenRouter carries `provider.data_collection: "deny"` (engineering's choice, for the owner to confirm): only providers that do not keep the text to train on.
- The list is not a model call: it is read at start and hourly, kept in memory, and served by `GET /account/models` to the owner only. No screen read waits on OpenRouter once it is loaded.

**Where the code departs:**

- No second client. OpenRouter answers in Anthropic's message format for every listed model (`/api/v1/messages`), so `internal/llm` is the same SDK client at another address with a bearer key. No new dependency.
- A model whose list entry says reasoning is mandatory is sent with reasoning on; every other model keeps it off, as before.
- A pick OpenRouter later drops falls back to the server's default instead of failing every call.
- The cache-warming call goes only to Anthropic's models.

**Open questions:**

- The Account wording that names OpenRouter is a draft for the owner to settle, and the privacy policy does not name OpenRouter yet.
- Measured only on Claude Haiku: the chat key (`data/eval/chat/`) and the tender gate. On 4 Dec 2026 one played chat turn on Haiku through OpenRouter was right (2.7 s, cache read); the same turn on two cheap models (Gemini 2.5 Flash Lite, GPT-5 Nano) ran without error and got the task wrong. The list says what a model can do, not how well.
- Whether `data_collection: "deny"` is honoured on the messages endpoint is not proved: a free model answered with it set.
- Should the list be narrowed to models SiteWise has played the chat key on?

**Not built:**

- Running the chat key or the tender gate against a picked model.
- A cost or token count per org.
- Chat's operations cannot change the picks (`PUT /account/model` is classed as the owner's, on the Account page).

## Foundation and other

### 2026-10-04-next-wave-architecture-schema

Status: built, plan deleted. It is built: migrations 011 to 021 (sites, work_items, proposals, packages, package_scope, delivery, reports, cost_plan), `internal/works`, and `knowledge/works/*` all exist.

**Decisions still binding:**

- The site, not the project, holds what exists. Building facts are keyed to the site so that a later project on the same building starts from what is known. Version 1 has one project per site (owner direction, 4 Oct 2026).
- Keep three concepts apart: origin (document, user, calculation or assumption), review status, and meaning (stated, requirement, allowance or forecast). Unknown is an explicit value, never zero or false (plan states).
- A system that is present in an existing building does not, by that alone, put it in the works scope (plan states).
- Structural adequacy, ground conditions and compliance are never defaulted as favourable. SiteWise proposes an investigation or an allowance instead (plan states).
- Unforeseen-condition records carry no invented frequencies or cost percentages. A frequency is recorded only where a source states it, with `verified: false` (plan states).
- Builder-side subcontract procurement and multi-project sites are outside this foundation (plan states).

**Not built:**

- K5 (owner interviews on past projects) and K6 (the 0991/0777 walk-through) are not done.
- Owner review of the works-layer knowledge (`interface_consequences`, `cq.*`, `uc.*`) is outstanding; it is all still draft.

### 2026-10-04-next-wave-implementation-plan

Status: built, plan deleted. M2/M3 are built and committed (plan §0.2, commit `7445288`), and the tables and packages it specifies are in the tree. Its status link, `docs/plans/NEXT-WAVE-STATUS.md`, no longer exists.

**Decisions still binding:**

- D-02 (owner, 5 Oct 2026): the primary users are the owner-side PM and the D&C contractor.
- D-04/D-05/D-07 (owner, 5 Oct 2026):
  - There is one user-values table, and a key-scope registry classifies each key as site or project.
  - An existing system's condition lives on the site.
  - The project work type is singular, and a part may override it.
- D-32 (adopted in the plan's review amendment): a derivation that uses unverified inputs shows amber with "Planning only — inputs not verified". It never shows green or "compliant".
- D-33 (adopted): one accountable design package per work item. It can be a services package or a works package that explicitly carries design. A supply-only package cannot hold design.
- D-37 (owner chose option b, 5 Oct 2026): the five intake component budgets are gated only on the target VPS (`where: release`). User paths gate on every host.
- D-14 (plan states, "Recommended"):
  - Money is rounded once, at the line, by `costs.Round`, half away from zero.
  - Amounts are `numeric(18,2)` and rates are `numeric(18,4)`.
  - GST basis is set per plan version.
- D-15 (implemented under the 7 Oct authorisation): pure-Go gopdf with embedded Go fonts. A4, 10 pt body, 8.5 pt minimum, 15 mm margins. Overflow refuses issue.
- D-18 (planning default): existing 50/150 ms paths are never loosened. `profile_edit` is gated on the bench project; large projects are governed by `profile_rebuild` at 100/300 ms.

**Open questions:**

- D-04 side question: is `existing_building` a site key or a project key? The agent classified it as project. The owner never answered.
- D-12, D-13, D-16, D-22, D-23, D-24, D-29 and D-30 are planning defaults that the plan marks "not independently evidenced owner approval".
- F28: the owner has not accepted a filing-accuracy baseline. Held-out title accuracy was 0.29, with 15 titles wrong at high confidence.

**Not built:**

- The scored quality gates (§8.6) have never passed: the frozen, owner-reviewed keys for Petersham/0991, the 30% active-time saving, and target-VPS release evidence. The owner named Petersham `03 ANX Q PPR` as the scored corpus on 7 Oct.

### 2026-10-05-owner-decision-packet

Status: built, plan deleted. It is a historical record of answers. Those answers are carried in the implementation plan's §4.13/§5 above.

**Decisions still binding:**

- The owner's verbatim answers (5 Oct 2026): A to D-04, D-06, D-05, D-07, D-03 and D-09.
- D-02 was changed to "owner-side PM and D&C Contractor, keeping target user audience larger".
- On F28 and F29 the owner said "you choose" (delegated to the agent).
- §7 recommendations left unedited and taken as accepted (plan states): D-13 (forecast is commitment, else estimate, else budget), D-22 (copy the Clerk rosters as draft), D-23 (the agent drafts keys and the owner reviews them; manifest holds ID, path and hash), D-29, D-30, and the K0 record shapes approved as a format while content stays draft.

**Deviations worth keeping:**

- The packet's green-band answer (D-06) is superseded by D-32 (amber, "planning only").

### 2026-10-28-production-readiness

Status: built, plan deleted. the cleanup is implemented (evidence in `docs/evidence/2026-10-28-production-readiness.md`), and the app has been live since November.

**Decisions still binding:**

- Owner, 28 Oct 2026: this cleanup excluded the assistant proposal.
- Plan states: a filename is display only and never becomes an accepted document title.
- Plan states: no hover-only actions; important actions stay discoverable on touch and keyboard.
- Plan states: no invented completeness percentages, no skeleton Gantt and no invented project metadata or status chips.
- Plan states: repository columns stay editable. Missing is not "n/a", and n/a is never inferred from a file extension.

**Open questions:**

- Deferred, not decided: Recent tabs (needs a real timestamp), a new-project dialog with autocomplete, org switching and settings, and header status chips.

**Not built:**

- The "remaining release work" list may be stale; whether it was done is not recorded: the Program route and browser fixtures, the browser-suite failures, refreshing the private Jev recordings and the missing proposal answer key, the Meridian wrong green, and `spec_home_profile_edit` over its 50 ms budget. The 11 Nov accommodation plan also says that budget has no headroom.

### 2026-10-28-synthetic-test-corpus

Status: not finished; the plan is kept at `docs/plans/2026-10-28-synthetic-test-corpus.md`. in flight. `testing/synthetic/STATUS.md` shows T15, T16, T18, T19 and T20 not started, T07, T08 and T14 at map review, and most types waiting at owner gate 3.

**Decisions still binding:**

- Owner answers, 28 Oct 2026: live Jev calls are approved, and every exchange is recorded anyway. The harness may press profile Update after each wave. Near-duplicates are left out of the pilot, with one later stress case. Commit only `testing/synthetic/` and scan for real firm or fee data before any push, because the repository is public.
- Plan states, provisional until DISCOVERY.md §13 is answered: unsupported fields are keyed `supported: false` and reported apart from accuracy. Amber counts as the app's answer. NSW is the default state.
- Plan states: a key is never edited to match the app; it changes only when it was wrong, with the reason in `notes.md`. The harness runs only against 127.0.0.1.

**Open questions:**

- Owner gate 3 on every type that has run (STATUS.md).
- DISCOVERY.md §13 questions not listed among the owner answers here (Q2 to Q7, Q9, Q10, Q12 to Q14) still run on provisional defaults.

**Not built:**

- Tasks 3 and 9 (scaling to all 20 types) for the five types not started and the three at map review.

### 2026-11-17-next-wave-index

Status: built, plan deleted. All six plans it indexes are built.

**Decisions still binding:**

- The wave's five rules, plan states, 18 Nov 2026. (1) The record writes itself: the PM corrects, does not type. (2) A message is a record and what is owed is a register row; one Go function (`Attention`) says what needs a look, and no screen grows its own list of due things. (3) Chat can do what a screen can: undoable changes apply at once, vouches wait for a click, and what leaves the building is opened filled in. (4) The model has one door, the strip: no "draft with AI" buttons. (5) Nothing new to look at unless it has rows.
- Agreements: one business-day helper (`program.BusinessDayAfter`). Security of Payment dates skip public holidays only, never a builder's rostered day off. One post-filing `register` job carries both RFI and condition picks. Variations keep their own table, outside the register. Frozen means frozen: sent or filed messages, issued reports and issued payment schedules.
- Not chased (positioning vs Aconex and Procore): site diaries, defects, photos, a phone app, review matrices and ITPs. SiteWise is the PM's own record, not the project's neutral one.

**Open questions:**

- Decision 7, public holidays (NSW and QLD government lists for 2026 to 2028, shared with Program): `knowledge/program/calendars.yaml` still has no `public_holiday` rows.
- Decision 8, answer keys from the owner: about 50 emails, about 60 RFI replies, 20 or more claims, and a review of the consent key. All are still empty or unreviewed.

**Deferred:**

- Review-comment sheets: revisit after RFIs and conditions have run on two projects.
