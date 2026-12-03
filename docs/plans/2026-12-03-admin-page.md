# Admin page

3 December 2026. Lane C (login and access). Owner asked for it the same day
and approved the mock-up; built the same day.

## Outcome

The owner signs in as usual, opens Account, and sees an Admin link nobody
else sees. `/admin` lists every account and lets the owner fix the ordinary
support cases without SSH or SQL: someone cannot sign in, a confirmation
email never arrived, an address was mistyped, a pilot customer needs a paid
plan for a month, an account must be shut off.

It serves answer trust (a person locked out is helped in a minute, and every
such act is on record) and nothing else. It is not a customer feature.

## Rules

1. **An administrator is named by the server, not the database.**
   `SITEWISE_ADMIN_EMAILS` is a comma-separated list of sign-in addresses.
   A session is an administrator's when its user's address is on the list
   and confirmed. No row, role or route can make one. Unset, every `/admin`
   route answers 404.
2. **To anyone else the page does not exist.** Signed out, another customer,
   the named address before it is confirmed: 404, never 401 or 403.
3. **These are the only member-session routes that cross organisations**
   (`internal/httpapi/admin.go`, `internal/store/admin.go`). They read
   accounts and counts. They never read a project, a document, a message or
   a figure from one.
4. **No password is ever seen or set.** The person is mailed the ordinary
   single-use reset link; the administrator's answer carries no token.
5. **Every write needs a reason and is recorded** in `admin_actions` in the
   same transaction as the change: who, when, on whom, what, why. A trigger
   refuses any edit or delete of that table.
6. **Stripe stays the place for money.** Cards, refunds, invoices and
   cancelling are done in Stripe; the page links to the customer there.
7. None of it calls Jev or the model, and chat has no operation for it
   (`ops_routes.go`).

## What is built

| Area | What |
|---|---|
| List | Every organisation: owner, plan, standing, users, projects, documents this month, signed up, last sign-in. Find by email or name, six filters, CSV of what is shown |
| Totals | Accounts, new in 7 days, paying by plan, plan prices at the monthly rate, accounts needing attention |
| One account | Plan and Stripe state, usage against the plan, people and open invites, the model switch, the admin history |
| A person | Send reset link, resend confirmation, mark confirmed, sign out everywhere, change email |
| The account | Suspend and reactivate; set a plan without payment until a date, and clear it |

Migration 101 adds `users.last_sign_in_at` (a trigger on `sessions` sets it,
so every way in is covered), `orgs.suspended_at`, `orgs.plan_override` with
`plan_override_until`, and `admin_actions`.

- **Suspended** means `Store.Member` answers false for that organisation, in
  the same single query as before, so every member route refuses it; its
  sessions are deleted and sign-in says so, only after the password matched.
  Nothing is deleted and Stripe is not told.
- **A plan set here** sits beside Stripe's plan and wins in
  `OrgBilling.Effective` until its date, at most a year ahead. A webhook
  never clears it. It counts for nothing in the revenue total.
- **Change email** refuses an address that already signs in anywhere, and
  refuses to move a person onto or off an administrator's address. The new
  address starts unconfirmed and is mailed a link; sessions end and
  outstanding links to the old address are spent.
- The administrator cannot suspend their own organisation.

Budgets: the two reads report to `billing_read` and the writes to `team`
(p50 100 ms, p90 250 ms). The list is one statement with per-row counts,
capped at 2,000 organisations.

## Not built

- **Delete an account** and **export an account's data.** Deleting must
  respect the rule that a project another organisation holds a record on is
  archived, not deleted; it needs its own decision.
- **Sign in as a customer.** Left out on purpose: projects hold real client
  figures.
- **A second sign-in factor** for the administrator. Worth adding before
  there is a second administrator.
- Paging of the list beyond 2,000 organisations.
- The page was type-checked and its routes tested; it has not been opened in
  a browser.

## Before it goes live

Have someone other than the author read `internal/httpapi/admin.go`, as for
the `/party` routes. Then set `SITEWISE_ADMIN_EMAILS` on the server.
