# ST01-base tender material

The tender stage of 27 Corella Rise (a new two-storey house in Denistone),
for the tender simulation suite (`docs/plans/2026-11-27-tender-simulation-suite.md`).
Two packages run the same story: the head contract RFT (`trade.main_works`,
"Tenders close") and the structural engineering RFP (`consultant.structural`,
"Proposals close").

## The cast

Six invented firms on each package, one per role.

| Role | Main works | Structural | Does |
|---|---|---|---|
| A benchmark | Kestrel Built, $1,009,520 | Okoro Structural, $8,800 | Opens first, asks the one query, lodges after Addendum 2, acknowledges both |
| B revises | Marlow & Hext, $1,133,300 then $1,104,550 | Lindqvist, $9,800 then $9,480 | Lodges before Addendum 1, then a revised tender after Addendum 2 |
| C misses an addendum | Halvorsen, $960,350 | Castellan, $8,450 | Lodges between the addenda, acknowledges Addendum 1 only, one provisional sum, exclusions, 60-day validity |
| D late | Northgate, $1,095,550 | Varga, $9,700 | Lodges after the extended closing |
| E declines | Pellbrook Homes | Ashcombe Engineering | Opens the link; the PM records Declined with the reason in `cast.json` |
| F silent | Durand Constructions | Tierney Structural | Never opens the link |

All figures are ex GST. C is the lowest price on both packages and does not
conform, so the lowest conforming firm, and the award, is A. Standing tenders
are spread about 15% from lowest to highest.

## Files

- `cast.json`: firms (invented names, ABN-shaped numbers that fail the
  checksum, contacts, `example.com.au` emails), and the ordered timeline of
  each package with a relative label and a layer 3 minute.
- `addenda.json`: Addendum 1 (the response to A's query, without naming A)
  and Addendum 2 (Site plan A-101 Rev C, superseding Rev B, plus the
  extension: 5 working days in layers 1 and 2, 5 minutes in layer 3).
- `documents/Site plan A-101 Rev C.md`: the reissued drawing, filed into the
  project before Addendum 2 is issued.
- `tenders/<package>-<firm>-<n>.md`: each lodgement as the firm wrote it.
  `{{ref}}` and `{{date}}` are filled in when the file is rendered (the RFT
  or RFP number as issued, and the lodgement date in Sydney time).
- `expected/tender.json`: the answer key, written from the tenders after
  they were written: status, on time or late, the lodgement that stands,
  addenda acknowledged and to check, totals and line prices in cents by
  scope row (the RFT and RFP stage keys), exclusions, provisional sums,
  lowest conforming, award and contract sum, notices, and the entries the
  tender record must list.

## How layer 3 uses them

After `run.py` builds the project from `corpus/`, `harness/tender.py` creates
both packages, invites the six firms from `cast.json`, issues the request
and presses Release with closing 10 minutes ahead. It then plays each
timeline step at its minute: as the PM through the API, and as each firm
through the link read from that firm's own email in the SMTP sink. Each
tender is rendered from markdown to PDF or Word at lodgement. Addenda are
issued from `addenda.json`. After closing, `score_tender.py` checks the
invariants (E gets no addenda, D is late against the extended closing, no
figure leaks before closing, B's first tender is superseded) and scores the
readings against `expected/tender.json`.

Two points are provisional and need the owner: F (silent) gets no
unsuccessful notice because it never tendered, and C's Addendum 2 reads
"to check" after closing (tender plan D12).
