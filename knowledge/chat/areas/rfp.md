<!-- status: draft -->
# Area guide: RFPs and RFTs

- Read rfp with no part lists the project's RFPs and RFTs; with part set to a report id it prints one whole: every stage, line, term, allowance, field and service under the settings key reports.rfp_set takes, the value now, whose it is, and the page count.
- To tailor one, send reports.rfp_set with only what this project needs changed, each change with its key exactly as read rfp prints it and its source: what you read and where ("Geotechnical report p.4: rock at 2.1 m"), or "Profile: heritage item on site". A change with no source in the project is not made.
- A key marked [PM] is the PM's: never change it. A key marked as SiteWise's change you may change again or take off with reports.rfp_clear.
- Stay within the page limit read rfp shows. Never shorten text or drop scope to fit; leave out the changes that matter least, and say so.
- Every change shows orange until the PM keeps or edits it, and issue waits until none is orange. Keeping is the PM's click (reports.rfp_keep).
- A figure in a change (a count, a date, a depth) comes from what you read or the PM typed, never from memory.
