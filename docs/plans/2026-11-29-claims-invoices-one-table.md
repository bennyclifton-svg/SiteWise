# Claims and invoices in one table

Date: 29 November 2026. Owner direction, 29 November 2026 (chat): the
Progress claims tab repeats what the Cost Plan already says, and an invoice
is very often the claim. Mockup agreed the same day (one "PAY SCH" chip,
second-last column).

## Outcome

The Cost Plan has three tabs: Cost Plan, Claims / Invoices, Variations. The
PM drops invoices and progress claims on the one table. Each row on an
awarded contract carries one chip, PAY SCH, that opens the row's payment
schedule:

| Chip | Means | Click |
|---|---|---|
| grey | no schedule yet | creates it and opens the sheet |
| blue | created, not issued | opens the sheet |
| green | issued | opens the sheet |
| none | the row is not on an awarded contract, or is an invoice still to place | |

The chip's title and accessible name say the state in words, so colour is
not the only signal. A tax invoice that follows a claim shows that claim's
chip.

Why: time-to-decision. One place to drop a document and one click to its
schedule; no second table repeating contract figures.

Lane A (cost figures). No new dependency, no migration, no new route.

## What is already there

- A builder's claim dropped on the invoice table is already recognised: the
  words-plus-ABN rule (`invoices.claimContract`) makes it a progress claim
  on a works contract before the one fan-out.
- `PATCH /projects/{id}/invoices/{inv}` already accepts `kind:
  progress_claim` and `tax_invoice: yes`.
- The payment schedule sheet, Issue and Send are unchanged.

## What is built

1. **An invoice becomes its own claim** (`store.EditInvoice`). When the
   edit sets the kind to progress claim and the invoice sits on a live
   contract with no claim rows, Go writes its rows from the invoice's own
   cost-line mapping: one row per allocation, this claim = the allocation's
   ex GST (the invoice's ex GST when it is not split). There is no retention
   row: an invoice prints none, and the sheet adds one when the PM says what
   the claim holds.
   A row on a line outside the contract is left unplaced for the PM. No
   read, no Jev, no LLM.
2. **Turning it back.** Setting the kind away from progress claim removes
   the rows, and is refused once a schedule is issued.
3. **Accept claimed with only a this-claim amount**
   (`store.AssessClaim`). A row with no printed to-date is accepted at
   SiteWise's certified before plus this claim, worked out on the same
   ledger the screen reads.
4. **Screen.** `Invoices.tsx` gains the Pay Sch column and the "claims"
   chat table; the row's panel gains Progress claim as a Document choice
   and the two placing buttons for an invoice still to place.
   `ProgressClaims.tsx` is removed; its formatting helpers move to
   `claimWords.ts`. `Costs.tsx` drops the fourth tab; the sheet opens from
   any tab.

## What changes for the figures (owner to note)

An invoice with no schedule counts as it does today. Once the PM creates a
schedule on it, it is a claim: by the existing rule it counts in Claimed to
Date at the scheduled amounts once the schedule is issued, not before.
Between the click and Issue the invoice is out of the totals. Setting the
Document back to Tax invoice restores it.

## Chat

Chat's `claims` view (show, select, show only, open) now lands on Claims /
Invoices. `claims.accept_claimed` and every other operation are unchanged.
Making an invoice a claim from chat is `invoices.edit` with the kind, which
exists. Chat still never presses Issue or Send.

## Budgets

- `invoice_write` (p50 50 ms, p90 100 ms): the kind edit adds one contracts
  read only when the kind field is in the edit.
- `claim_assess` (p50 100 ms, p90 250 ms): Accept claimed adds one ledger
  read only when a row has no to-date.

## Out of scope

Retention held and paid to date on the Cost Plan grid; grouping the table
by contract; due and past-due tags in the table (the banner above it
stays); any change to the sheet, Issue or Send.

## Edge cases

- Invoice on a package with no award: no chip; the kind edit writes no rows.
- Split invoice: one row per share.
- Unallocated invoice: one unplaced row at its ex GST.
- Invoice with no amount: a row with the amount unknown.
- Wrong org or project: not found, as every invoice edit.
- Claim with an issued schedule: kind cannot change.
- An old link with `costTab=claims` opens the Cost Plan tab.

## Done

Go tests pass for the three store changes; the web type check and unit
tests pass; the browser test follows the new flow.

## Progress

Built 29 November 2026 on main, not committed.

- Store: `claimKindEdited` (internal/store/claims.go), called from
  `EditInvoice`; Accept claimed for a this-claim-only row in `AssessClaim`.
  `PATCH /invoices/{inv}` answers an issued claim's kind change with 409.
- Screen: `web/src/Invoices.tsx` (chip, chat's claims view, placing in the
  panel), `web/src/Costs.tsx` (three tabs), `web/src/claimWords.ts`;
  `web/src/ProgressClaims.tsx` and its styles removed.
- Tests: `TestInvoiceMadeItsOwnClaim` (store); `web/tests/progress-claims.spec.ts`
  on the new flow, six tests, one new for the invoice chip.

## Deviations

- No retention row is written for an invoice made a claim (see "What is
  built", 1). The first draft of this plan had one; Issue refuses a claim
  with an unassessed row, so an empty retention row would have blocked every
  such schedule.
- The due and past-due tags, Sent and Served, and awaiting invoice are not
  in the table. The chip's title and accessible name carry the schedule's
  number and standing; the banner above the table still names a schedule
  past due.
- The browser fixture's contract now has the firm's ABN, and its claim
  prints it, so the claim is recognised by the words-plus-ABN rule.

## Open question

A builder's claim is read with its lines only when the rule recognises it:
"progress claim" or "payment claim" printed, and the firm's ABN already
known on a works contract. Before, dropping the file on the contract said
both. A first claim from a firm whose ABN SiteWise has not seen is filed as
an invoice; its chip then makes a one-line schedule from its total and the
PM types each line on the sheet. Choices, none built: (a) leave it; (b) on
the chip's click, have Go read the claim's own table from the stored file
(no Jev; rows it cannot place stay for the PM); (c) when the words are
printed and the project has one works contract, take that contract.
