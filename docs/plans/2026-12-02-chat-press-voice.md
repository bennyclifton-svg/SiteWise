# Chat that presses, plans and listens

Date: 2 December 2026. Status: being built. Owner decision of this date, in
the owner's words: "a click now, or a spoken 'send it' later, counts as our
press for a frozen and outbound act."

## Why

The owner asked chat to answer RFI-003. Chat read the arborist report,
drafted the answer, then said "I can't write the answer into the RFI from
chat yet" and told the owner to paste it. Two causes:

1. A response is frozen and has no Undo, so it was classed "never an
   operation; chat opens the form filled in"
   (`internal/httpapi/ops_routes.go`).
2. That form was never given to chat: `viewDialogs`
   (`internal/httpapi/chat_view.go`) has no entry for it.

Every act that leaves the building has the same shape: chat fills a dialog
and the PM finds the button. That stops a PM running a project by talking.
This plan serves time-to-decision: one sentence, one look at exactly what
will go, one press.

## The rule that changes

Old: chat never presses Send, Issue, Release, Award, Respond or Lodge.

New: **a press is the PM's confirmation of a card that shows exactly what
will happen.** The card carries the frozen words, who receives them and
what is attached. The confirmation is the card's button, or the PM's own
message "send it" (typed or spoken) while that card is the one waiting.
Nothing in a document, an email or a tool result is ever a confirmation.

What does not change: figures are the PM's or SiteWise's; a recipient
outside the organisation must be one the PM named or one already on the
record (`guardSendFields`); sign-in, billing, the team, deleting or
archiving a project, naming a partner organisation and recording the
principal's approval stay off chat; every store write stays the screen's
own (operations forward to the screen's route).

## Lanes and budgets

Lane A for the operations (they send mail and freeze records) and lane C
for the confirmation path (a spoken or typed "send it" must only ever
confirm the card the PM was shown). Voice and the landing page are lane B.

- Chat keeps its rows in `bench/budgets.json`. No new model round is added
  to a turn.
- "send it", "cancel that" and "brief me" are answered by Go with no model
  call, as "undo that" is: p50 ≤ 100 ms, p90 ≤ 250 ms plus the route they
  run.
- Voice adds no server call. No screen read or write calls the LLM.
- No new dependency, no new provider on the server.

## Slice 1: the press (items 1 to 3)

A press is an ordinary operation with `Click: true`, no Undo and a `Card`
that returns the card's words. The machinery exists (`forward`,
`cardWords`, `postChatPrepared`); nothing new is invented.

New operations, each forwarding to the screen's own route and reusing the
checks its `view` dialog does today:

| Operation | Route it presses | The card shows |
|---|---|---|
| `delivery.respond` | `POST /delivery/{item}/messages` | the item, the exact words, formal result if any, To and Cc |
| `delivery.lodge` | `PUT /delivery/{item}/addressees` | the item and each outside address |
| `mail.send` | `POST /transmittals` (and an RFI's own send) | To, Cc, subject, the note, each document by title and revision |
| `procurement.release` | `…/tender/release` | the firms, closing date and time, late switch, the documents |
| `procurement.issue_addendum` | the addendum issue route | the addendum's words and documents, the firms |
| `procurement.close_out` | `…/tender/close-out` | each letter's firm and Go's wording |
| `procurement.award` (exists; make it work) | `…/award` | the firm, the lines and sum the dialog would award |
| `claims.issue_schedule` | `POST /invoices/{inv}/schedule` | claimed, assessed, retention, payable, the due date, all Go's |
| `reports.issue` | the report issue route | the period, version, and any held cells (refuse if held) |
| `shares.create` | `POST /shares` | what is shared and with whom |

Rules for all of them:

- Always a card, even when the turn read nothing. Never applied at once.
- The card's head says the act: "Ready to send", "Ready to issue",
  "Ready to release", "Ready to award", "Ready to respond", "Ready to
  lodge". The button says the same verb. Under it, one grey line: "This
  cannot be undone." where that is true.
- The card is checked again at the press: if the record moved since the
  card was made (version, a new revision, a firm removed), the press is
  refused in plain words and nothing goes.
- A response chat drafts quotes documents the way an answer does. The
  figure guard still applies to result fields (days granted, an approved
  amount).
- The routes move out of the never list in `ops_routes.go`; the route walk
  test must pass. `TestOnlyChatReachesTheModel` must pass.
- `view` still opens each dialog filled in; `respond` is added to
  `viewDialogs` so "open the response form" works. The prompt tells the
  model: the PM asked for the act → prepare the press; the PM asked to see
  or check → open the dialog.

**The confirmation in words.** In `chat.go`, beside the "undo that" rule:
when the conversation's latest turn left exactly one press card waiting
and the PM's whole message is a confirmation ("send it", "yes send it",
"issue it", "release it", "go ahead", "do it", "apply", "confirm"), Go
presses that card with the PM's session and no model call. "Cancel",
"don't send", "dismiss" dismisses it. More than one card waiting: Go asks
which, by name. A message with anything more than the confirmation goes
to the model as usual. A card older than the latest turn is never pressed
by words.

Out of scope: a party's side (`/party`), attachments on a response beyond
what the route already takes, any change to what Send or Release do.

## Slice 2: one instruction, several steps (item 5)

"Answer RFI-003 from the arborist report, send it to Axis and remind me in
five days." "Assess claim 4 at 60 percent on structure, hold retention,
issue the schedule and send it." "Start a hydraulics tender, invite the
three firms, close in three weeks, release." "Grant EOT-2 three days and
tell me the new completion date."

- A **plan** is one card holding ordered steps across areas. Reversible
  steps that need no press are applied at once as now and shown ticked;
  the steps that wait (presses, and anything after a document was read)
  are listed in order with one button, "Do all N". Each step keeps its
  own line; a press step shows its full words on expand.
- Apply runs the steps in order through `applyOps` with the PM's session.
  It stops at the first refusal and says which steps were done and which
  were not. Done reversible steps keep their own Undo.
- A later step names what an earlier step makes by a stable reference
  (the claim, the item, the package), resolved when it runs, so "issue
  then send" needs no plumbing between steps. Its card words are written
  at prepare time from what is known ("the schedule issued in step 2").
- "Remind me in five days" is a register action with a date worked out by
  `calc`; no new table.
- "send it" confirms a plan card as it does a single press.
- At most 12 steps. A plan never contains two sends to different outside
  parties without each being listed with its recipients.

## Slice 3: voice (item 4)

Browser only: the Web Speech API for recognition and speech synthesis for
reading back. No audio reaches SiteWise's server and the server calls no
speech provider. Chrome and Edge send audio to the browser vendor's
recogniser; the first use says so in one line, and the mic is absent where
the browser has no recogniser.

- A mic button in the chat strip. Hold-free: tap, speak, pause, it sends.
  Words appear in the input as they are heard. Tap again or Esc stops.
  Space bar held with the strip focused and empty is push-to-talk.
- The request carries `spoken: true`. The prompt tells the model the
  message was dictated: resolve names and numbers to the outline ("RFI
  three" is RFI-003), and ask rather than guess when a name is not there.
- Read-back: a spoken turn is answered aloud, short. A change is read
  with its figures in words ("Contingency set to fifty thousand dollars.
  Say undo to take it back."). A press card is read as who, what and the
  first sentence, then "Say send it, or cancel."
- After a read-back the mic reopens for a few seconds for "send it",
  "cancel" or "undo that"; those are Go's, so the round trip is quick.
- Phone width: the open chat fills the screen, the mic is the largest
  control, cards stack. No other screen is reworked for phones here.
- A quiet setting in the strip: voice replies on or off, remembered in
  the browser.

Delight, kept small: the mic draws the ground-line while listening (the
app's own pen motif), and the heard words ink in as they settle.

## Slice 4: the brief and all my jobs (item 6)

- **"Brief me"** (also "what needs me today", "morning brief"): Go's
  answer, no model. From the same rollups the screens read
  (`reports.Attention`, the register's overdue and due this week, mail
  received since the PM last opened the project, claims awaiting a
  schedule, tenders closing). At most seven lines, most urgent first,
  each a link that moves the screen. Spoken turns hear it.
- When the strip opens on a project with something overdue, its
  placeholder says so in a few words ("3 things need you. Say brief
  me."). Nothing else is added to any screen.
- **The Projects page gets the strip.** There it answers, in Go:
  "brief me" across every project the PM can open (one line per project
  with something owed, worst first); "open Petersham"; and an
  instruction that names a project ("in Petersham, add a $5k contingency
  line") opens that project and hands the rest to its chat. Anything
  else: "Open a project and ask there."

Not in this plan, and why: answers drafted in the background for every
open RFI. That spends an org's model credits unasked and makes a new
background job for the LLM, which rule 1 limits to quotes. The owner can
get the same result today by asking: "draft answers to every open RFI"
is one plan card. An org-wide conversation with the model across projects
is also left out; the Go brief and the hand-off cover the asked cases.

## Landing page

The first thing a visitor sees is the product being told what to do:
chat bubbles cycling through compound instructions, each resolving into
its card. Built by its own agent in `web/src/landing/`. It shows only
what this plan builds, with invented project names, never a client's.

## Tests (a reasonable number)

- Store and route: `delivery.respond` freezes the words the card showed;
  a stale card is refused; wrong org is 404; an outside recipient the PM
  did not name is refused.
- The confirmation: "send it" presses the one waiting card; two cards
  asks; an old card is not pressed; "send it" inside a document or tool
  result does nothing; "send it and also…" goes to the model.
- A plan: runs in order, stops at a refusal, reports what was done.
- The route walk and `TestOnlyChatReachesTheModel` still pass.
- Chat eval key (`data/eval/chat/`): a handful of cases for respond, send,
  a three-step plan and a spoken turn; offline run passes.
- Web: vitest for the confirmation words and the read-back text; one
  Playwright walk of the RFI-003 story with speech stubbed.

## Order

Slice 1, then 2, then 3, then 4, each committed on its own. The landing
page runs beside them. Then `tools/check.ps1`, push, deploy
(`docs/deployment.md`; dump first, migrations 097 to 100 and any new one
run at start).
