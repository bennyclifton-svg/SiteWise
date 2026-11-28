# Tender simulation, layer 3: 20261128-063552-tender-st01

Mail: SMTP sink, 42 messages saved as .eml. Every figure below is from this run's files; nothing is blended.

## Harness workarounds (each is a finding)

- trade.main_works: issue route refused (unreviewed_clauses); draft marked issued in sitewise_synth as e2eserver /__e2e/issue-rft does, with the draft's exported PDF as the issue file
- consultant.structural: issue route refused (unreviewed_clauses); draft marked issued in sitewise_synth as e2eserver /__e2e/issue-rft does, with the draft's exported PDF as the issue file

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
| account | 2 | 1.7 | 1.8 | no row |  |
| award_write | 8 | 53.3 | 71.7 | 200.0/500.0 | True |
| cost_plan | 6 | 20.3 | 24.0 | no row |  |
| documents | 15 | 14.9 | 31.1 | no row |  |
| filing | 1 | 31.7 | 31.7 | no row |  |
| guest_lodge | 9 | 27.2 | 41.2 | 3000.0/6000.0 | True |
| guest_open | 40 | 22.6 | 33.0 | 100.0/250.0 | True |
| guest_question | 2 | 21.7 | 32.8 | 100.0/250.0 | True |
| invoices | 11 | 12.8 | 31.6 | no row |  |
| mail | 11 | 4.1 | 21.6 | no row |  |
| mail_delivery | 12 | 360.0 | 451.5 | 3000.0/10000.0 | True |
| packages | 2 | 12.8 | 18.6 | no row |  |
| price_table_tender | 9 | 34.3 | 53.3 | 150.0/300.0 | True |
| procurement_row | 1 | 26.0 | 26.0 | no row |  |
| report | 9 | 38.4 | 49.2 | no row |  |
| report_create | 1 | 2.7 | 2.7 | no row |  |
| report_draft | 1 | 87.7 | 87.7 | no row |  |
| report_edit | 6 | 54.0 | 137.8 | no row |  |
| reports | 2 | 7.5 | 12.5 | no row |  |
| tender_addendum | 4 | 69.8 | 77.1 | 200.0/500.0 | True |
| tender_close_out | 2 | 33.7 | 36.3 | 200.0/500.0 | True |
| tender_edit_record | 30 | 13.1 | 27.0 | 100.0/250.0 | True |
| tender_record | 2 | 38.5 | 49.5 | 100.0/250.0 | True |
| tender_release | 2 | 104.4 | 110.1 | 200.0/500.0 | True |
| tender_sheet | 55 | 15.1 | 27.3 | 100.0/250.0 | True |
| transmittal_send | 2 | 31.6 | 36.1 | 100.0/250.0 | True |
