# Correspondence between parties: the remaining slices

Date: 2 December 2026. Plan:
`docs/plans/2026-12-02-correspondence-remaining-slices.md` (direction:
`docs/plans/2026-11-23-correspondence-between-parties.md`). Built in the
main tree on top of the uncommitted chat-estimates work; nothing is
committed, pushed or deployed. Migrations 098 and 099.

## What was built

### Step A: responses on every item (lane A)

- **A response is a message on the item** (`item_messages`, migration 098),
  frozen by trigger. A formal response carries a result; Go writes the
  message and the item's standing result in one transaction
  (`store.Respond`), and marks earlier formal responses superseded. The
  totals still read the result from the item, so `DaysGranted` and the
  completion date are unchanged code.
- **Two new register kinds**: `instruction` (INS-1) and `variation_claim`
  (VC-1). A variation claim holds what was claimed and moves nothing in the
  Cost Plan. "Add to the Cost Plan" runs the Cost Plan's own variation add
  on a package's live contract and links the two
  (`store.AddClaimToCostPlan`).
- **The approval limit** is a project term in dollars. An approved
  variation claim above it is held: the claim stays open, With reads
  "Principal", and the result does not stand until an owner of the
  organisation records the principal's approval (`store.ApproveHeld`). Go
  applies the limit whatever the caller sent (`delivery.HoldVariation`).
- **The sheet** shows the thread (who, when, to whom, the result as a chip,
  a superseded result struck through) with a reply form. The EOT and
  variation result forms and a letter's answer now send formal responses.
- **Attention**: a variation claim past its typed due date, and a result
  waiting for the principal.
- **Chat**: `delivery.add` and `delivery.edit` take the two kinds;
  `claimed`, `approved` and `approval_limit` are dollar figures the PM must
  have given, turned into cents by Go.

### Step B: raising (lanes A and B)

- **Another like NOD-6**: `delivery.add` takes `like`. Go copies the kind,
  title, who it is from and to and its words, never a date, a figure, a
  result or a link. From the row menu, and from chat.
- **Pre-filled**: a new correspondence item with no `like` takes who it is
  from and to from the last item of its kind and direction.
- **The type list is data**: `knowledge/correspondence/types.yaml` holds
  each type's guidance per field, its result options and their standard
  wording. Go loads and checks it (a result Go's rules do not know is
  refused); `tools/check_knowledge.py` checks the same; the register read
  serves it and the sheet uses it.
- **Send carries any correspondence item** we raised, not only an RFI
  (`RFIToSend` and `LinkRFIMessage` take the kind list; the thread read
  follows every kind). The link to the sent message is Go's: an edit cannot
  set it.
- **A variation's time** is its own EOT claim: "Raise the EOT claim for its
  time" makes one that points back (`details.variation_item_id`).

### Step C: views and export (lane B)

- **Group by** type, who it is with, or status, and a **Last activity**
  column; both are the viewer's own, kept in the browser.
- **Export as PDF**: `GET /projects/{id}/delivery/{item}/export`, the
  item's particulars, words, standing result and thread through
  `internal/export`.

### Steps D and E: outside people and partners (lane C)

Off unless the server sets `SITEWISE_PARTIES=1`; off, every route below
answers 404 and the sheet shows no addressing.

- **Addressing and Lodge.** The item sheet's "Addressed to" band sets To,
  Cc and the one responder (`PUT /delivery/{item}/addressees`,
  `item_addressees`). Lodge is the PM's press: each outside address is
  mailed one link, as account mail, carrying the item's number and the
  project's name and none of the item's words. The band shows whether each
  address has opened its link or signed in.
- **The link** (`/p#t=…`, `party_links`) opens that one item to read,
  through `/party/link`. It cannot reply, list or lodge.
- **Signing in.** Reply mails a second, single-use, one-hour link to the
  same address (`party_signins`). Spending it, after accepting the terms,
  signs the person in to their own account and organisation, made then if
  the address has none. An account that has a password but never confirmed
  the address is refused (someone else may have made it). Every unclaimed
  item addressed to the address, on any host, is claimed, and the
  organisation is granted those projects (`project_grants`, level `party`).
  An address whose owner already has a confirmed account is claimed when
  the item is lodged.
- **The party's pages** (`/party`): the projects they are a party to, their
  list with what is waiting on them first, an item's sheet, a reply, a
  result when they are the item's responder, lodging an RFI, a letter, a
  notice of delay, an EOT claim or a variation claim, withdrawing their own
  item, and their own PDF of an item. No workbench, no chat.
- **Frozen.** Once an item has gone to another party, or come from one,
  its words cannot be edited, it cannot be removed, and it cannot be
  deleted (migration 100). A signed-in party cannot be taken off an item.
  A project another organisation holds a record on is not deleted.
- **Partners** (`PUT /projects/{id}/partners`, an owner only): the register
  level reads every item and response except those addressed only within
  the host; the project level reads every item and response. A level above
  party is never given to an address with no confirmed account.
- **The host is told** by account mail when a party lodges, responds or
  withdraws; a party is told when the host responds to them.

### How steps D and E were checked

`internal/httpapi/party_test.go` walks the journey and asserts each refusal
in the plan's section 5: the link cookie reaches no other route; a wrong
or spent token is refused; the notice carries no words of the item; the
sign-in mail goes only to the addressed address; a party gets 404 from the
host's member routes, from another project, from an item not addressed to
it and from a grant it does not hold; a party cannot give a result on its
own claim, withdraw another's item, raise its own level or issue an
instruction; a note addressed inside the host is not shown to a party and
is shown to a register partner; a lodged item's words are frozen; the host
cannot un-address a signed-in party; a project with a party is not
deleted; an unconfirmed password account is not signed in by the link; with
the switch off every route is 404. `web/tests/party.spec.ts` walks the same
journey in two browsers.

This is the builder's own review. Nobody independent has read the `/party`
routes; that should happen before the switch is set on the live server.

## What calls what

No path here calls Jev or the model. Responses, results, the approval
hold, the copy made by "another like", the type list, the export and every
`/party` read and write are Go and PostgreSQL. A response is not a chat
operation: it is frozen and has no Undo, so chat opens the form and the
person sends it.

## What could fail

- **Rollback.** Migration 098 widens two checks on
  `project_delivery_items`. A release before it will refuse to read nothing,
  but restoring a dump taken before it loses instructions, variation claims
  and every response. Dump before deploying, as for any migrating release.
- **Two writes in "Add to the Cost Plan".** The variation add commits, then
  the claim is linked. If the claim changed in between the link is refused
  with a conflict and the variation stays; the PM sees both.
- **A result recorded through chat's `delivery.edit`** sets the standing
  result with Undo and writes no message on the thread. The sheet's forms
  write the message. Both paths apply the same rules and the same hold.
- **The saved column order** resets once (the storage key changed to add
  Last activity).

## Not built

- Cost Plan variations and progress claims as read-only rows in the one
  list (plan, design choice 9, second half).
- A zip export with the attached documents; chat grouping the list.
- Step F: an emailed reply to a notice landing on the item.
- Under steps D and E: a party attaching documents; a party lodging a
  progress claim; documents for partners; the Cost Plan, Procurement,
  Program and Report for a whole-project partner (plan, design choice 8:
  the owner's decision); joining one firm's people into one organisation.
- The menu still says Close and Reopen; the direction's word is Settle.

## Tests and timing

Run on the owner's PC, 2 December 2026, local PostgreSQL 17 on port 5433.

| Check | Result |
|---|---|
| `go test -count=1 -p 1 ./...` | 46 packages pass. Two failures: `internal/profile` `TestMeridianAnswerKey` (the known failure, not touched here) and `internal/store` `TestTaxInvoiceLinkRuleCases`, which is intermittent (it passed in the first full run of the day and 1 time in 5 when run alone) and is in invoice linking, which this work does not touch. It was not run on a clean checkout, so it is not proven to predate this work |
| New store tests (`item_messages_test.go`) | Pass: latest result stands, superseded marks, stale version, wrong organisation, withdrawn item, the hold above the limit and its approval, Send for a correspondence item |
| New HTTP tests (`register_ops_test.go`, `party_test.go`) | Pass: another like, dollars to cents, the export, the party journey and every refusal, partners, known and unconfirmed accounts, the switch off |
| Migration tests (`internal/db`) | Pass, with the five new foreign keys in the reviewed inventory |
| Route walks (`TestWriteRoutesHaveOperations`, `TestGuestReachesOnlyItsGrant`, `TestOnlyChatReachesTheModel`) | Pass |
| Chat command key, offline (`cmd/chat-eval`) | Pass; no case was added for the new kinds |
| `python tools/check_knowledge.py` | 0 errors, 1 warning (as before) |
| Browser: `delivery`, `party`, `guest-share`, `correspondence` specs | 10 of 10 pass. The rest of the browser suite was not run |

Timing, after every step (1,000-row register, a quarter assessed EOT
claims; no responses in the fixture):

| Path | Budget p50 / p90 | Measured p50 / p90 |
|---|---|---|
| `delivery_read` (store, `TestRegisterClaimsBudget`) | 100 / 250 ms | 33.3 / 37.3 ms (28.8 / 29.6 ms on 24 November) |
| `delivery_write` (store) | 100 / 250 ms | 1.9 / 2.1 ms |
| `delivery_read` (HTTP, `TestRegisterBudget`) | 100 / 250 ms | 36.4 / 37.7 ms |
| `delivery_write` (HTTP) | 100 / 250 ms | 12.2 / 34.0 ms |

The read is about 4 ms slower: it now also reads the project's responses
and addressees. A register with many responses was not timed,
`cmd/intake-bench` was not run, and no `/party` path was timed.
