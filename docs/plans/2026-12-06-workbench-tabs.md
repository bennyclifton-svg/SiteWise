# Workbench tabs and the shell (option A)

Owner decision, 6 December 2026, after three mock-ups
(claude.ai artifact "SiteWise navigation: three options"; the owner chose A
and the sub-view board beside it). Lane B: layout and navigation in the
browser. No server path, no migration, no Jev, no LLM.

## The problem

Opening a document or a register sheet covers the section. Clicking any
section in the left nav throws the document away (`showView` clears
`openDocument` and `registerItem`), so the only way back is to find it again
in the documents panel.

## The shell

Three columns, each full height:

| Left nav | Middle | Documents |
|---|---|---|
| full (200 px), icons only, or hidden | header, tab row, the view, the chat strip | shown or hidden; width dragged as today |

- The left nav and the documents panel both run from the top of the window
  to the bottom. The header sits over the middle column only.
- The header is a little shorter than today (about 8 to 10 px less). It holds
  the left-nav toggle at its left end, the project name and address, and the
  documents toggle at its right end: two matching icons, mirror images.
- Left-nav toggle cycles full, icons, hidden. Keyboard: Ctrl+B. Documents
  toggle: Ctrl+Alt+B. Both choices are kept in localStorage. Neither key
  acts while focus is in a text field.
- Icons only: the six section icons with their counts as dots, a chat icon
  that opens the nav full (the chats list), and the account. Hidden: no
  column at all; the header toggle brings it back.
- Below the shell's existing narrow breakpoint (1100 px) the shell keeps its
  narrow behaviour; the tab row scrolls sideways.

## The tab row

One row under the header, over the view.

- **The first tab is the section** chosen in the left nav: its icon and
  name, and for Cost Plan and Correspondence its sub-view in grey ("Cost
  Plan · Claims / Invoices", "Correspondence · Messages"). It never closes.
  Clicking a section in the left nav changes this tab and shows it; open work
  tabs stay.
- **Work tabs follow it**, one per thing opened, in the order opened:
  - a document (the viewer);
  - a register item: an RFI, EOT claim, notice, letter, variation claim,
    instruction, consent condition, or a tender query (the register sheet);
  - a payment schedule (the claim's sheet);
  - a mail thread from Messages.
  A row that opens nothing today does not become a tab.
- A work tab shows its number or short name (A-101, RFI-003, PC-4 payment
  schedule, Mail · subject) and a close ×. An amber dot shows a document
  with drawn comments not yet sent.
- Opening something already open shows its tab. Opening a document from the
  documents panel, from a link, from chat or from a message opens a tab.
  The viewer's previous and next (Alt+↑, Alt+↓) change the document in the
  current tab, not a new tab.
- At most ten work tabs. The eleventh closes the oldest one that is not
  showing and has no unsent comments.
- Closing the active tab shows the tab to its left (the section tab last).
  The viewer's close (×, Esc) closes its tab. The "Back to …" breadcrumb a
  document or sheet shows when opened from a message or a row still works:
  it closes the tab and shows where it came from.
- Keys: Alt+W closes the active work tab; Alt+[ and Alt+] move to the tab
  before and after. (Ctrl+W and Ctrl+Tab belong to the browser.)
- The open tabs and the active one are kept per project in localStorage
  (`sitewise.tabs.<project>.v1`) and restored on reload, dropping any whose
  record is gone. The section stays in the URL as today.
- Only the active work tab is mounted. A section stays mounted once opened,
  as today, so a section keeps its scroll and filters while a document is in
  front.

## Sub-views

Cost Plan (Cost Plan, Claims / Invoices, Variations) and Correspondence
(Register, Messages) keep their sub-views inside the page, never in the left
nav (owner, 6 December 2026).

- The sub-views are one segmented switcher at the left of the page's head
  row, under the tab row, with their counts on it (claims due, held mail).
  The page's three dots stay at the right end of that row.
- The section's big title is dropped on these two pages: the tab names it.
  Other sections keep their heading as today.
- The section tab remembers the sub-view, so coming back from a document
  lands where the PM left (Claims, Messages).
- The register's kinds stay filter chips over its one table.

## Chat

- Chat stays the strip at the foot of the middle column. Open, it rises over
  the active tab; the tab row stays visible.
- Chat sees the active tab as the screen: the section, or the open document
  or register item, sent as ids as today.
- Its `view` moves work through the tabs: "show" picks a section (the
  section tab), "open" a document or register item (a work tab). No new
  operation, no new route.

## Speed

Every switch is in the browser with data already loaded: no request on a
tab switch, a section switch or a panel toggle. Budget: a tab or section
switch paints in 100 ms p90 on the Seven Hills sample (a Playwright timing,
not a server bench row).

## Out of scope

Side-by-side split (option B), dragging tabs to reorder, pinned or preview
tabs, a tab for a tender page or a variation without a sheet, sub-views in
the left nav.

## Done

- Opening A-101, going to Program and back leaves A-101 open in its tab.
- Both panels hide and show from the header and the keys, and stay as left
  after a reload; with both hidden the middle is the full width.
- Cost Plan and Correspondence show the switcher; the section tab carries
  the sub-view.
- Payment schedules, register items and mail threads open as tabs.
- The specs for the viewer, comments, register, mail, claims and chat pass,
  updated where they relied on a section click closing a document.
