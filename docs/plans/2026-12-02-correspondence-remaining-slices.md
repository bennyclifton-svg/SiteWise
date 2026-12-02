# Correspondence between parties: the remaining slices

Date: 2 December 2026. Status: steps A to E built the same day, in the main
tree, uncommitted and not deployed; step F is not built. Section 7 lists
where the build departs from this plan. Evidence:
`docs/evidence/2026-12-02-correspondence-remaining-slices.md`. Outside
people (steps D and E) are off until a server sets `SITEWISE_PARTIES=1`.
Direction: `docs/plans/2026-11-23-correspondence-between-parties.md` (owner
decisions 1 to 35, section 18's answers, section 19). This note turns what
that direction left unbuilt into steps. Where the two disagree, the
direction wins, except for the departures listed in section 3.

Read first: `AGENTS.md`; `docs/decisions.md` sections
`2026-11-23-correspondence-between-parties` and `2026-11-17-guest-access`.

## 1. What is left, in build order

| Step | What a person can do when it is done | Lane |
|---|---|---|
| A | Any item takes responses; the latest result stands; settle and reopen; a responder; instructions and variation claims are items; Cost Plan variations and progress claims show in the one list | A |
| B | Raising is pre-filled; "Another like NOD-6"; an EOT claim points at its notice; a raised item goes out through Send | A, B |
| C | Group the list, see last activity, export one item as a PDF | B |
| D | Address an item to an outside email; they open it from the link, sign in from a second emailed link, see their own list, reply and raise items | C |
| E | Partners at two levels | C |
| F | An emailed reply to a notice lands on the item | C |

Steps A to C change nothing about who can read what. D to F are the first
time one organisation reads another's rows, and section 5 is their
security review. D to F are built and tested locally and are **off on a
server until it sets `SITEWISE_PARTIES=1`**. Deploying is the owner's call.

## 2. Outcome and why

One list of what is owed, for every kind of item, in either direction, that
both sides can read and answer. It serves time to decision (one act answers
a claim) and answer trust (the record is made by the party who raises or
answers it, then frozen). Filing speed is untouched: an attached document
is filed as any other.

## 3. Design choices this plan makes

Each answers a question section 16 of the direction left for the tree.

1. **A response is a row in a new table, `item_messages`, not in
   `mail_messages`.** `mail_sent_shape` makes every mail row either a
   webhook receipt or a numbered transmittal; a response typed in SiteWise
   is neither. A message is frozen by trigger, as mail is. An email on the
   item's thread still shows beside it, read from `mail_messages`.
2. **The standing result stays where the totals already read it**
   (`details.result` on the row). A formal response writes the message and
   the row in one transaction; earlier formal responses show as superseded.
   `DaysGranted` and `completionOf` do not change.
3. **Who an item is addressed to is its own table, `item_addressees`**
   (email, role: raiser, responder, to, cc). Sight for a party is a join on
   it, so it cannot live in `details`.
4. **A grant is one row in `project_grants`**: host org, project, grantee
   org, level (`party`, `register`, `project`). A party's grant is made when
   they first sign in from an item's link.
5. **The first link is a guest link** (`guest_grants`, new kind `item`):
   it opens one item, read-only, through `/guest`, and nothing else. This
   is section 18's answer 5.
6. **Signing in takes a second emailed link** (single use, one hour), sent
   to the addressed address when the person presses Reply. The direction
   said "one click"; a forwarded first link must not become the addressee's
   account, so the click that makes the account has to be one only the
   addressee can receive. The account has no password until they ask for
   one through the existing reset.
7. **Party routes are `/party/...` only.** Every one goes through one
   function, `partyGrant`. No member route changes. A party's own member
   session (their own organisation) is what signs them in; the grant is
   what admits them to the host's project.
8. **Whole-project partners get the register, every message and every
   document through `/party`, and no more.** The direction says such a
   partner sees "everything the host sees" and also that no member route
   learns to cross organisations. Cost Plan, Procurement, Program and
   Report for a partner would need one or the other rule to give. That is
   the owner's choice and is not built here.
9. **Variation claims.** A Cost Plan variation needs an award. So a
   variation claim is a register kind (`variation_claim`, VC-n) holding what
   was claimed. Where the contract is live the host presses "Add to Cost
   Plan", which runs the existing variation create and links the two; from
   then the figures are the Cost Plan's. Cost Plan variations and progress
   claims that did not start as items appear in the list as read-only rows
   that open their Cost Plan record. Nothing is copied.
10. **The approval limit** is a project term in dollars. An "approved at an
    amount" result above it is recorded as waiting and does not stand until
    a host owner (or, after step E, a whole-project partner) records the
    principal's approval. EOT and progress claim assessments are never held.
11. **Notification mail** goes as account mail (link only, no attachment,
    no TR number): one per event, to those addressed, rate-limited per
    sender and per project. The host's own press of Lodge is the press for
    the first notice; a party's submission notifies without one (direction,
    section 13).
12. **The type list is data**: `knowledge/correspondence/types.yaml` holds
    each type's label, prefix, guidance per field, standard wording, result
    options and SiteWise's default period. Go keeps the kind constants and
    the rules; the file holds words and options. No clause numbers.

Not in this plan: a party lodging a progress claim (typing on the
contract's lines or uploading a PDF, decision 30), the builder's own time
bar for lodging, wet-day allowances, separable portions, joining one firm's
people into one organisation, and a party's upload of attachments beyond
the limits in step D.

## 4. Steps

Budgets: register reads and writes stay on `delivery_read` and
`delivery_write` (100 / 250 ms). New rows: `item_respond` 100 / 250,
`item_export` 300 / 1,000, `party_read` 100 / 250, `party_write` 150 / 300,
`party_link` 150 / 300. No step calls Jev or the model.

### Step A: responses, results, responder, the new kinds

Migration `098_item_messages.sql`:

- `item_messages`: org, id, project, item, author (user id, org id, name,
  email as written), body (≤ 20,000), formal, result jsonb, to and cc
  address arrays, document ids, created_at, superseded_by. Frozen by
  trigger except `superseded_by`. Captured for nothing: a message is not
  undone, a later one supersedes it.
- `item_addressees`: org, project, item, email (lower), name, role,
  party_org_id (null until claimed), unique per item, email and role.
- Kinds `instruction` and `variation_claim` join the kind check and the
  numbered check; status `held` joins the status check.
- `delivery_settings.approval_limit_cents`.

Go:

- `internal/delivery/types.go`: load and check the type list.
  `internal/delivery/claims.go`: `InstructionDetails`,
  `VariationClaimDetails`, prefixes INS and VC, a `Result` shared by kinds
  (outcome, days granted, amount, reasons, assessed on, held).
- `internal/store/item_messages.go`: `Respond` (message, and for a formal
  one the row's result and status, one transaction, version checked),
  `ItemThread`, `SetAddressees`, `Settle`, `Reopen`, `ApproveHeld`.
- `internal/store/delivery_register.go`: the read adds `messages`,
  `responder`, `last_activity` per row and the read-only Cost Plan rows.
- Routes: `POST /projects/{id}/delivery/{item}/messages`,
  `POST .../{item}/settle`, `POST .../{item}/reopen`,
  `POST .../{item}/approve`, `POST .../{item}/variation`. Operations:
  `delivery.settle` and `delivery.reopen` (Undo: they are status edits);
  a response is not an operation: chat opens the response form filled in
  and the person presses Send, as with Issue.
- `reports.Attention`: instructions and variation claims overdue; a held
  result.

Screen: the sheet's message band becomes a thread (who, when, to whom, the
result as a chip, superseded ones struck through) with Reply and Respond;
Settle and Reopen in its head; a Responder line in Particulars.

Tests: result rules per kind; latest stands; a response on a withdrawn item
refused; wrong org refused; held above the limit and approved; Cost Plan
rows present and read-only; the budget test extended.

### Step B: raising

- `GET /projects/{id}/delivery/prefill?kind=&like=`: recipients and
  responder from the raiser's last item of that kind, else the project's
  terms; the subject in the type's pattern; the due date. Go only.
- The grey row's "Add as" opens the sheet as a raise form: guidance from
  the type list in each empty field, standard wording, the due date and
  how it was worked out before Lodge. "Another like …" in a row's menu.
- An EOT claim picks its notice of delay (`notice_id`, already in
  details); a variation claim's time is "Raise the EOT claim", which opens
  one linked back (`details.variation_item_id`).
- Send for any numbered item: `transmittalBody.item` generalises `rfi`
  (`store.ItemToSend`, `LinkItemMessage`).

### Step C: views and export

- Group by (none, type, with, status) and a Last activity column, kept in
  the browser beside the column order; chat's `view` takes `group`.
- `GET /projects/{id}/delivery/{item}/export?format=pdf|zip`: the item, its
  thread and results through `internal/export`; the zip adds the attached
  documents.

### Step D: outside people

Migration `099_parties.sql`: `project_grants`; `guest_grants` kind `item`
with `item_id`; `party_signins` (hashed single-use token, email, grant,
expires); `users` rows may have no password (already allowed).

- Lodge with an outside address: an addressee row, an `item` guest link per
  address, one notice mail each. Limits: 20 new outside addresses per
  member per day, 200 notices per project per day.
- `/guest` (kind `item`): the item's particulars and the messages addressed
  to that address, read-only. `POST /guest/signin` mails the sign-in link
  to the grant's address (3 per address per hour); the answer is the same
  whether or not it was sent.
- `POST /party/session`: the token makes (or finds) the account and its
  organisation, records terms acceptance, claims that address's addressee
  rows, makes the `party` grant and starts a member session.
- `GET /party/projects`, `GET /party/projects/{id}/items`,
  `GET .../items/{item}`, `POST .../items` (RFI, letter, notice of delay,
  EOT claim, variation claim), `POST .../items/{item}/messages` (a reply;
  formal only from the responder), `GET .../items/{item}/export`,
  `GET .../documents/{doc}/file` (attached documents only).
- A party's write is recorded in `project_changes` with via `party`.
- A project with a grant is archived, never deleted.
- The party's page: their projects, their list ("waiting on you" first),
  the item sheet. No chat, no workbench.

### Step E: partners

- Host: `POST/GET/DELETE /projects/{id}/partners` (owner only): name an
  organisation by a member's email and a level.
- `register`: every item and every message except those addressed only
  within the host's side; documents of design classes only.
- `project`: every item, message and document; may record the principal's
  approval of a held result.

### Step F: replies by email

Notice mail carries `Reply-To` the project's mail address and the item's
label in the subject. An authenticated sender who is an addressee on that
item is admitted (`MailOutsideAdmitted`), and Go's cited-label rule puts
the message on the item's thread. Only if mail in is on.

## 5. Security review of steps D to F

| Threat | Answer |
|---|---|
| A party reads another project, or the host's other rows | `/party` routes take the host org from the grant row, never from the request; every store read joins `project_grants` and `item_addressees`. A test walks every `/party` route with a grant on project A against ids from project B and from unaddressed items and requires 404 |
| A party session reaches member routes on the host's project | Unchanged code: member routes scope to the session's own org. The existing walk (`TestGuestReachesOnlyItsGrant`) gets a party case |
| A forwarded first link | Opens one item read-only. It cannot reply or sign in: the sign-in link goes only to the addressed address |
| The sign-in link is taken | Single use, one hour, hashed at rest, in the URL fragment, exchanged by POST with the origin checked |
| An address that already has an account | The token signs that account in (it proved the address); no second account is made. An unverified password account with that address is not signed in: the person is told to sign in |
| Mail abuse through "address anyone" | Limits per member and per project; link-only mail; the subject and names are escaped; no body text from the item is mailed |
| Enumeration | One answer for sent and not sent; one error sentence for every dead link, as `/guest` |
| A formal response moves the host's figures | Only from the named responder, only on that item, version-checked, recorded with the actor in `project_changes` and frozen; the host can supersede it |
| A party floods a project | 60 writes per party org per project per hour; body and address caps in the schema |
| The host deletes what a party relies on | Delete refused while a grant exists; archive keeps `/party` reads working |
| A register partner sees commercial documents | Allow-list of design classes, not a deny-list; a new class is hidden until listed |
| The feature ships half-reviewed | Off unless `SITEWISE_PARTIES=1`; with it off every `/party` route and the `item` guest kind answer 404 and Lodge refuses an outside address |

What this review is not: an independent review. One should read the
`/party` handlers and `partyGrant` before the switch is set on the live
server. A construction lawyer should still confirm that lodging here counts
as service (direction, section 14).

## 6. How chat runs it

Chat raises an item through `delivery.add` with the new kinds, settles and
reopens with Undo, sets the approval limit through `delivery.settings`,
groups the list through `view`, and opens the response form or Send filled
in. It never sends a response, never lodges to an outside address without
the person's press, and has no part in `/party`.

## 7. Where the build departs from this plan

- **The first link is its own table** (`party_links`), not a new kind of
  `guest_grants` (design choice 5). It follows the guest pattern (a hashed
  token in the fragment, a POST exchange, an HttpOnly SameSite=Strict
  cookie on its own path, one answer for every dead link) and leaves the
  live tender links' code untouched.
- **No new budget rows.** A link open is timed as `guest_open`, a party's
  reads and writes as `delivery_read` and `delivery_write`, and the item
  export as `report_export` (100 / 250 ms), each tighter than or equal to
  what section 4 named.
- **Settle and Reopen are the existing Close and Reopen** (a status edit
  with Undo). There are no settle, reopen or prefill routes, and no `held`
  status: a held result is a flag Go sets on the result while the claim
  stays open.
- **Pre-filling is in `delivery.add`** (`like`, and the last item of the
  kind), so chat has it too; the grey row is still where an item starts.
- **A party's write is not a `project_changes` row.** The item's raiser
  row and each message's author record who acted; a party's formal
  response is recorded against the host's member who named them, with the
  party as the message's author.
- **Notice limits** are 60 notices a member a day and 200 a project a day,
  not a count of new addresses.
- **A migration was added**: 100, a trigger that refuses deleting a lodged
  item (Undo of its add included).
- **Not built from steps A to E**: Cost Plan variations and progress
  claims as read-only rows in the list (choice 9); the zip export; chat
  grouping the list; documents for partners; a party's attachments.
- **Step F** is not built.

## 8. Done

Each step ends with `go test -count=1 -p 1 ./...` (known failures aside),
the budget tests, `tsc`, and an evidence note in `docs/evidence/`.
`AGENTS.md`, `PRODUCT.md` and `docs/decisions.md` are brought up to date
when the last built step lands.
