# Tender journey in the browser (simulation suite, layer 2)

Date: 28 November 2026. Branch `tender/management`. Spec:
`web/tests/tender-journey.spec.ts`, from
`docs/plans/2026-11-27-tender-simulation-suite.md` sections 2 and 3.

One consultant's request for proposal (Town Planner), walked through the
screens by the PM and by four firms, each in its own browser on its own
link: A (Avalon) asks the question and acknowledges both addenda, B
(Birchgrove) lodges and then revises, C (Cremorne) misses Addendum 2, D
(Dundas) is late. Every firm and figure is invented. The run takes about
18 seconds.

Not pressed on a screen: the set-up (the project, the package, its four
firms, the issued request, the filed drawing for Addendum 2), the clock
passing closing (the test server moves the closing a minute into the
past), and one test step between the addenda that moves the org's sent mail
back a day, because a free organisation sends ten messages a day and this
tender sends seventeen.

Re-make the pictures with `UPDATE_EVIDENCE=1 npx playwright test tender-journey`
(after `npm run build`); a plain run saves nothing here.

1. The PM opens the Tender sheet from the Procurement row and types each firm's email in its cell; the sheet says "Release to 4 firms: each gets its own email and link." ![](img/2026-11-28-tender-journey-01-sheet-issued.png)
2. The PM presses Release: the dialog shows the closing (11 December, 5:00 pm), "Accept late tenders" ticked, and each firm with its own address. ![](img/2026-11-28-tender-journey-02-release-dialog.png)
3. After Release the sheet reads "Out to tender" and "Released to 4 firms (TR-…)". Each firm gets "Invitation to submit a proposal: Town Planner" at its own address only. ![](img/2026-11-28-tender-journey-03-released.png)
4. Firm A opens its link: "Proposals close in … days", the request to download, "Your proposal". No other firm's name or address is on any firm's page. ![](img/2026-11-28-tender-journey-04-firm-a-link-page.png)
5. Firm A asks whether the planning report must cover the heritage item next door; its page says the answer will reach every invited firm in an addendum. ![](img/2026-11-28-tender-journey-05-firm-a-asks.png)
6. The PM presses Add addendum, ticks TQ-1, rewords the question and types the answer. The dialog says the firm that asked is never named. ![](img/2026-11-28-tender-journey-06-addendum-1-dialog.png)
7. Addendum 1 goes to all four firms; TQ-1 reads "Answered in Addendum 1". ![](img/2026-11-28-tender-journey-07-addendum-1-issued.png)
8. Firm B drops its proposal on its page; the page shows the receipt to the minute and "Lodging again before closing replaces the earlier proposal." ![](img/2026-11-28-tender-journey-08-firm-b-lodges.png)
9. On Procurement the PM sees B's card read "Held until closing" under its name, with no figure; when it came is in the card's tooltip. ![](img/2026-11-28-tender-journey-09-board-held.png)
10. The PM presses Add addendum again, picks the revised site plan and moves the closing to 18 December. ![](img/2026-11-28-tender-journey-10-addendum-2-dialog.png)
11. Addendum 2 goes to all four firms; the sheet shows the new closing and "Extended to 18 Dec 2099". ![](img/2026-11-28-tender-journey-11-addendum-2-issued.png)
12. Firm B lodges a revised proposal through Choose files; its page lists both receipts. ![](img/2026-11-28-tender-journey-12-firm-b-revises.png)
13. Firms A and C lodge. C's proposal mentions Addendum 1 only. ![](img/2026-11-28-tender-journey-13-firm-c-lodges.png)
14. Before closing the PM's sheet shows three proposals in, each "held", and "Prices: Held until closing". ![](img/2026-11-28-tender-journey-14-three-held.png)
15. After closing, firm D's page says "Proposals closed at …. You can still lodge; it will be marked late." D lodges. ![](img/2026-11-28-tender-journey-15-firm-d-late.png)
16. The sheet now reads Closed. "Received at closing" lists A, B and C on time (B's first file marked replaced) and D late. ![](img/2026-11-28-tender-journey-16-received-at-closing.png)
17. Prices are open since closing. C's Addendum 2 reads "A2 to check" in the Addenda column; A and D show both ticked. ![](img/2026-11-28-tender-journey-17-prices-open-to-check.png)
18. On Procurement each firm now shows its figure, and C's card says "A2 to check". ![](img/2026-11-28-tender-journey-18-board-prices-open.png)
19. From the sheet's three dots the PM chooses Send a clarification…, picks Cremorne, and Send opens to C alone: "Clarification: Town Planner proposal", "We are reviewing your proposal…". The PM adds the question and presses Send. ![](img/2026-11-28-tender-journey-19-clarification-to-c.png)
20. The PM opens the prices with the documents panel open: the four firms' columns keep their width and the table scrolls sideways inside its panel, each total with its Award beside it; A is $16,400.00. ![](img/2026-11-28-tender-journey-20-prices-compared.png)
21. The PM presses Award on A, keeps the lines, presses Next: review, then Award and write to cost plan. ![](img/2026-11-28-tender-journey-21-award-review.png)
22. Back on the sheet (Awarded), the PM presses Close-out letters: the award letter to A first, then a notice to B, C and D, none naming A or a price. The PM presses Send 4 letters; each goes as "Your proposal for Town Planner" to its own firm. ![](img/2026-11-28-tender-journey-22-close-out-letters.png)
23. Firm B's page now says only "This request for proposal has been decided." ![](img/2026-11-28-tender-journey-23-firm-b-decided.png)
24. The PM downloads Tender record (PDF) from the three dots. The sheet lists the letters sent and the history. ![](img/2026-11-28-tender-journey-24-tender-record.png)

## What the browser showed that the routes did not

- **Award with four firms (fixed).** With the documents panel open, the
  comparison's columns were too narrow and each Award button sat over the
  total beside it, which took the click (the defect was already on the
  base, d9e371b). Each firm column now keeps room for its total and Award,
  the table scrolls inside its panel, and a total too tight still wraps
  Award under the figure rather than over the next column. The journey now
  presses Award with the documents open (pictures 20 and 21).
- **The board cut off "held until closing" (fixed).** At 1600 pixels with
  the documents open, the firm cell read "Tendered 28 Nov 20…". The card's
  second line is now just "Held until closing", which fits; when it came
  and whether it has been read are in its tooltip and description. The
  journey checks the words are visible and not clipped (picture 9).
- **History order after the test's clock step.** The test moves the closing
  a minute into the past, so "Closed with 4 tenders" sorts above Release in
  the History (picture 24). This comes from the test step; a real closing
  would not do it.
- **Site address.** The header reads "Site address not stated". That is a
  Profile matter: the request goes out without one.
