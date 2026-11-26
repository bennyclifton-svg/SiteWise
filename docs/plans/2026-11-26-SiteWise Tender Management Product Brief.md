# SiteWise Tender Management: Product Brief

Nov 26, 2026 · @Ben clifton

## Summary

Tender management takes a package from its issued RFT or RFP to award on one sheet: release to the invited firms, answer queries, issue addenda, receive tenders against a closing time, and close out. It is for a client-side PM running select tenders of three to five firms on Australian building projects.

SiteWise already writes the RFT and compares the tenders. The weeks in between are still run from the PM's inbox. This feature fills that gap, mostly by joining parts that are already built.

The five jobs:

- **Release** the issued RFT to every invited firm in one press.
- **Answer tender queries** once, for everyone.
- **Issue addenda**, numbered, to all tenderers, and see who has acknowledged them.
- **Receive tenders** with a time stamp against a closing date and time.
- **Close out**: clarify, award, tell the unsuccessful firms, keep the record.

Not in this version: expressions of interest, public (open) tendering, tenderer accounts, weighted scoring.

## What SiteWise already has

Most of the feature exists as separate parts. Read from `main` at `5f0303e` (24 November 2026).

| Need | Already built | Where |
| --- | --- | --- |
| Tender documents | RFP and RFT with Before issue checks, a frozen issue, transmittal and response form. The RFT already holds a closing date, validity days, the term that answers go to every tenderer as numbered addenda, and R1's addendum acknowledgement. | `internal/rfp`, `knowledge/rfp/skeleton-works.yaml` |
| Tenderer list | Invited firms on the Procurement row | `package_invitations` (052) |
| Issue to a firm, take its tender | A link per invited firm: it downloads the issued RFT and transmittal and drops its quote on its own cell. Opens are counted. Quotes are refused after award. | `guest_grants` (067), `internal/store/guest.go` |
| Sending | Send with a numbered transmittal sheet (TR-001), frozen and threaded. Sending has been on since 20 November 2026. | `QueueOutbound` in `internal/store/mail_send.go`, `web/src/SendDialog.tsx` |
| Who holds which revision | Each document lists who was sent it and who still holds an older revision | `internal/store/mail_holders.go` |
| Questions | Register rows for RFIs: numbered, due in working days, a With column, Send from the sheet | `internal/delivery`, `web/src/RegisterSheet.tsx` |
| Reading mail and tenders | Jev's `notice` pick on an email body, the proposal fan-out after filing, the tender pass | `internal/intake`, `internal/proposals`, `internal/tender` |
| Compare and award | As tendered, Adds and subs, the comparison report, Award with Undo | `web/src/tender`, `internal/store/awards.go` |
| What needs a look | One `Attention` function feeds the nav marks, chat and the project report | `internal/reports/attention.go` |

The gaps are narrow. Nothing sends the RFT to the invited firms as a set. The closing date is printed but not enforced. An addendum has no record. A tenderer's question has no home.

## Tender lifecycle and good practice

A construction tender runs in seven stages, and good practice at each comes down to one idea: every tenderer gets the same information at the same time, in writing.

1. **Prepare.** Shortlist three to five comparable firms. Check the documents before release: delaying release beats issuing documents that will need amending ([Victoria](https://www.buyingfor.vic.gov.au/tender-documentation-construction-guidance-36)).
2. **Release.** All firms get the same documents together. The documents state the closing date and time, how to lodge, the validity period and whether late tenders are accepted ([NZ Government](https://www.procurement.govt.nz/assets/procurement-property/documents/construction-tendering-construction-procurement.pdf), [NSW](https://www.info.buy.nsw.gov.au/buyer-guidance/source/notify-and-brief-the-market/changes-to-the-procurement-process)). As a benchmark, NSW's general minimum for government tenders is 25 to 30 calendar days ([NSW](https://www.info.buy.nsw.gov.au/buyer-guidance/source/notify-and-brief-the-market/run-tender-process)).
3. **Tender period.** One point of contact. No tenderer gets information the others do not. Questions are answered in writing to all, without naming who asked. Site inspections are offered to each firm.
4. **Addenda.** Every change is a numbered addendum to all tenderers, acknowledged in the tender. NSW says generally none within 5 working days of closing; if one is unavoidable, consider extending by at least 5 working days. Extend whenever an addendum materially affects the tender.
5. **Close and receive.** Receipt is time-stamped. A late tender is accepted only where the principal caused the lateness or no other tenderer is disadvantaged (NSW).
6. **Evaluate.** Check conformance: returnables, addenda acknowledged, departures. Level the prices. Clarify with one tenderer in writing. A mistaken or abnormally low price gets the chance to confirm or withdraw (NZ Government).
7. **Award and close out.** Accept inside the validity period, tell unsuccessful firms promptly, and keep the record.

The ethics behind this are set out in [AS 4120-1994 Code of tendering](https://store.standards.org.au/product/as-4120-1994), which Standards Australia lists as current and the [Institute of Architects](https://acumen.architecture.com.au/project/core-architectural-services/contractor-selection/tenders---receiving--selecting/) tells its members to follow. The government rules above are a benchmark for private select tenders, not an obligation. SiteWise's own tendering guide (`data/reference/clerk/data/seed/procurement-tendering-guide.md`) says the same and names the common failures: a question answered by phone to one firm, and a large addendum two days before closing with no extension.

## Feature scope

Everything sits on one Tender sheet per package, opened from its Procurement row into the middle panel. There is no new left-nav entry. The same flow serves a consultant RFP, worded "Proposals close".

### 1. Release

- The PM sets the closing date and time, checks each invited firm has a contact email, and presses Release.
- Each firm gets its own email: the issued RFT, the transmittal and its own link. Firms are never copied on each other's mail.
- The firm's cell moves from Invited to Sent, then Opened when the link is used. The PM can mark a firm Declined.

### 2. Tender queries

- A tenderer's question becomes a numbered query (TQ-3) on the register with a due date. It arrives by email, or the PM types it in after a phone call.
- The answer is written once and goes to every firm in the next addendum, with the asker's name left off.

### 3. Addenda

- Add addendum holds any of three things: answers to queries, new or revised documents, a new closing time.
- It is numbered per package (Addendum 2), frozen on issue, and printed as a one-page notice with its attachments.
- One press sends it to every firm on the package and lists it on each firm's link page.
- Inside 5 working days of closing, SiteWise warns and offers to extend the closing date by 5 working days.
- The sheet shows, firm by firm, who has opened and who has acknowledged each addendum.

### 4. Receive and close

- A tender dropped on the firm's link is stamped with the server's time and takes the firm's cell. The firm sees a receipt. Tenders sent by email follow once project email intake is on.
- At the closing time the package shows Closed. A later tender is flagged Late and stays out of the comparison until the PM admits it with a reason.
- A tender that does not acknowledge every addendum is marked "to check".

### 5. Evaluate and close out

- The price tables, comparison report and Award stay as built.
- A post-tender clarification is a question to one firm about its own tender. It is sent from the sheet and kept on that firm's thread.
- After Award, a notice to each unsuccessful firm opens filled in, one per firm, and open links are withdrawn.
- Tender record: one PDF of who was invited, what was sent and when, addenda, queries, receipt times and the award.

### Statuses

Statuses are worked out from the records, never typed.

- **Package:** Draft, Issued, Out to tender, Closed, Awarded.
- **Firm:** Invited, Sent, Opened, Tendered, Late, Declined, Withdrawn.

### Out of scope for version one

Expressions of interest and prequalification. Public tendering. Tenderer accounts. Automatic reminders (only the PM's press sends). Sealed opening at close. Weighted scoring. Best-and-final-offer rounds. Site visit bookings.

## Rules the product enforces

These eight rules are the feature's probity. Each is enforced by the product, not left to the PM's memory.

1. **Same information, same time.** An addendum always goes to every firm on the package. There is no per-firm addendum.
2. **Tenderers never see each other.** Separate emails, no shared To or Cc, questions shown without the asker, and a link page that shows a firm only its own package.
3. **Answers go to all.** During the tender period a query is answered through an addendum. The one exception is an answer commercially sensitive to the asker, which the PM marks private with a reason.
4. **No late change without time.** An addendum inside 5 working days of closing brings a warning and an offered extension. An extension is itself an addendum to all.
5. **Closing is a time, and the server keeps it.** Receipt time is the server's. Late is flagged, never silently accepted or silently refused; the PM decides and gives a reason.
6. **Issued means frozen.** The issued RFT, each addendum, every sent message and every received tender are never edited or deleted. The existing mail and issue rules already hold this.
7. **Every addendum is acknowledged.** A tender that misses one is marked "to check" before it can be compared.
8. **Only the PM's press sends.** Chat may fill in Release, an addendum or a notice. It never presses the button.

## Build approach

The build is mostly wiring: one new record (the addendum), a few fields, one sheet, and no new Jev call. Lane A for the records; lane C wherever mail leaves or a guest link is touched.

### What reads what

- **Go** does release, numbering, closing, the late flag, statuses, who holds which addendum and the tender record. Working days come from `program.BusinessDayAfter`. No screen read or write calls Jev or the model.
- **Jev** is used in two places, both joined to a call that already runs. First, the existing `notice` pick on an email body: when the sender is an invited firm on a package out to tender, an RFI pick shows as "Possible tender query". Second, addenda acknowledged in a returned tender: Go's cited-number rule ("Addendum 2") first, then one pick added to the existing proposal fan-out for what the rule leaves open. Both are proposals, amber "to check" until the owner approves a cut-off. The plan must cite TypeSafe's patterns and confidence pages, as `AGENTS.md` requires.
- **Chat's model** drafts wording only: an addendum answer, a reminder, an unsuccessful notice. It opens the dialog filled in.

### What is new

| New | Why an existing part cannot carry it |
| --- | --- |
| Table `package_addenda`, with per-firm acknowledgement | An addendum is a numbered, frozen record per package. A transmittal is per message. |
| Package fields: closing time, released at, closed at | The RFT holds a closing date only, as report text |
| Invitation fields: contact email, declined | An invitation holds a firm and a time |
| Register kind `tender_query`, linked to package and firm | Today's RFIs go out from the PM |
| Late flag and admit reason on a submission | Receipt is recorded as a date, with no closing to test against |
| Tender sheet; Release and Add addendum dialogs on `ConfirmDialog` | No screen shows a package's tender period |
| Link page: closing time, addenda list, closed state | The page shows the RFT and a quote box only |

Every new write route is classed in `internal/httpapi/ops_routes.go`. `Attention` gains three rules: closing within 2 working days, a firm that has not opened its link, a query past due.

### Slices

1. **Release.** Closing time, release to the invited firms, statuses, attention rules. Needs only sending, which is on.
2. **Receive and close.** Time-stamped receipt through the link, the receipt notice, the late flag, Closed.
3. **Addenda.** The record, issue, send to all, the link page, the extension, acknowledgement.
4. **Queries.** The register kind and matching by email. Needs project email intake, which `docs/deployment.md` records as off.
5. **Close out.** Clarifications, unsuccessful notices, the tender record PDF.

Slices 1 to 3 deliver the request with no dependency on inbound mail: the PM types a query into an addendum until slice 4 lands.

### Speed budgets

Tender sheet reads and writes stay at p50 100 ms and p90 250 ms. Release and Issue addendum answer inside the existing `transmittal_send` budget and mail goes out in the background. Filing and the proposal read keep their current budgets.

## Open questions

Eight owner decisions shape the plan. The recommended default is in brackets.

- [ ] **Late tenders.** \[Flag, and the PM admits with a reason; the RFT states the rule.\] Alternative: the link refuses after closing.
- [ ] **Closing time.** The RFT holds a date only. \[A required time at Release, with no assumed default.\]
- [ ] **Form of an addendum.** \[A one-page notice with attachments. The RFT is re-issued only when its scope lines change.\]
- [ ] **More than three firms.** The row has three Firm cells. \[The Tender sheet lists every invited firm; the row shows three and a count.\]
- [ ] **Link life.** A firm's link now expires after a set number of days. \[Live until award or withdrawal instead.\]
- [ ] **Reminders.** \[None automatic. Attention flags a quiet firm and Send opens filled in.\]
- [ ] **Sealed opening.** \[Off in version one. Later, an option per package: prices hidden until closing, then an opening record.\]
- [ ] **Project email intake.** `docs/deployment.md` records sending as on and intake as off. Confirm whether intake is now live; slice 4 depends on it.

## Sources

- [AS 4120-1994 Code of tendering](https://store.standards.org.au/product/as-4120-1994), Standards Australia. Status taken from the store listing; the standard's text was not read for this brief.
- [Changes to the procurement process](https://www.info.buy.nsw.gov.au/buyer-guidance/source/notify-and-brief-the-market/changes-to-the-procurement-process), buy.nsw: addenda timing, extensions, late submissions.
- [Run the tender process](https://www.info.buy.nsw.gov.au/buyer-guidance/source/notify-and-brief-the-market/run-tender-process), buy.nsw: minimum tender periods.
- [Tender documentation, Construction Guidance 3.6](https://www.buyingfor.vic.gov.au/tender-documentation-construction-guidance-36), Buying for Victoria.
- [Construction tendering quick reference](https://www.procurement.govt.nz/assets/procurement-property/documents/construction-tendering-construction-procurement.pdf), New Zealand Government Procurement, October 2019.
- [Tenders: receiving and selecting](https://acumen.architecture.com.au/project/core-architectural-services/contractor-selection/tenders---receiving--selecting/), Australian Institute of Architects Acumen. Introduction only; the rest is for members.
- SiteWise repository: `PRODUCT.md`, `AGENTS.md`, `docs/deployment.md`, `docs/plans/2026-11-11-procurement-invited-firms.md`, `docs/plans/2026-11-17-guest-access.md`, `docs/plans/2026-11-17-correspondence-transmittals.md`, `knowledge/rfp/skeleton-works.yaml`.
