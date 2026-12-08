# Deployment: the live server and how to redeploy

Short runbook for this server. The full manual, with the reasons behind each
step, is `docs/operations.md`; this note does not repeat it. Never write a
secret in this file or anywhere in the repo: the repository is public.

## The server

| | |
|---|---|
| Host | BinaryLane, 2 vCPU / 4 GB / 60 GB, A$19.60 a month |
| Region | Singapore (Sydney had no capacity on 7 Nov 2026). Move to Sydney before the first paying client: the Privacy Policy says Sydney |
| Address | `sitewise.au` → `103.100.36.246` (A records for `@` and `www` at Crazy Domains, TTL 300) |
| OS | Ubuntu 24.04 LTS, clock on Australia/Sydney. Do not run `do-release-upgrade` |
| Login | `ssh root@103.100.36.246`, key only (owner's `~/.ssh/id_ed25519`); passwords are off in `/etc/ssh/sshd_config.d/00-sitewise.conf` |
| Firewall | ufw: in 22, 80, 443 only |
| Installed | PostgreSQL 17, pgBackRest, Caddy, rclone, Tesseract 5 + English, OCR Python venv at `/opt/sitewise-ocr` (pypdfium2, Pillow) |
| App user | `sitewise` (system, no shell); directories from operations.md section 1 step 3 |
| Mail | Mailgun already verified for `sitewise.au` (MX, SPF, DKIM in DNS). Use `smtp.mailgun.org:587` |
| Secrets | `/etc/sitewise/sitewise.env`, root only, mode 0600. Template: `deploy/sitewise.env.example` |

Paths: releases unpack to `/opt/sitewise-releases/<name>`; `/opt/sitewise` is
a symlink to the live one; files live in `/var/lib/sitewise/files`; logs via
`journalctl -u sitewise` and `/var/log/caddy/sitewise.log`.

## State of the live server

Live since 8 Nov 2026 (first release `79a8d5f`, fresh empty database, no
local data copied). Current release: `e05685d`, deployed 9 Dec 2026 01:50,
with migrations 106 (`work_runs`, `org_model_spend`, the work model pick,
standing notes, the project's Work ahead switch) and 107 (the change log
captures `report_settings`): work runs
(`docs/plans/2026-12-08-work-runs.md`, evidence in
`docs/evidence/2026-12-08-work-runs.md`). The start-up log says
`work runs: on, model claude-opus-5-5, cap US$100.00 a month per
organisation`; neither `SITEWISE_WORK_MODEL` nor
`SITEWISE_WORK_MONTHLY_CAP_USD` is set, so both are the defaults. The
start line gained `-work-data /opt/sitewise/share/work`, in
`sitewise.service` and in the `provisional.conf` override (its copy before
is `/root/provisional.conf.bak-20261209`). No project has Work ahead on, so
nothing runs until a member asks. Dump before it:
`/root/sitewise-before-e05685d.dump`; roll back to `82156a6` by symlink
(the old release ignores the new tables; a change this release made to an
RFP's settings cannot be undone there). Before it: `go vet`, the whole Go
suite with `-p 1` (failing only the known `TestTransmittalPools`,
`TestTransmittalFromAndGlobalCap` and `TestTaxInvoiceLinkRuleCases`), the
knowledge check, tsc, vitest (the three known Program engine failures), the
build, an independent review whose findings were fixed, and seven runs
played against the real model on a private copy (six through OpenRouter,
one straight to Anthropic). No Playwright spec was run. After it
`/healthz`, the start-up log (no error), the new tables, the row counts (3
projects, 80 documents) and the public pages; nobody signed in and no run
was started on live. Deploy only while no run is queued or running: a run a
restart cuts off after it wrote is ended, not run again. The release before
it was `82156a6`, deployed 7 Dec 2026 20:52,
with no migration (still 105) and no new setting: the legal pages name the
operator (Benjamin C Clifton, sole trader, ABN 42 280 139 426) and the
privacy policy covers Google and Microsoft sign-in, for Google's brand
check. Roll back to `485a90c` by symlink. After it `/healthz`, the start-up
log and the four legal pages (no blank left, no script error). The release
before it was `485a90c`, deployed 6 Dec 2026 22:24,
with migration 105 (`user_logins`): sign in with Google or Microsoft
(`docs/plans/2026-12-06-sign-in-with-google-microsoft.md`). **On since 7 Dec
2026 21:13**: the owner asked for the four
`SITEWISE_{GOOGLE,MICROSOFT}_CLIENT_{ID,SECRET}` settings to be copied from
the dev `.env` to `/etc/sitewise/sitewise.env` (backup beside it,
`sitewise.env.bak-20261207-signin`); both buttons show, and each provider's
page opened for the app with the sitewise.au callback. Nobody signed in
through them on live yet. Google's app is in production; its brand review
(for the logo) is owed after sitewise.au was verified in Search Console on
7 Dec. Microsoft's optional claims `email` and `xms_edov` are set. Dump before it:
`/root/sitewise-before-485a90c.dump`; roll back to `2eea9ea` by symlink (it
ignores the new table; a person who signed up with a provider has no
password there). Before it: `go vet`, the whole Go suite with `-p 1`
(failing only the known `TestTransmittalPools`,
`TestTransmittalFromAndGlobalCap` and `TestMeridianAnswerKey`), the
knowledge check, the build, vitest (the three known Program engine
failures) and the accounts and landing Playwright specs. After it
`/healthz`, the start-up log, the migration (the table, 2 projects, 62
documents) and the sign-in and sign-up pages in a headless browser with no
script error; nobody signed in. The release before it was `2eea9ea`,
deployed 6 Dec 2026 17:19,
with no migration (still 104) and no new setting: drafting with the model
(`docs/decisions.md` `2026-12-06-drafting-with-the-model`: the Describe bar,
drafted figures orange until checked, Send and Lodge count them), the
hatched favicon, and the specs that follow the Describe bar. Roll back to
`8504ea6` by symlink (an item drafted here keeps `details.drafted`, which
that release ignores). Before it: `go vet`; the whole Go suite with `-p 1`
on the merge, failing only `TestTransmittalPools` and
`TestTransmittalFromAndGlobalCap` (the test database's daily send cap) once
181 stale `mail_project` addresses in the test database were cleared (200
fixtures under one name had exhausted `addMailAddress`, failing every
project create in `internal/httpapi`); tsc, vitest (the three known Program
engine failures), the build, and 56 Playwright tests over 17 specs, six of
which needed the selector fixes in `2eea9ea`. After it `/healthz`, the
start-up log, the favicon, and the sign-in and landing pages in a headless
browser with no script error; nobody signed in and no draft was made on
live. The release before it was `8504ea6`, deployed 6 Dec 2026 15:42,
with no migration and no new setting: the workbench tabs and the new shell
(`docs/plans/2026-12-06-workbench-tabs.md`, option A: a tab row under a
shorter header, full-height left nav and documents panel with mirror
toggles, left nav full / icons / hidden, sub-view switchers on Cost Plan
and Correspondence). Browser only. Roll back to `c0f0bed` by symlink. Before
it: tsc, vitest (the three known Program engine failures), the build, and
56 Playwright tests over 18 specs for the screens the shell touches, all
passing; Go is unchanged since `c0f0bed`'s suite. After it `/healthz`, the
start-up log, and the sign-in and landing pages in a headless browser with
no script error; nobody signed in, so the tabs were not seen on live. The
release before it was `c0f0bed`, deployed 6 Dec 2026 15:21,
with no migration (still 104) and no new setting: the sign-in page's
show-password eye and footer links, the viewer after the owner's review
(Filing in the three dots, comment width and text size kept as optional
`wrap` and `scale` in the comment shape, Polygon for the freehand pen), the
landing page's markup chapter, and Messages as a mail client (`2acce24`).
Roll back to `3040111` by symlink (a comment saved with a width or size
still reads there; its `wrap` and `scale` are then ignored). Before it:
`go vet`, the whole Go suite with `-p 1` (failing only
`TestTransmittalPools`, `TestTransmittalFromAndGlobalCap` and the flaky
`TestTaxInvoiceLinkRuleCases`, all known on clean code), the knowledge
check, the build, vitest (the three known Program engine failures) and 36
Playwright tests over the twelve specs for the changed screens (one Snip
test failed once and passed alone). After it `/healthz`, the start-up log,
the migration level, the CSP header, and the landing page and sign-in page
in a headless browser; nobody signed in. The release before it was
`3040111`, deployed 6 Dec 2026 01:41;
it ran migrations 103 (chat thread titles) and 104 (`document_marks`:
comments on documents) and carries the PDF.js viewer, comment mode, sending
comments, chat's drafts, and the correspondence and chat restyle
(`docs/evidence/2026-12-05-document-comments.md`). It needs no new setting
and no new start flag. Dump before it: `/root/sitewise-before-3040111.dump`;
roll back to `202f7cc` by symlink only while no comment has been made on a
document (that release does not know the change log's `documents` area;
not tried), else restore the dump. Before the deploy: `go vet`; the whole Go
suite with `-p 1` (failing only `TestTransmittalPools`,
`TestTransmittalFromAndGlobalCap` and `TestMeridianAnswerKey`, which fail
without this work, and one draft chat case then fixed in `3040111`); the
knowledge check; `npm run build`; vitest (the three known Program engine
failures); and 36 Playwright tests over the eleven specs for the changed
screens. The whole browser suite fails 74 of 220 tests on this code; each
of them also fails on `c59a423`, the code before this work (83 failed
there), so the suite needs its own repair. `tools/check.ps1` was not run as
one script. An independent review before the deploy found seven defects,
fixed in `a15a97a`. After the deploy `/healthz`, the start-up log (no
error), the migration level (104), the new table and its triggers, the row
counts (1 project, 60 documents, 9 messages), the two public pages in a
headless browser, the unchanged CSP header, and the viewer's worker, fonts,
cmaps and decoders under `/assets/` were checked; nobody signed in, so no
document was opened, marked or sent on live. Thirteen releases are on the
server's disk; the keep-three clean-up is not done. The release before it
was `202f7cc`, deployed 4 Dec 2026 23:55;
it ran migration 102 (each org's OpenRouter model picks; OpenRouter stays
off until `SITEWISE_OPENROUTER_KEY` is set, which it is not) and carries the
landing page's 19 played chat examples and their card wording. Dump before
it: `/root/sitewise-before-202f7cc.dump`; roll back to `ed4f727` by symlink
only while no org has picked a model, else restore the dump. After the
deploy `/healthz`, the start-up log (no error), the migration level, the row
counts (1 project, 58 documents) and the two public pages were checked;
nobody signed in. `tools/check.ps1` was not run as one script (other
sessions' work was in the same commit); see the commit message for the
checks run. The release before it was `ed4f727`, deployed 4 Dec 2026 17:54:
no migration, only the public pages' top-bar links (roll back by symlink).
The release before it was `3ba0a50`, deployed 4 Dec 2026 17:49;
it ran migration 101 (the admin page's `admin_actions`; `/admin` stays 404
until `SITEWISE_ADMIN_EMAILS` is set) and carries the landing page on the
Seven Hills sample and the static How it works page
(`/how-it-works.html`). Dump before it: `/root/sitewise-before-3ba0a50.dump`.
`tools/check.ps1` was not run for it (another session's work was in the
tree); the package build passed. After the deploy `/healthz`, the start-up
log, the new table, the row counts (1 project, 58 documents) and the two
public pages in a browser were checked; nobody signed in. The Seven Hills
project is not yet in the owner's live account. The release before it was
`988836a`, deployed 3 Dec 2026 00:52;
it ran migrations 097 to 100 (chat estimates, item responses, parties,
lodged items) and carries chat's presses, plans, voice and the brief
(`docs/plans/2026-12-02-chat-press-voice.md`). Outside people stay off:
`SITEWISE_PARTIES` is not set, and `/api/party/…` answers 404. Dump before
it: `/root/sitewise-before-988836a.dump`; roll back to `d18c31c` by
restoring that dump, not by symlink, once a response has been written.
After the deploy only `/healthz`, the start-up log, the new tables and the
row counts (1 project, 58 documents) were checked; nobody signed in, spoke
to it or pressed a card. The release before it was `d18c31c`, deployed
29 Nov 2026 19:16; it ran migrations 095 and 096 (tender assembly) and carries chat's
read-ahead pick by Jev, on for the owner's org only
(`SITEWISE_CHAT_PICK_ORGS`; the start-up log says `chat pick: on`). Its
`-chat-data` flag is in `sitewise.service` and in the `provisional.conf`
override, which replaces the start line. Dump before it:
`/root/sitewise-before-d18c31c.dump`; settings before it:
`sitewise.env.bak-20261129-chatpick`. Roll back to `ee4a6b6` by restoring
that dump, not by symlink, once a tender has been assembled. The release
before it was `ee4a6b6`, deployed 28 Nov 2026 21:13;
it ran migrations 080-087 (tender management: Release, receipt, held
figures, addenda, tender queries, register numbers never reused, close-out
letters) and 090-094 (payment schedules, the project report's rows). Do not
roll back to `782036a` by symlink: it cannot read the new tables' rules.
Restore `/root/sitewise-before-ee4a6b6.dump` instead. The release before it
was `782036a` (migration 079; dump `/root/sitewise-before-782036a.dump`),
and before that `bfefdc6` (migration 078). Do not roll back to `bfefdc6` by
symlink once a project has cleared its RFI response time: that release
reads the column as a number. Restore the dump instead. Earlier dumps
(`/root/sitewise-before-bc4fdf4.dump`, and the one before `76bb126`) are
beside it. Done: operations.md section 1 steps 1–5 and 8–10, OCR.

- Project email **in is on** (checked 29 Nov 2026):
  `SITEWISE_MAIL_IN_DOMAIN` and `SITEWISE_MAILGUN_SIGNING_KEY` are set, and
  mail to a project's address filed on 20 Nov 2026 (see "Project email"
  below). **Sending is on** since 20 Nov 2026
  (`SITEWISE_MAIL_SEND=1`): the owner chose to turn it on while Stripe is
  still in test mode, accepting that free orgs can send within the free cap.
  Backup of the env before that change: `sitewise.env.bak-20261120-mailsend`. After the 20 Nov deploy only `/healthz`, the
  start-up log and the migration list were checked; nobody signed in or
  dropped a file.
- The model key was added to `/etc/sitewise/sitewise.env` on 16 Nov 2026, so
  the tender pass and chat start on (see "Tender pass" below; chat uses the
  same key). Each org still switches the model on for itself in Account.
  The settings file as it was before is beside it, `sitewise.env.bak-20261116`.
- For about ten seconds after a restart `/healthz` answers 503, then ok.

- Settings: `/etc/sitewise/sitewise.env` holds production values. Mail is
  Mailgun (`smtp.mailgun.org:587`, user `app@sitewise.au`, from
  `no-reply@sitewise.au`). Stripe is in **test mode** (sandbox keys, GST
  rate `txr_1UZSZEBMfqwV8iUmaIZnaEci`, its own dashboard webhook to
  `https://sitewise.au/api/stripe/webhook`). Switching to live mode means
  new live keys, prices, tax rate and webhook in that file.
- Profile readings show under provisional thresholds, as on the dev server
  (owner choice 8 Nov 2026): `/etc/systemd/system/sitewise.service.d/provisional.conf`
  adds `-profile-provisional`. It lives in `/etc`, so redeploys keep it.
  Delete it once the thresholds are owner-approved.
- Caddy: `deploy/Caddyfile` minus its global `email` block (Let's Encrypt
  no longer sends expiry mail). `/var/log/caddy` must be owned by `caddy`.
- `sitewise-backup.timer` is **not enabled**, and
  `/etc/postgresql/17/main/conf.d/zz-until-backups.conf` sets
  `archive_mode = off`, because off-site storage does not exist yet. Delete
  that file and enable the timer when step 6 is done.

Before the first client: off-site backups (step 6, a bucket in an
Australian region), the move to Sydney, Stripe live mode, and the release
gates in operations.md section 7.

## Redeploy (every update)

Run from Git Bash at the repo root on the owner's PC. Migrations run by
themselves when the app starts.

1. **Commit.** A release is built only from a clean, committed tree.
   Uncommitted work is not deployed.
2. **Check.** `tools/check.ps1` passes, or say which checks were skipped and
   why.
3. **Build** in a separate clean checkout. `package.sh` runs `npm ci`, which
   deletes `web/node_modules` first and fails half-way (EPERM) if a dev or
   Vite server is holding it, breaking the main checkout. A worktree avoids
   that.
   ```sh
   git worktree add --detach ../sitewise-release HEAD   # or: git -C ../sitewise-release checkout --detach main
   cd ../sitewise-release
   PATH="/d/AI Projects/sitewise/.tools/go/bin:$PATH" GOTOOLCHAIN=local deploy/package.sh
   cd dist; name=sitewise-<commit>-linux-amd64          # from the printed file name
   ```
4. **Copy and switch.**
   ```sh
   scp $name.tar.gz $name.tar.gz.sha256 root@103.100.36.246:/root/
   ssh root@103.100.36.246 "set -e; cd /root; sha256sum -c $name.tar.gz.sha256;
     install -d /opt/sitewise-releases;
     tar -C /opt/sitewise-releases -xzf $name.tar.gz;
     chmod 0755 /opt/sitewise-releases/$name/bin/sitewise /opt/sitewise-releases/$name/deploy/*.sh;
     readlink /opt/sitewise > /root/previous-release || true;
     ln -sfn /opt/sitewise-releases/$name /opt/sitewise;
     systemctl daemon-reload; systemctl restart sitewise"
   ```
   If `deploy/sitewise.service`, `deploy/Caddyfile` or the Postgres config
   changed in this release, copy the changed file to `/etc` first
   (operations.md section 6).
5. **Verify** within five minutes:
   ```sh
   ssh root@103.100.36.246 "journalctl -u sitewise -n 30 --no-pager"   # 'listening', no migration error
   curl -s https://sitewise.au/healthz                                 # ok
   ```
   Then open https://sitewise.au, sign in, and drop one PDF.
6. **Roll back** if a check fails:
   ```sh
   ssh root@103.100.36.246 'ln -sfn "$(cat /root/previous-release)" /opt/sitewise && systemctl restart sitewise'
   ```
   If the new release ran a migration the old one cannot read, restore
   instead (operations.md section 5).

Keep the last three releases in `/opt/sitewise-releases` and delete older
ones; the disk is 60 GB.

## Tender pass (optional)

The tender pass lists the lines of a tender with one model call in the
background. It needs two things on the server, and is off without them.

- Settings in `/etc/sitewise/sitewise.env`: `SITEWISE_ANTHROPIC_HAIKU_KEY`
  (the provider's key) and, only to change the model, `SITEWISE_TENDER_MODEL`
  (default `claude-haiku-5-5`). Without the key, tenders are read the old way.
- Page images: the pass sends pictures of the pages it chose. They are made
  by the same Python the OCR helper uses (`/opt/sitewise-ocr`, pypdfium2,
  Pillow). Without that Python the pass cannot run and tenders are read the
  old way.

Having the key is not enough: each org switches the model on for itself in
Account. Nobody but an org's owner switches it on for that org.

To confirm the model is reachable: switch it on for the owner's org, drop a
tender on a package, and look for the line `llm call` in
`journalctl -u sitewise`. It gives the model, the time taken and the token
counts, never the key or the document.

`SITEWISE_TENDER_SKIP_JEV_PRICES=1` stops the old reading asking Jev for
the prices the pass reads. Leave it unset until the going-live checklist in
`docs/evidence/2026-11-14-tender-comparison-slice8.md` has been run.

## Sign in with Google or Microsoft (optional; off until set)

`docs/plans/2026-12-06-sign-in-with-google-microsoft.md`. A button shows on
the sign-in and sign-up pages for each provider whose two settings are set
in `/etc/sitewise/sitewise.env`; one of a pair alone stops the server at
start, so a half-made setting is never read as "off":

```
SITEWISE_GOOGLE_CLIENT_ID=...
SITEWISE_GOOGLE_CLIENT_SECRET=...
SITEWISE_MICROSOFT_CLIENT_ID=...
SITEWISE_MICROSOFT_CLIENT_SECRET=...
```

Registered by the owner on 6 December 2026: Google Cloud project
**SiteWise** (Google Auth Platform, client "SiteWise", scopes openid, email
and profile; in **Testing** until published, so only listed test users can
sign in) and Microsoft Entra app registration **SiteWise** in the owner's
Default Directory (any company directory and personal accounts). Both have
two redirect addresses: `https://sitewise.au/api/auth/{google|microsoft}/callback`
and `http://localhost:8080/api/auth/{google|microsoft}/callback`.

- **Microsoft's optional claims**: under Token configuration, add the
  optional claims `email` and `xms_edov` to the ID token. Without
  `xms_edov` every company account is refused as "no confirmed email";
  personal accounts work either way.
- **Microsoft's secret expires** 24 months after it was made (about
  December 2028). Make a new one under Certificates & secrets before then
  and replace `SITEWISE_MICROSOFT_CLIENT_SECRET`, or Microsoft sign-in
  stops.
- **Company Microsoft accounts** are mostly refused until SiteWise is a
  verified publisher: sitewise.au added as a custom domain in Entra (a DNS
  TXT record), a work login on sitewise.au, the Microsoft AI Cloud Partner
  Program, and its Partner ID entered under Branding & properties. Personal
  Outlook and Hotmail accounts work without it.
- **Google** shows the app to anyone once **Publish app** is pressed on its
  Audience page; with a logo uploaded, Google checks the brand first (a few
  days).
- **On this machine**: the redirect address is `localhost`, so to try it
  set `SITEWISE_PUBLIC_ORIGIN=http://localhost:8080` and the four values in
  `.env`, restart the dev server and open `http://localhost:8080` (not
  `127.0.0.1`).

## Project email (optional; off until set)

Each project has an address named after it (`st13_house@sitewise.au` for
"ST13 House"; owner, 20 November 2026, migration 078): lower case letters
and digits, other characters one underscore, `_2`, `_3` ... when another
project has the name. Mail to it is filed, and SiteWise sends transmittals
out (`docs/plans/2026-11-14-email-intake.md`,
`docs/decisions.md` (`2026-11-17-correspondence-transmittals`)). It is off until
both settings below are set: the webhook answers 404 and no address shows.
A named address is guessable; mail from anyone but a team member whose
DKIM signature verifies is held, never filed or read.

1. **DNS:** nothing to add. The receiving domain is `sitewise.au` itself
   (owner, 20 November 2026): its MX records already point at Mailgun, and
   the free Mailgun plan allows one domain, so `in.sitewise.au` was not
   added.
2. **Mailgun** (US region; Send → Receiving → Routes): spam filtering set
   to "tag" for the domain (done 20 November 2026). The free plan allows
   **one route**, so one route does both jobs:
   `match_recipient(".*@sitewise\.au")` with
   `forward("https://sitewise.au/api/mail/inbound/mime")`, `forward(<the
   owner's mailbox>)` and `stop()`. SiteWise files mail to a project's
   address and drops the rest; the owner's mailbox gets a copy of everything,
   so `support@` and the other names in `reservedMailLocal`
   (`internal/store/mail.go`), which no project can take, still arrive. The
   URL must end in `mime`: Mailgun then posts the raw message (`body-mime`),
   which is what SiteWise verifies the sender's DKIM signature over; without
   it every message is held as "Could not confirm the sender". On a paid
   plan, split it: reserved names to the owner only, everything else to
   SiteWise only.

   Mail goes out from `SITEWISE_MAIL_FROM` as "SiteWise", with Reply-To the
   PM and the project address.
   - The webhook signing key signs only a timestamp and a token, not the
     message. **Use this Mailgun account's signing key for this webhook
     only**: no other service may receive posts signed with it.
   - **No Caddy IP rule (owner, 20 November 2026).** The plan's gate was to
     limit `/api/mail/inbound*` to Mailgun's published webhook addresses.
     Mailgun publishes none; its securing-webhooks page says to verify the
     signature, which the app does on every post, with replayed tokens
     refused. Add the rule only if Mailgun publishes a list.
3. **Settings** in `/etc/sitewise/sitewise.env`, both or neither (one without
   the other stops the server starting):
   - `SITEWISE_MAIL_IN_DOMAIN=sitewise.au`
   - `SITEWISE_MAILGUN_SIGNING_KEY=` the account's **HTTP webhook signing
     key** (Mailgun: Sending → Webhooks), not the API key. Nothing reads the
     API key. Never write the value anywhere else.
   Restart. Sending needs `SITEWISE_MAIL_SEND=1` as well as the existing
   `SITEWISE_SMTP_*` and `SITEWISE_MAIL_FROM`; without all three Send says
   sending is not set up. **Leave `SITEWISE_MAIL_SEND` off while Stripe is in
   test mode**: every org is then on the free plan in practice, and a
   free sign-up must not send mail as SiteWise. Paid orgs' sends together
   are capped by `SITEWISE_MAIL_SEND_DAILY_CAP` (optional, default 2,000) and
   free orgs' by `SITEWISE_MAIL_SEND_FREE_DAILY_CAP` (optional, default 200),
   so free orgs can never use up paid capacity. Without billing configured
   every org counts as free.
4. **Check:** from the owner's mailbox send a message with a PDF to a
   project's address (Copy beside "Email documents to"): it files. From an
   address not on the team, send another: it is held; Accept it. Look for
   `mail webhook org=… : filed` in `journalctl -u sitewise` (never the
   subject, the addresses or the key). Caddy's 210 MB body limit is above the
   webhook's 40 MB cap; nothing changes there.

## Known gaps

- A tarball built on Windows loses the executable bit, hence the `chmod`
  in step 4. Without it the service fails with "Permission denied".
- Speed measured from Singapore includes about 90 ms more network time per
  request from Australia than a Sydney server would.
