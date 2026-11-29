# Tender simulation, layer 3: 20261129-001728-tender-assembly

Mail: SMTP sink, 45 messages saved as .eml. Every figure below is from this run's files; nothing is blended.

## Harness workarounds (each is a finding)

- trade.main_works: issue route refused (unreviewed_clauses); draft marked issued in sitewise_synth as e2eserver /__e2e/issue-rft does, with the draft's exported PDF as the issue file
- consultant.structural: issue route refused (unreviewed_clauses); draft marked issued in sitewise_synth as e2eserver /__e2e/issue-rft does, with the draft's exported PDF as the issue file
- own.landscaping: the own RFT was filed kind=commercial (Jev), so Release refused it as a fee proposal, quote or tender; the PM corrected its kind to contract in Documents (PUT /documents/{id}/fields/kind)

## Invariants

| # | Invariant | Result |
|---|---|---|
| 1 | Same information, same time | pass |
| 2 | Closing is the server's | pass |
| 3 | Late follows the switch | pass |
| 4 | Held and sealed (leak sweep) | pass |
| 5 | Frozen | pass |
| 6 | Only the PM's press sends | pass |
| 7 | A link opens one firm's page | pass |
| 8 | Award from priced cells; Undo restores | pass |
| 9 | Own document: the frozen list only | pass |
| 10 | Own document: the own RFT is not commercial | fail |
| 11 | Own document: Release ready without any RFP | pass |
| 12 | Own document: sealed until closing | pass |

## Readings (counts)

| Outcome | Count |
|---|---|
| addenda_acknowledged:right | 7 |
| exclusion:right | 3 |
| firm:right | 7 |
| line:right | 63 |
| total:right | 7 |

### trade.main_works

| Firm | Total expected | Total read | Lines right/of | Addenda | Exclusions |
|---|---|---|---|---|---|
| A Kestrel Built Pty Ltd | 100952000 | 100952000 (right) | 12/12 | [1, 2] (right) | none keyed |
| B Marlow & Hext Constructions Pty Ltd | 110455000 | 110455000 (right) | 12/12 | [1, 2] (right) | none keyed |
| C Halvorsen Building Group Pty Ltd | 96035000 | 96035000 (right) | 12/12 | [1] (right) | right, right |
| D Northgate Residential Pty Ltd | 109555000 | 109555000 (right) | 12/12 | [1, 2] (right) | none keyed |

### consultant.structural

| Firm | Total expected | Total read | Lines right/of | Addenda | Exclusions |
|---|---|---|---|---|---|
| A Okoro Structural Pty Ltd | 880000 | 880000 (right) | 5/5 | [1, 2] (right) | none keyed |
| B Lindqvist Engineering Pty Ltd | 948000 | 948000 (right) | 5/5 | [1, 2] (right) | none keyed |
| C Castellan Engineers Pty Ltd | 845000 | 845000 (right) | 5/5 | [1] (right) | right |

## Timings against bench/budgets.json

| Path | Samples | p50 ms | p90 ms | Budget p50/p90 | Within |
|---|---|---|---|---|---|
| account | 2 | 2.6 | 3.3 | no row |  |
| award_write | 8 | 59.5 | 83.4 | 200.0/500.0 | True |
| cost_plan | 6 | 10.0 | 27.3 | no row |  |
| documents | 24 | 7.8 | 23.7 | no row |  |
| filing | 3 | 18.0 | 21.8 | no row |  |
| guest_lodge | 12 | 24.0 | 34.3 | 3000.0/6000.0 | True |
| guest_open | 56 | 20.5 | 36.2 | 100.0/250.0 | True |
| guest_question | 2 | 33.9 | 34.9 | 100.0/250.0 | True |
| invoices | 13 | 18.4 | 26.9 | no row |  |
| mail | 13 | 5.1 | 15.9 | no row |  |
| mail_delivery | 15 | 625.0 | 690.6 | 3000.0/10000.0 | True |
| packages | 2 | 17.8 | 27.5 | no row |  |
| price_table_tender | 23 | 17.8 | 56.4 | 150.0/300.0 | True |
| probe | 1 | 44.1 | 44.1 | no row |  |
| procurement_row | 1 | 5.8 | 5.8 | no row |  |
| report | 11 | 29.6 | 42.1 | no row |  |
| report_create | 1 | 23.8 | 23.8 | no row |  |
| report_draft | 1 | 55.5 | 55.5 | no row |  |
| report_edit | 6 | 54.5 | 130.7 | no row |  |
| reports | 6 | 1.5 | 7.0 | no row |  |
| tender_addendum | 4 | 71.5 | 86.9 | 200.0/500.0 | True |
| tender_close_out | 2 | 24.5 | 28.2 | 200.0/500.0 | True |
| tender_create | 2 | 10.4 | 13.7 | 100.0/250.0 | True |
| tender_edit_record | 36 | 4.1 | 24.8 | 100.0/250.0 | True |
| tender_patch | 7 | 19.6 | 33.7 | 100.0/250.0 | True |
| tender_record | 3 | 13.7 | 26.5 | 100.0/250.0 | True |
| tender_release | 3 | 113.8 | 130.0 | 200.0/500.0 | True |
| tender_sheet | 99 | 10.4 | 26.1 | 100.0/250.0 | True |
| transmittal_send | 2 | 34.7 | 41.3 | 100.0/250.0 | True |
