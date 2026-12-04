# Messages laid out as a mail client

5 December 2026. Lane B (layout), with one small read added in Go. The owner
asked for Correspondence's Messages tab to move closer to Gmail's layout:
not pixel for pixel, but its tried flow of a list of conversations and a
reading view. The owner gave a standing go-ahead to build it while away; the
choices below are mine, made against the owner's recorded table rules, and
are open to change.

## What the PM gets

Today Messages is one table, a row per message, each opening under its row,
with a package dropdown on every row. A conversation is spread over several
rows, the body opens in a narrow strip, and attachments are a bullet list.

After:

1. **A list of conversations.** One row per thread, newest activity first,
   at the table's 32 px height (owner, 7 November: rows never change
   height, no bold body text, no pills). Each row reads left to right:
   - who: the people in the thread ("me" for the team's own mail, a firm's
     name when the record links one, else the address, never a name the
     sender wrote: review LOW-3) and the count when there is more than one
     message;
   - marks in plain words, before the subject so a long preview never cuts
     them: Held (its reason on hover and read out; in full in the reading
     view), Not sent, Sending, and Jev's "Possible RFI · to check" when it
     is past the approved cut-off;
   - the subject (the first message's, so a reply's "Re:" never renames the
     conversation), then a grey preview of the newest message's words;
   - a paper clip when any message carries a file;
   - the package, as plain grey words;
   - the date: the time today, "5 Dec" this year, "5/12/25" before.
2. **One line above the list:** All · Received · Sent · Held (only when there
   is held mail), a search box that keeps the rows whose people, subject,
   preview, package or TR number hold the words typed, and the project's
   address with Copy, small and at the right.
3. **New message** as the view's one primary action, opening Send empty.
   Copy the address and New address… sit in the three dots.
4. **A reading view.** A row drills in, as a register row does: the
   breadcrumb back to Messages, the subject as the title, "‹ 3 of 12 ›" to
   step to the next conversation, Reply as the one primary action. The
   thread's messages stack oldest first; the newest is open and the others
   fold to one line (who, preview, date) that opens on a click. An open
   message shows a round initial, From with the address ("me" for the
   team's own, whose From is SiteWise's sending address), To and Cc, the
   date in full with how long ago, the TR number of one SiteWise sent, its
   words as text (never HTML), and its files as tiles (type, title or
   filename, number and revision) that open in the document viewer.
5. **Reply and Forward** under the newest message. Forward is new: Send
   opens with "Fwd:" on the subject, the message's filed attachments as its
   documents, and the original's From, Date and words quoted in the note,
   all for the PM to change before pressing Send.
6. **The message's own acts sit in the reading view**, not on the row:
   the package, Add to register, Record EOT claim or Notice of delay,
   Read as progress claim…, Add variation…, Not one; Accept and Discard on
   held mail; Retry on a send that failed.

What is cut: the In/Out and No. columns and the package dropdown on every
row (the direction is in the people, the TR number is in the reading view
and the search finds it, the package is grey words), the "Replied" mark
(the people say "me" once the team answered, and the count shows the
thread's length), and the inline strip.

## How chat runs it

Nothing chat does changes. Its reads (`messages`) are unchanged. Its `view`
moves keep working on message ids: select and show only mark the
conversations that hold those messages; open opens the conversation holding
that message in the reading view, with that message unfolded. Reply,
Forward and New message are all Send: chat prepares `mail.send` as a press
card (a forward is `mail.send` with the message's documents and a note) or
opens Send filled in. No new operation and no new write route.

## What calls what

The list is the existing `GET /projects/{id}/mail`. Go adds one field,
`snippet`: the first 300 characters of the stored body read in the same
query, folded to one line and cut to 160 characters in Go. Nothing calls
Jev or the model. The reading view reads one message with the existing
`GET /projects/{id}/mail/{msg}`, as today's open row does. Budget: the
existing `mail_read` row in `bench/budgets.json`.

What could fail: a thread whose messages were filed out of order shows them
by received time, as the server stamps them. A very long thread folds all
but the newest, so it stays one screen.

## Not in this

Read and unread (it needs a per-person record), stars, labels other than
the package, archive and delete (a filed or sent message is a record and is
never removed), rich text, and search inside bodies on the server.
