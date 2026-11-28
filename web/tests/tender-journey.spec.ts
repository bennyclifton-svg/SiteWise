import { resolve } from "node:path";
import { expect, test, type Browser, type BrowserContext, type Locator, type Page } from "@playwright/test";

// Layer 2 of the tender simulation suite
// (docs/plans/2026-11-27-tender-simulation-suite.md, sections 2 and 3): one
// consultant's request for proposal walked through the screens, from the
// Tender sheet to the tender record, with the PM's browser and one browser
// per firm on its own link page. Only the set-up (the project, the package,
// its invited firms, the issued request and one filed drawing) and the
// clock passing closing go behind the screens, as the other tender specs
// do. Every firm and figure is invented.
//
// The cast is four of the suite's six: A the benchmark (asks the question,
// acknowledges both addenda), B revises, C misses Addendum 2, D is late.
// E (declines) and F (silent) are layer 1's.
//
// UPDATE_EVIDENCE=1 saves one screenshot per stage to docs/evidence/img/
// for the owner's walk-through (docs/evidence/2026-11-28-tender-journey.md);
// a plain run saves nothing to docs.

const origin = { Origin: "http://127.0.0.1:4173" };
const evidence = process.env.UPDATE_EVIDENCE === "1";
const evidenceDir = resolve(import.meta.dirname, "../../docs/evidence/img");
let shotNo = 0;
// focus is scrolled into view first: the sheet scrolls inside the app.
async function shot(page: Page, stage: string, focus?: Locator) {
  shotNo++;
  if (!evidence) return;
  if (focus) await focus.scrollIntoViewIfNeeded({ timeout: 5_000 });
  await page.screenshot({ path: `${evidenceDir}/2026-11-28-tender-journey-${String(shotNo).padStart(2, "0")}-${stage}.png`, fullPage: true });
}

interface Sent { to: string[]; subject: string; link: string }

const firms = [
  { role: "A", name: "Avalon Planning", email: "tenders@avalon.test" },
  { role: "B", name: "Birchgrove Planning", email: "office@birchgrove.test" },
  { role: "C", name: "Cremorne Planning", email: "bids@cremorne.test" },
  { role: "D", name: "Dundas Planning", email: "admin@dundas.test" },
] as const;
type Role = (typeof firms)[number]["role"];
const firm = (r: Role) => firms.find(f => f.role === r)!;

test("Tender journey: Release to the tender record, the PM and four firms in their own browsers", async ({ page, browser }) => {
  test.setTimeout(150_000);
  await page.setViewportSize({ width: 1600, height: 1000 });

  // Set-up, as every tender spec does it: an account, a project, the Town
  // Planner package with four invited firms, its RFP issued.
  const { token } = await (await page.request.post("/__e2e/invite?org=g")).json();
  await page.goto(`/#token=${token}`);
  await page.request.post("/__e2e/age-accounts");
  await page.getByLabel("New project").fill("Tender journey");
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await page.waitForURL(/\/projects\/[0-9a-f-]{36}$/);
  const project = new URL(page.url()).pathname.split("/").pop()!;
  const row = await (await page.request.post(`/api/projects/${project}/procurement/rows`, { headers: origin, data: { discipline_id: "consultant.town_planner" } })).json();
  const pkg = row.id as string;
  for (const f of firms) {
    expect((await page.request.post(`/api/projects/${project}/procurement/packages/${pkg}/invitations`, { headers: origin, data: { name: f.name } })).ok()).toBeTruthy();
  }
  const report = await (await page.request.post(`/api/projects/${project}/reports`, { headers: origin, data: { kind: "rfp", package_id: pkg } })).json();
  await page.request.post(`/api/reports/${report.id}/draft`, { headers: origin, data: { use_last_completed: true } });
  expect((await page.request.post(`/__e2e/issue-rft?report=${report.id}`)).status()).toBe(204);
  // The schedule a proposal is priced against: one fee per stage.
  const schedule = await (await page.request.get(`/api/projects/${project}/procurement/packages/${pkg}/prices`)).json();
  const stages: string[] = schedule.items.filter((i: { base: boolean }) => i.base).map((i: { label: string }) => i.label);
  expect(stages.length).toBeGreaterThan(0);
  const already = ((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []).length;
  const since = async () => (((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []) as Sent[]).slice(already);
  // A firm's proposal: a fee on every stage and a sentence on the addenda.
  const proposal = async (r: Role, fee: number, words: string) => (await page.request.get(`/__e2e/proposal.pdf?firm=${encodeURIComponent(firm(r).name)}&abn=${firms.indexOf(firm(r)) + 1}`
    + `&lines=${encodeURIComponent(stages.map(s => `${s}~${fee}`).join(","))}&rates=${encodeURIComponent(`${words}~19500`)}`)).body();
  const dollars = (cents: number) => `$${(cents / 100).toLocaleString("en-AU", { minimumFractionDigits: 2 })}`;
  const fees: Record<Role, number> = { A: 410000, B: 395000, C: 372500, D: 360000 };

  const procurement = page.getByRole("group", { name: "Project views" }).getByRole("button", { name: "Procurement", exact: true });
  const planner = page.getByRole("row", { name: /^Town Planner/ });
  const sheet = page.getByRole("region", { name: /Town Planner tender/ });
  const openSheet = async (status: RegExp) => {
    await page.reload();
    await procurement.click();
    await planner.getByRole("button", { name: status }).click();
    await expect(sheet.getByRole("heading", { level: 1 })).toContainText("Town Planner");
  };

  // 1. The Tender sheet: issued, the firms with no email yet. The PM types each.
  await page.reload();
  await procurement.click();
  await planner.getByRole("button", { name: /^Tender for Town Planner: Release$/ }).click();
  await expect(sheet.locator(".register-status")).toHaveText("Ready");
  await expect(sheet.getByText(`Add an email for ${firm("A").name}, or remove it.`)).toBeVisible();
  for (const f of firms) {
    const cell = sheet.getByLabel(`Email for ${f.name}`);
    const saved = page.waitForResponse(r => r.url().includes("/email") && r.request().method() === "PUT");
    await cell.fill(f.email);
    await cell.press("Enter");
    expect((await saved).status()).toBe(200);
  }
  await expect(sheet.getByText("Release to 4 firms: each gets its own email and link.")).toBeVisible();
  await shot(page, "sheet-issued");

  // 2. Release: the closing and the late switch are set on the page
  // (tender assembly 4.5); the dialog reads them, with each firm's address.
  const closing = page.waitForResponse(r => r.url().endsWith(`/packages/${pkg}/tender`) && r.request().method() === "PATCH");
  await sheet.getByLabel("Closing date").fill("2099-12-11");
  await sheet.getByLabel("Closing date").press("Enter");
  expect((await closing).ok()).toBeTruthy();
  await expect(sheet.getByLabel("Closing time")).toHaveValue("17:00");
  await expect(sheet.getByLabel("Accept late tenders")).toBeChecked();
  await sheet.getByRole("button", { name: "Release", exact: true }).click();
  let dialog = page.getByRole("dialog");
  for (const f of firms) await expect(dialog).toContainText(`${f.name}: ${f.email}`);
  await expect(dialog).toContainText("Friday 11 December 2099 at 5:00 pm AEDT");
  await shot(page, "release-dialog");
  await dialog.getByRole("button", { name: "Release to 4 firms" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(sheet.locator(".reg-notice")).toHaveText(/^Released to 4 firms \(TR-\d{3}(, TR-\d{3}){3}\)\. Each message is in Messages\.$/);
  await expect(sheet.locator(".register-status")).toHaveText("Out to tender");
  await expect(sheet.getByText("Friday 11 December 2099 at 5:00 pm AEDT")).toBeVisible();
  await shot(page, "released");

  // Each firm's invitation, in the RFP's words, to its own address alone.
  await expect.poll(async () => (await since()).filter(m => m.subject === "Invitation to submit a proposal: Town Planner").length, { timeout: 10_000 }).toBe(4);
  const invitations = (await since()).filter(m => m.subject.startsWith("Invitation to submit a proposal"));
  const links = {} as Record<Role, string>;
  for (const f of firms) {
    const mine = invitations.filter(m => m.to.includes(f.email));
    expect(mine).toHaveLength(1);
    expect(mine[0].to.filter(a => firms.some(o => o.email === a))).toEqual([f.email]);
    links[f.role] = mine[0].link;
  }
  expect(new Set(Object.values(links)).size).toBe(4);

  // 3. Each firm opens its own link in its own browser.
  const contexts: BrowserContext[] = [];
  const guests = {} as Record<Role, Page>;
  const open = async (b: Browser, r: Role) => {
    const context = await b.newContext({ viewport: { width: 1280, height: 720 } });
    contexts.push(context);
    const g = await context.newPage();
    await g.goto(links[r]);
    await expect(g.getByText(/^Proposals close in \d+ days, Friday 11 December at 5:00 pm AEDT$/)).toBeVisible();
    await expect(g.getByRole("heading", { name: "Your proposal" })).toBeVisible();
    // Its own address, and no other firm's name or address.
    await expect(g.locator("body")).toContainText(firm(r).email);
    for (const o of firms) if (o.role !== r) {
      await expect(g.locator("body")).not.toContainText(o.name);
      await expect(g.locator("body")).not.toContainText(o.email);
    }
    guests[r] = g;
  };
  for (const f of firms) await open(browser, f.role);
  await shot(guests.A, "firm-a-link-page");

  // 4. A asks a question on its page.
  const questions = guests.A.getByRole("region", { name: "Questions" });
  await expect(questions).toContainText("no other invited firm is told who asked");
  await questions.getByLabel("Your question").fill("Does the planning report need to cover the heritage item on the adjoining lot?");
  await questions.getByRole("button", { name: "Send question" }).click();
  const mine = questions.getByRole("list", { name: "Your questions" }).getByRole("listitem");
  await expect(mine.first()).toContainText("The answer will reach every invited firm in an addendum.");
  await shot(guests.A, "firm-a-asks");

  // 5. The PM answers TQ-1 in Addendum 1, to every firm; A is never named.
  await openSheet(/^Tender for Town Planner: Out to tender/);
  const tq1 = sheet.getByRole("table", { name: "Queries" }).getByRole("row", { name: /TQ-1/ });
  await expect(tq1).toContainText(firm("A").name);
  await expect(tq1.locator(".register-chip")).toHaveText("Open");
  await sheet.getByRole("button", { name: "Add addendum" }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByRole("checkbox", { name: /TQ-1/ }).check();
  await expect(dialog.getByLabel("Question 1")).toHaveValue(/heritage item on the adjoining lot/);
  await dialog.getByLabel("Question 1").fill("Must the planning report cover the heritage item on the adjoining lot?");
  await dialog.getByLabel("Answer 1").fill("Yes: include a heritage impact statement for the adjoining item.");
  await shot(page, "addendum-1-dialog");
  await dialog.getByRole("button", { name: "Issue to 4 firms" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(sheet.locator(".reg-notice")).toHaveText("Addendum 1 issued to 4 firms. Each message is in Messages.");
  await expect(tq1.locator(".register-chip")).toHaveText("Answered in Addendum 1");
  await shot(page, "addendum-1-issued", tq1);
  await expect.poll(async () => (await since()).filter(m => m.subject === "Addendum 1: Town Planner").length, { timeout: 10_000 }).toBe(4);

  // 6. B lodges early, dropping its file on the page.
  await guests.B.reload();
  await expect(guests.B.getByRole("region", { name: "Addenda" }).getByRole("row", { name: /Addendum 1/ })).toContainText("New");
  await expect(guests.B.locator("body")).not.toContainText(firm("A").name);
  const bFirst = (await proposal("B", fees.B + 20000, "Addendum No.1 is allowed for.")).toString("base64");
  await guests.B.locator(".guest-drop").evaluate((el, b64) => {
    const dt = new DataTransfer();
    dt.items.add(new File([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], "Birchgrove proposal.pdf", { type: "application/pdf" }));
    for (const type of ["dragenter", "dragover", "drop"]) el.dispatchEvent(new DragEvent(type, { bubbles: true, cancelable: true, dataTransfer: dt }));
  }, bFirst);
  await expect(guests.B.locator(".guest-received li")).toHaveText([/^Received \d{1,2}:\d{2} [ap]m, \w+day \d{1,2} \w+ \d{4}\. Birchgrove proposal\.pdf$/], { timeout: 20_000 });
  await expect(guests.B.getByText("Lodging again before closing replaces the earlier proposal.")).toBeVisible();
  await shot(guests.B, "firm-b-lodges");

  // 7. The PM's board: B tendered, held until closing, no figure.
  await page.reload();
  await procurement.click();
  const cell = (r: Role) => planner.locator("td.firm-slot").filter({ hasText: firm(r).name });
  // The held words show whole in the cell, with the documents open; when it
  // came is in the chip's title.
  const held = cell("B").locator(".firm-chip-held");
  await expect(held).toHaveText("Held until closing", { timeout: 20_000 });
  await expect(held).toBeVisible();
  expect(await held.evaluate(el => el.scrollWidth <= el.clientWidth && el.getBoundingClientRect().right <= el.closest("td")!.getBoundingClientRect().right)).toBe(true);
  await expect(cell("B").locator(".firm-chip")).toHaveAttribute("title", /Tendered .*Figures held until closing/);
  await expect(cell("B")).not.toContainText("$");
  await shot(page, "board-held", cell("B"));

  // 8. Days pass (a free org sends ten messages a day; the journey sends a
  // tender's weeks in one run). Addendum 2: a revised drawing and a later closing.
  expect((await page.request.post("/__e2e/next-mail-day?org=g")).status()).toBe(204);
  expect((await page.request.post(`/__e2e/file-document?project=${project}&title=${encodeURIComponent("Site plan rev C")}&kind=drawing`, { data: "Site plan, sheet A-101 rev C." })).ok()).toBeTruthy();
  await openSheet(/^Tender for Town Planner: Out to tender/);
  await expect(sheet.getByRole("row", { name: new RegExp(`^${firm("B").name}`) })).toContainText("· held");
  await sheet.getByRole("button", { name: "Add addendum" }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Addendum 2 to");
  await dialog.getByLabel("Find a filed document").fill("site plan");
  await dialog.getByRole("checkbox", { name: /Site plan rev C/ }).check();
  await dialog.getByRole("checkbox", { name: "Move the closing" }).check();
  await dialog.getByLabel("New closing date").fill("2099-12-18");
  await dialog.getByLabel("New closing time").fill("17:00");
  await shot(page, "addendum-2-dialog");
  await dialog.getByRole("button", { name: "Issue to 4 firms" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(sheet.locator(".reg-notice")).toHaveText("Addendum 2 issued to 4 firms. Each message is in Messages.");
  await expect(sheet.getByText("Friday 18 December 2099 at 5:00 pm AEDT")).toBeVisible();
  await expect(sheet.getByRole("table", { name: "Addenda" }).getByRole("row", { name: /^2 / })).toContainText("Extended to");
  await shot(page, "addendum-2-issued", sheet.getByRole("table", { name: "Addenda" }));

  // 9. B revises; A and C lodge through the file chooser.
  const lodge = async (r: Role, name: string, fee: number, words: string, count: number) => {
    const g = guests[r];
    await g.reload();
    await expect(g.getByText(/^Proposals close in \d+ days, Friday 18 December at 5:00 pm AEDT$/)).toBeVisible();
    await g.locator('input[type="file"]').setInputFiles([{ name, mimeType: "application/pdf", buffer: await proposal(r, fee, words) }]);
    await expect(g.locator(".guest-received li")).toHaveCount(count, { timeout: 20_000 });
    await expect(g.locator(".guest-received li").first()).toContainText(name);
  };
  await lodge("B", "Birchgrove proposal revised.pdf", fees.B, "Addenda 1 and 2 are allowed for.", 2);
  await shot(guests.B, "firm-b-revises");
  await lodge("A", "Avalon proposal.pdf", fees.A, "Addenda 1 and 2 are acknowledged.", 1);
  await lodge("C", "Cremorne proposal.pdf", fees.C, "Addendum No.1 is allowed for.", 1);
  await shot(guests.C, "firm-c-lodges");

  await openSheet(/^Tender for Town Planner: Out to tender/);
  for (const r of ["A", "B", "C"] as const) await expect(sheet.getByRole("row", { name: new RegExp(`^${firm(r).name}`) })).toContainText("· held");
  await expect(sheet).not.toContainText("$");
  await expect(sheet.getByText("Held until closing", { exact: true })).toBeVisible();
  await shot(page, "three-held");

  // 10. The clock passes closing; D lodges late, and its page says so.
  expect((await page.request.post(`/__e2e/close-tender?pkg=${pkg}`)).status()).toBe(204);
  await guests.D.reload();
  await expect(guests.D.getByText(/^Proposals closed at .+\. You can still lodge; it will be marked late\.$/)).toBeVisible();
  await guests.D.locator('input[type="file"]').setInputFiles([{ name: "Dundas proposal.pdf", mimeType: "application/pdf", buffer: await proposal("D", fees.D, "Addenda 1 and 2 are allowed for.") }]);
  await expect(guests.D.locator(".guest-received li")).toHaveCount(1, { timeout: 20_000 });
  await shot(guests.D, "firm-d-late");

  // 11. Received at closing: three on time, D late.
  await openSheet(/^Tender for Town Planner: Closed/);
  await expect(sheet.locator(".register-status")).toHaveText("Closed");
  const receipt = sheet.getByRole("table", { name: "Received at closing" });
  for (const r of ["A", "B", "C"] as const) await expect(receipt.getByRole("row", { name: new RegExp(`^${firm(r).name}`) })).toContainText("On time");
  await expect(receipt.getByRole("row", { name: new RegExp(`^${firm("B").name}`) })).toContainText("(replaced)");
  await expect(receipt.getByRole("row", { name: new RegExp(`^${firm("D").name}`) })).toContainText("Late");
  await shot(page, "received-at-closing", receipt);

  // 12. Prices open; C's Addendum 2 is "to check", A's both ticked.
  await expect(sheet.getByText("Open since closing")).toBeVisible();
  const addendaOf = (r: Role) => sheet.getByRole("row", { name: new RegExp(`^${firm(r).name}`) }).locator(".tender-addenda-cell");
  await expect(addendaOf("C")).toContainText("A2 to check");
  await expect(addendaOf("C")).toHaveAttribute("data-band", "red");
  await expect(addendaOf("A")).toContainText("A1 ✓");
  await expect(addendaOf("A")).toContainText("A2 ✓");
  await shot(page, "prices-open-to-check", addendaOf("D"));
  await page.getByRole("navigation", { name: "Breadcrumb" }).getByRole("button", { name: "Procurement" }).click();
  await expect(cell("A")).toContainText("$", { timeout: 20_000 });
  await expect(cell("C")).toContainText("A2 to check");
  await shot(page, "board-prices-open", cell("C"));

  // 13. A clarification to C alone, from the sheet's three dots.
  await planner.getByRole("button", { name: /^Tender for Town Planner: Closed/ }).click();
  await sheet.getByRole("button", { name: "Town Planner tender actions" }).click();
  await page.getByRole("menuitem", { name: "Send a clarification…" }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByLabel("Firm").selectOption({ label: firm("C").name });
  await dialog.getByRole("button", { name: "Open Send" }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: `Clarification to ${firm("C").name}` })).toBeVisible();
  await expect(dialog.getByLabel("To")).toHaveValue(firm("C").email);
  await expect(dialog.getByLabel("Subject")).toHaveValue("Clarification: Town Planner proposal");
  const note = dialog.getByLabel("Note");
  await expect(note).toHaveValue(/^Cremorne Planning,\n\nWe are reviewing your proposal for Town Planner/);
  await note.fill(`${await note.inputValue()}Please confirm your proposal allows for Addendum 2 (the revised site plan).\n`);
  await shot(page, "clarification-to-c");
  const clarified = page.waitForResponse(r => r.url().endsWith(`/projects/${project}/transmittals`) && r.request().method() === "POST");
  await dialog.getByRole("button", { name: "Send", exact: true }).click();
  expect((await clarified).status()).toBe(202);
  await expect.poll(async () => (await since()).filter(m => m.subject === "Clarification: Town Planner proposal").map(m => m.to.filter(a => firms.some(o => o.email === a))), { timeout: 10_000 })
    .toEqual([[firm("C").email]]);

  // 14. Award to A from the prices: the dialog's lines, then the review.
  await openSheet(/^Tender for Town Planner: Closed/);
  await expect(sheet.getByLabel("History")).toContainText(new RegExp(`Clarification sent to ${firm("C").name}, TR-\\d{3}`));
  await sheet.getByRole("button", { name: "Town Planner tender actions" }).click();
  await page.getByRole("menuitem", { name: "Open prices" }).click();
  const award = page.getByRole("button", { name: `Award to ${firm("A").name}`, exact: true });
  await expect(award).toBeEnabled({ timeout: 20_000 });
  // Four firms with the documents panel open: each column keeps room for its
  // total and Award, and the table scrolls inside its panel. The click below
  // (no force) fails if anything covers the button.
  await expect(page.getByRole("button", { name: "Hide documents" })).toBeVisible();
  await expect(page.locator(".consultant-comparison .prices-total")).toContainText(dollars(fees.A * stages.length));
  await shot(page, "prices-compared");
  await award.click();
  dialog = page.getByRole("dialog");
  const saveFirm = dialog.getByRole("button", { name: "Save firm and continue" });
  if (await saveFirm.isVisible().catch(() => false)) await saveFirm.click();
  await expect(dialog.getByRole("heading", { name: "Combine Lines", exact: true })).toBeVisible();
  await expect(dialog.getByText("To be written:")).toContainText(dollars(fees.A * stages.length));
  await dialog.getByRole("button", { name: "Next: review" }).click();
  await shot(page, "award-review");
  await dialog.getByRole("button", { name: "Award and write to cost plan" }).click();
  await expect(page.getByRole("button", { name: "Undo award", exact: true })).toBeVisible({ timeout: 20_000 });

  // 15. Close-out letters: the award letter first, a notice to B, C and D.
  await openSheet(/^Tender for Town Planner: Awarded/);
  await expect(sheet.locator(".register-status")).toHaveText("Awarded");
  await sheet.getByRole("button", { name: "Close-out letters" }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog.locator(".tender-closeout-letter h3")).toHaveText([
    `Award letter · ${firm("A").name}`, `Unsuccessful notice · ${firm("B").name}`, `Unsuccessful notice · ${firm("C").name}`, `Unsuccessful notice · ${firm("D").name}`]);
  await expect(dialog.getByLabel(`Letter to ${firm("A").name}`)).toHaveValue(/your proposal has been accepted/);
  for (const r of ["B", "C", "D"] as const) {
    await expect(dialog.getByLabel(`Letter to ${firm(r).name}`)).toHaveValue(/your proposal was not successful/);
    await expect(dialog.getByLabel(`Letter to ${firm(r).name}`)).not.toHaveValue(new RegExp(`${firm("A").name}|\\$`));
  }
  await shot(page, "close-out-letters");
  await dialog.getByRole("button", { name: "Send 4 letters" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(sheet.locator(".reg-notice")).toHaveText(/^Sent 4 letters \(TR-\d{3}(, TR-\d{3}){3}\), the award letter first\./);
  await expect.poll(async () => (await since()).filter(m => m.subject === "Your proposal for Town Planner").length, { timeout: 10_000 }).toBe(4);
  for (const m of (await since()).filter(m => m.subject === "Your proposal for Town Planner")) expect(m.to.filter(a => firms.some(o => o.email === a))).toHaveLength(1);

  // A firm's page after award says only that it is decided.
  await guests.B.reload();
  await expect(guests.B.getByText("This request for proposal has been decided.")).toBeVisible();
  await expect(guests.B.locator("body")).not.toContainText(firm("A").name);
  await shot(guests.B, "firm-b-decided");

  // 16. The tender record downloads as one PDF.
  await sheet.getByRole("button", { name: "Town Planner tender actions" }).click();
  const download = page.waitForEvent("download");
  await page.getByRole("menuitem", { name: "Tender record (PDF)" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^Tender record.*\.pdf$/);
  const record = await page.request.get(`/api/projects/${project}/packages/${pkg}/tender/record`);
  expect(record.status()).toBe(200);
  expect((await record.body()).subarray(0, 4).toString()).toBe("%PDF");
  await shot(page, "tender-record", sheet.getByRole("table", { name: "Close-out letters" }));

  for (const c of contexts) await c.close();
});
