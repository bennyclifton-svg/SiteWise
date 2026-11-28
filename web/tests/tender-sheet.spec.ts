import { expect, test, type Page } from "@playwright/test";

const origin = { Origin: "http://127.0.0.1:4173" };

// docs/plans/2026-11-26-tender-management.md, section 6 (slice 1): the RFT
// cell opens the Tender sheet; a firm with no email blocks Release; the
// email cell writes the firm; Release sends one message to each firm and
// the sheet's statuses follow; the firm's link page has Download all and a
// receipt to the minute.

// Each test has its own e2e org: a free org sends ten messages a day, and
// the other specs send from org a.
async function issuedPackage(page: Page, org: string) {
  const { token } = await (await page.request.post(`/__e2e/invite?org=${org}`)).json();
  await page.goto(`/#token=${token}`);
  // A free account sends after a week (review MEDIUM-3).
  await page.request.post("/__e2e/age-accounts");
  await page.getByLabel("New project").fill("Tender period");
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await page.waitForURL(/\/projects\/[0-9a-f-]{36}$/);
  const project = new URL(page.url()).pathname.split("/").pop()!;
  const row = await (await page.request.post(`/api/projects/${project}/procurement/rows`, { headers: origin, data: { discipline_id: "consultant.town_planner" } })).json();
  for (const name of ["Acme Planning", "Bayside Planning"]) {
    await page.request.post(`/api/projects/${project}/procurement/packages/${row.id}/invitations`, { headers: origin, data: { name } });
  }
  const report = await (await page.request.post(`/api/projects/${project}/reports`, { headers: origin, data: { kind: "rfp", package_id: row.id } })).json();
  await page.request.post(`/api/reports/${report.id}/draft`, { headers: origin, data: { use_last_completed: true } });
  expect((await page.request.post(`/__e2e/issue-rft?report=${report.id}`)).status()).toBe(204);
  await page.reload();
  return { project, pkg: row.id as string };
}

test("Release from the Tender sheet: no email blocks it, the email cell writes the firm, each firm is sent its own", async ({ page, browser }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const { pkg } = await issuedPackage(page, "c");
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  const planner = page.getByRole("row", { name: /^Town Planner/ });
  await planner.getByRole("button", { name: /^Tender for Town Planner: Release$/ }).click();

  const sheet = page.getByRole("region", { name: /Town Planner tender/ });
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText("Procurement");
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText("Tender");
  await expect(sheet.getByRole("heading", { level: 1 })).toContainText("Town Planner");
  await expect(sheet.locator(".register-status")).toHaveText("Ready");
  await expect(sheet.getByText("No queries")).toBeVisible();

  // No email: the sheet says so, and the dialog blocks Release by name.
  const acme = sheet.getByLabel("Email for Acme Planning");
  await expect(acme).toHaveAttribute("placeholder", "add email");
  await expect(acme).toHaveValue("");
  await expect(sheet.getByText("Add an email for Acme Planning, or remove it.")).toBeVisible();
  await sheet.getByRole("button", { name: "Release", exact: true }).click();
  let dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("alert").filter({ hasText: "Add an email for Acme Planning, or remove it." })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Release to 2 firms" })).toBeDisabled();
  await expect(dialog).toContainText("Firms download these from their link; nothing is attached");
  await dialog.getByRole("button", { name: "Cancel" }).click();

  // A refused address is not kept: the cell goes back and the sheet says why.
  const refused = page.waitForResponse(r => r.url().includes("/email") && r.request().method() === "PUT");
  await acme.fill("not an email");
  await acme.press("Enter");
  expect((await refused).status()).toBe(422);
  await expect(sheet.getByRole("alert")).toContainText("give one email address");
  await expect(acme).toHaveValue("");

  // The email cell writes the firm record.
  for (const [firm, email] of [["Acme Planning", "tenders@acme.test"], ["Bayside Planning", "office@bayside.test"]]) {
    const cell = sheet.getByLabel(`Email for ${firm}`);
    const saved = page.waitForResponse(r => r.url().includes("/email") && r.request().method() === "PUT");
    await cell.fill(email);
    await cell.press("Enter");
    expect((await saved).status()).toBe(200);
    await expect(sheet.getByLabel(`Email for ${firm}`)).toHaveValue(email);
  }
  await expect(sheet.getByText("Release to 2 firms: each gets its own email and link.")).toBeVisible();

  // The closing is set on the page (tender assembly 4.5); the dialog reads it.
  const closing = page.waitForResponse(r => r.url().endsWith(`/packages/${pkg}/tender`) && r.request().method() === "PATCH");
  await sheet.getByLabel("Closing date").fill("2099-12-11");
  await sheet.getByLabel("Closing date").press("Enter");
  expect((await closing).ok()).toBeTruthy();
  await expect(sheet.getByLabel("Closing time")).toHaveValue("17:00");
  await expect(sheet.getByLabel("Accept late tenders")).toBeChecked();

  // Release: each firm with its address, the closing, the one press.
  // Mail from this test only: another spec may have released first.
  const already = ((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []).length;
  await sheet.getByRole("button", { name: "Release", exact: true }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Acme Planning: tenders@acme.test");
  await expect(dialog).toContainText("Bayside Planning: office@bayside.test");
  await expect(dialog).toContainText("Friday 11 December 2099 at 5:00 pm AEDT");
  const posted = page.waitForRequest(r => r.url().endsWith(`/packages/${pkg}/tender/release`) && r.method() === "POST");
  await dialog.getByRole("button", { name: "Release to 2 firms" }).click();
  expect((await posted).postDataJSON()).toEqual({ closes_on: "2099-12-11", closes_time: "17:00", accept_late: true });
  await expect(dialog).toHaveCount(0);
  await expect(sheet.locator(".reg-notice")).toHaveText(/^Released to 2 firms \(TR-\d{3}, TR-\d{3}\)\. Each message is in Messages\.$/);
  await expect(sheet.getByLabel("History")).toContainText(/Released to 2 firms \(TR-\d{3}, TR-\d{3}\)/);
  await expect(sheet.locator(".register-status")).toHaveText("Out to tender");
  await expect(sheet.locator(".register-chip").nth(1)).toHaveText(/^Closes Fri 11 Dec, 5:00 pm AEDT · \d+ days$/);
  await expect(sheet.getByText("Friday 11 December 2099 at 5:00 pm AEDT")).toBeVisible();
  await expect(sheet.getByText("Accepted, marked late")).toBeVisible();
  for (const firm of ["Acme Planning", "Bayside Planning"]) {
    await expect(sheet.getByRole("row", { name: new RegExp(`^${firm}`) })).toContainText(/Sent \d/);
  }
  await expect(sheet.getByRole("button", { name: "Release", exact: true })).toHaveCount(0);
  await expect.poll(async () => ((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []).slice(already).filter((m: { subject: string }) => m.subject.startsWith("Invitation to submit a proposal")).length, { timeout: 10_000 }).toBe(2);
  const sent = ((await (await page.request.get("/__e2e/mail-sent")).json()).sent as { to: string[]; subject: string; link: string }[]).slice(already).filter(m => m.subject.startsWith("Invitation to submit a proposal"));
  // Each message names one firm's address and never the other's.
  for (const m of sent) expect(m.to.filter(a => a.endsWith("acme.test") || a.endsWith("bayside.test"))).toHaveLength(1);
  await page.screenshot({ path: "test-results/tender-sheet-released.png", fullPage: true });

  // Decline, with a reason, and Undo decline.
  const bayside = sheet.getByRole("row", { name: /^Bayside Planning/ });
  await bayside.getByRole("button", { name: "Decline…" }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByLabel("Reason").fill("Fully booked");
  await dialog.getByRole("button", { name: "Mark declined" }).click();
  await expect(bayside).toContainText("Declined");
  await expect(bayside).toContainText("“Fully booked”");
  await expect(bayside).toHaveAttribute("data-declined", "");
  await bayside.getByRole("button", { name: "Undo decline" }).click();
  await expect(bayside).toContainText(/Sent \d/);
  await expect(bayside).not.toHaveAttribute("data-declined", "");

  // Back on Procurement, the cell reads the tender and the chips say Sent.
  await page.getByRole("navigation", { name: "Breadcrumb" }).getByRole("button", { name: "Procurement" }).click();
  await expect(planner.getByRole("button", { name: /^Tender for Town Planner: Out to tender/ })).toBeVisible();
  await expect(planner.locator("td.firm-slot").first()).toContainText(/Sent \d/);

  // The firm's link page, opened on the link Release sent Acme: the closing
  // first, Download all (a zip), then the drop box at 200 MB, and a receipt
  // to the minute.
  const acmeLink = sent.find(m => m.to.includes("tenders@acme.test"))!.link;
  expect(acmeLink).toMatch(/\/g#t=[0-9a-f]{64}$/);
  expect(sent.find(m => m.to.includes("office@bayside.test"))!.link).not.toBe(acmeLink);
  const guestContext = await browser.newContext();
  const guest = await guestContext.newPage();
  await guest.goto(acmeLink);
  await expect(guest.getByText(/^Proposals close in \d+ days, Friday 11 December at 5:00 pm AEDT$/)).toBeVisible();
  await expect(guest.getByText(/works until the request for proposal is decided/)).toBeVisible();
  const all = guest.getByRole("link", { name: "Download all" });
  await expect(all).toHaveAttribute("href", /\/api\/guest\/documents\.zip\?share=/);
  await expect(guest.getByRole("heading", { name: "Request", exact: true })).toBeVisible();
  const zip = await guest.request.get((await all.getAttribute("href"))!);
  expect(zip.status()).toBe(200);
  expect(zip.headers()["content-type"]).toContain("zip");
  expect((await zip.body()).subarray(0, 2).toString()).toBe("PK");
  await expect(guest.getByRole("heading", { name: "Your proposal" })).toBeVisible();
  await expect(guest.getByText("up to 200 MB each")).toBeVisible();
  const pdf = await (await page.request.get(`/__e2e/proposal.pdf?firm=Acme%20Planning&abn=9&lines=${encodeURIComponent("Fee~100000")}`)).body();
  await guest.locator('input[type="file"]').setInputFiles([{ name: "acme-tender.pdf", mimeType: "application/pdf", buffer: pdf }]);
  // The receipt names the minute, from the server's time of receipt.
  await expect(guest.locator(".guest-received li")).toHaveText([/^Received \d{1,2}:\d{2} [ap]m, \w+day \d{1,2} \w+ \d{4}\. acme-tender\.pdf$/], { timeout: 20_000 });
  // Slice 2: lodging again before closing replaces the tender, and the page says so.
  await expect(guest.getByText("Lodging again before closing replaces the earlier proposal.")).toBeVisible();
  await guest.screenshot({ path: "test-results/tender-link-page.png", fullPage: true });
  await guestContext.close();

  // Held until closing (owner, D7): the PM sees when it came and no figure,
  // on the board and on the sheet.
  await page.reload();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  const acmeCell = planner.locator("td.firm-slot").filter({ hasText: "Acme Planning" });
  await expect(acmeCell.locator(".firm-chip-held")).toHaveText("Held until closing", { timeout: 20_000 });
  await expect(acmeCell.locator(".firm-chip")).toHaveAttribute("title", /Tendered .*Figures held until closing/);
  await expect(acmeCell).not.toContainText("$");
  // Its document is sealed: listed with when it came, nothing to open.
  await expect(page.locator('tbody.reg-doc[data-filename="acme-tender.pdf"]')).toContainText(/Tender received \d{1,2}:\d{2} [ap]m, held until closing/);
  await planner.getByRole("button", { name: /^Tender for Town Planner: Out to tender/ }).click();
  await expect(sheet.getByRole("row", { name: /^Acme Planning/ })).toContainText("· held");
  await expect(sheet.getByRole("row", { name: /^Acme Planning/ })).not.toContainText("$");
  await expect(sheet.getByText("Held until closing", { exact: true })).toBeVisible();
  await sheet.getByRole("button", { name: "Town Planner tender actions" }).click();
  await expect(page.getByRole("menuitem", { name: "Open prices" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.screenshot({ path: "test-results/tender-sheet-held.png", fullPage: true });
});

// Slice 3: Add addendum from the sheet with one answer and a document; it
// goes to both firms, the Addenda band lists it, and the firm's link page
// shows it, New until opened.
test("Add addendum from the Tender sheet reaches the firm's link page", async ({ page, browser }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const { project, pkg } = await issuedPackage(page, "d");
  const base = `/api/projects/${project}/packages/${pkg}/tender`;
  const before = await (await page.request.get(base)).json();
  for (const [i, email] of ["tenders@acme.test", "office@bayside.test"].entries()) {
    const f = before.tenderers[i];
    expect((await page.request.put(`/api/projects/${project}/procurement/packages/${pkg}/invitations/${f.firm_id}/email`, { headers: origin, data: { email, version: f.firm_version } })).status()).toBe(200);
  }
  expect((await page.request.post(`${base}/release`, { headers: origin, data: { closes_on: "2099-12-11", closes_time: "17:00", accept_late: true } })).status()).toBe(202);
  expect((await page.request.post(`/__e2e/file-document?project=${project}&title=${encodeURIComponent("Revised roof plan")}&kind=drawing`, { data: "Revised roof plan, sheet A-401 rev C." })).ok()).toBeTruthy();
  await page.reload();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  const planner = page.getByRole("row", { name: /^Town Planner/ });
  await planner.getByRole("button", { name: /^Tender for Town Planner: Out to tender/ }).click();
  const sheet = page.getByRole("region", { name: /Town Planner tender/ });
  await expect(sheet.getByText("No addenda issued")).toBeVisible();

  const already = ((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []).length;
  await sheet.getByRole("button", { name: "Add addendum" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Addendum 1 to");
  await expect(dialog).toContainText("The firm that asked is never named.");
  await dialog.getByLabel("Question 1").fill("Is scaffold by others?");
  await expect(dialog.getByRole("button", { name: "Issue to 2 firms" })).toBeDisabled();
  await dialog.getByLabel("Answer 1").fill("No. Include all scaffold.");
  await dialog.getByLabel("Find a filed document").fill("roof");
  await dialog.getByRole("checkbox", { name: /Revised roof plan/ }).check();
  await expect(dialog).toContainText("Acme Planning: tenders@acme.test");
  const issued = page.waitForResponse(r => /\/tender\/addenda\/[0-9a-f-]{36}\/issue$/.test(r.url()) && r.request().method() === "POST");
  await dialog.getByRole("button", { name: "Issue to 2 firms" }).click();
  expect((await issued).status()).toBe(202);
  await expect(dialog).toHaveCount(0);
  await expect(sheet.locator(".reg-notice")).toHaveText("Addendum 1 issued to 2 firms. Each message is in Messages.");
  const addenda = sheet.getByRole("table", { name: "Addenda" });
  await expect(addenda.getByRole("row", { name: /^1 / })).toContainText("1 answer · 1 document");
  await expect(addenda.getByRole("row", { name: /^1 / })).toContainText("0 of 2");
  await expect(sheet.getByLabel("History")).toContainText("Addendum 1 issued to 2 firms");
  await expect(sheet.getByRole("row", { name: /^Acme Planning/ })).toContainText("A1 not opened");
  await page.screenshot({ path: "test-results/tender-sheet-addendum.png", fullPage: true });

  await expect.poll(async () => ((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []).slice(already).filter((m: { subject: string }) => m.subject.startsWith("Addendum 1")).length, { timeout: 10_000 }).toBe(2);
  const sent = (await (await page.request.get("/__e2e/mail-sent")).json()).sent as { to: string[]; subject: string; link: string }[];
  // The newest invitation to Acme: an earlier test released another project to the same address.
  const link = sent.filter(m => m.subject.startsWith("Invitation to submit a proposal") && m.to.includes("tenders@acme.test")).at(-1)!.link;
  const guestContext = await browser.newContext();
  const guest = await guestContext.newPage();
  await guest.goto(link);
  const section = guest.getByRole("region", { name: "Addenda" });
  await expect(section.getByRole("heading", { name: "Addenda" })).toBeVisible();
  await expect(section.getByRole("row", { name: /Addendum 1/ })).toContainText("New");
  await expect(section).toContainText("Revised roof plan");
  await expect(section.getByRole("link", { name: "Download notice" })).toHaveAttribute("href", /\/api\/guest\/addenda\/[0-9a-f-]{36}\/file\?share=/);
  const notice = await guest.request.get((await section.getByRole("link", { name: "Download notice" }).getAttribute("href"))!);
  expect(notice.status()).toBe(200);
  expect((await notice.body()).subarray(0, 4).toString()).toBe("%PDF");
  await guest.screenshot({ path: "test-results/tender-link-addenda.png", fullPage: true });
  await guest.reload();
  await expect(section.getByRole("row", { name: /Addendum 1/ })).not.toContainText("New");
  await guestContext.close();

  await page.reload();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  await planner.getByRole("button", { name: /^Tender for Town Planner: Out to tender/ }).click();
  await expect(sheet.getByRole("table", { name: "Addenda" }).getByRole("row", { name: /^1 / })).toContainText("1 of 2");
  await expect(sheet.getByRole("row", { name: /^Acme Planning/ })).toContainText("A1 opened");
});

// Slice 4: a firm asks on its link page; the PM sees TQ-1 on the sheet,
// opens its register sheet and comes back, answers it in an addendum; the
// firm's page reads Answered in Addendum 1, and the other firm's page shows
// neither the question as its own nor who asked.
test("A firm's question on its link page is answered in an addendum", async ({ page, browser }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const { project, pkg } = await issuedPackage(page, "e");
  const base = `/api/projects/${project}/packages/${pkg}/tender`;
  const before = await (await page.request.get(base)).json();
  for (const [i, email] of ["tenders@acme.test", "office@bayside.test"].entries()) {
    const f = before.tenderers[i];
    expect((await page.request.put(`/api/projects/${project}/procurement/packages/${pkg}/invitations/${f.firm_id}/email`, { headers: origin, data: { email, version: f.firm_version } })).status()).toBe(200);
  }
  const already = ((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []).length;
  expect((await page.request.post(`${base}/release`, { headers: origin, data: { closes_on: "2099-12-11", closes_time: "17:00", accept_late: true } })).status()).toBe(202);
  // This Release's two invitations: earlier tests released other projects to the same addresses.
  const invitations = async () => (((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []) as { to: string[]; subject: string; link: string }[])
    .slice(already).filter(m => m.subject.startsWith("Invitation to submit a proposal"));
  await expect.poll(async () => (await invitations()).length, { timeout: 10_000 }).toBe(2);
  const sent = await invitations();
  const acmeLink = sent.find(m => m.to.includes("tenders@acme.test"))!.link;
  const baysideLink = sent.find(m => m.to.includes("office@bayside.test"))!.link;

  // The firm asks on its own page; the receipt is the server's time.
  const acmeContext = await browser.newContext();
  const acme = await acmeContext.newPage();
  await acme.goto(acmeLink);
  const questions = acme.getByRole("region", { name: "Questions" });
  await expect(questions.getByRole("heading", { name: "Questions" })).toBeVisible();
  await expect(questions).toContainText("no other invited firm is told who asked");
  await expect(questions.getByRole("button", { name: "Send question" })).toBeDisabled();
  await questions.getByLabel("Your question").fill("Is <b>scaffold</b> by others?");
  const asked = acme.waitForResponse(r => r.url().endsWith("/api/guest/question") && r.request().method() === "POST");
  await questions.getByRole("button", { name: "Send question" }).click();
  expect((await asked).status()).toBe(201);
  const mine = questions.getByRole("list", { name: "Your questions" }).getByRole("listitem");
  // Plain text: the markup shows as typed, never as HTML.
  await expect(mine).toHaveCount(1);
  await expect(mine.first()).toContainText("Is <b>scaffold</b> by others?");
  await expect(mine.first()).toContainText(/Sent \d{1,2}:\d{2} [ap]m, \w+day \d{1,2} \w+ \d{4}\. The answer will reach every invited firm in an addendum\./);
  await expect(questions.locator("b")).toHaveCount(0);
  await acme.screenshot({ path: "test-results/tender-link-question.png", fullPage: true });

  // The PM's sheet lists TQ-1 with the firm; the row opens its register sheet.
  await page.reload();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  const planner = page.getByRole("row", { name: /^Town Planner/ });
  await planner.getByRole("button", { name: /^Tender for Town Planner: Out to tender/ }).click();
  const sheet = page.getByRole("region", { name: /Town Planner tender/ });
  const queries = sheet.getByRole("table", { name: "Queries" });
  const tq1 = queries.getByRole("row", { name: /TQ-1/ });
  await expect(tq1).toContainText("Is <b>scaffold</b> by others?");
  await expect(tq1).toContainText("Acme Planning");
  await expect(tq1.locator(".register-chip")).toHaveText("Open");
  await expect(sheet.getByLabel("History")).toContainText("TQ-1 asked by Acme Planning");
  await tq1.getByRole("button", { name: "Open TQ-1" }).click();
  const row = page.getByRole("region", { name: /^TQ-1/ });
  await expect(row.getByRole("heading", { level: 1 })).toContainText("TQ-1");
  await expect(row).toContainText("seen by the project team only");
  await expect(row).toContainText("on the firm's link");
  await expect(row).toContainText("Answer it once, to every tenderer");
  await page.screenshot({ path: "test-results/tender-query-sheet.png", fullPage: true });
  await page.getByRole("navigation", { name: "Breadcrumb" }).getByRole("button", { name: "Town Planner tender" }).click();
  await expect(queries).toBeVisible();

  // Answer once, to all: the dialog offers the open query, its question filled in.
  await sheet.getByRole("button", { name: "Add addendum" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("checkbox", { name: /TQ-1/ }).check();
  await expect(dialog.getByLabel("Question 1")).toHaveValue("Is <b>scaffold</b> by others?");
  await expect(dialog).toContainText("Reword so the asker cannot be identified.");
  await dialog.getByLabel("Question 1").fill("Is scaffold by others?");
  await dialog.getByLabel("Answer 1").fill("No. Include all scaffold.");
  const issued = page.waitForResponse(r => /\/tender\/addenda\/[0-9a-f-]{36}\/issue$/.test(r.url()) && r.request().method() === "POST");
  await dialog.getByRole("button", { name: "Issue to 2 firms" }).click();
  expect((await issued).status()).toBe(202);
  await expect(dialog).toHaveCount(0);
  await expect(tq1.locator(".register-chip")).toHaveText("Answered in Addendum 1");
  await page.screenshot({ path: "test-results/tender-sheet-queries.png", fullPage: true });

  // The firm that asked reads the answer's addendum; the other firm's page
  // shows the addendum but not the question as anyone's, nor who asked.
  await acme.reload();
  await expect(mine.first()).toContainText("Answered in Addendum 1.");
  await expect(acme.getByRole("region", { name: "Addenda" }).getByRole("row", { name: /Addendum 1/ })).toBeVisible();
  await acmeContext.close();
  const baysideContext = await browser.newContext();
  const bayside = await baysideContext.newPage();
  await bayside.goto(baysideLink);
  await expect(bayside.getByRole("region", { name: "Addenda" }).getByRole("row", { name: /Addendum 1/ })).toBeVisible();
  const theirs = bayside.getByRole("region", { name: "Questions" });
  await expect(theirs.getByRole("button", { name: "Send question" })).toBeVisible();
  await expect(theirs.getByRole("list", { name: "Your questions" })).toHaveCount(0);
  await expect(bayside.locator("body")).not.toContainText("scaffold");
  await expect(bayside.locator("body")).not.toContainText("Acme");
  await baysideContext.close();

  // On the register in Correspondence, it is a Tender query, answered.
  await page.getByRole("button", { name: "Correspondence", exact: true }).click();
  const listed = page.getByRole("row", { name: /TQ-1/ });
  await expect(listed).toContainText("Tender query");
  await expect(listed).toContainText("Acme Planning");
  await expect(listed).toContainText("Answered in Addendum 1");
});

// Slice 5: after closing, a clarification goes to one firm from the sheet's
// three dots; after award, Close-out letters sends the award letter first
// and a notice to the other firm, each to its own address; the tender
// record downloads as one PDF.
test("Close out: a clarification to one firm, the close-out letters, the tender record", async ({ page, browser }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const { project, pkg } = await issuedPackage(page, "f");
  const base = `/api/projects/${project}/packages/${pkg}/tender`;
  const before = await (await page.request.get(base)).json();
  for (const [i, email] of ["tenders@acme.test", "office@bayside.test"].entries()) {
    const f = before.tenderers[i];
    expect((await page.request.put(`/api/projects/${project}/procurement/packages/${pkg}/invitations/${f.firm_id}/email`, { headers: origin, data: { email, version: f.firm_version } })).status()).toBe(200);
  }
  const already = ((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []).length;
  expect((await page.request.post(`${base}/release`, { headers: origin, data: { closes_on: "2099-12-11", closes_time: "17:00", accept_late: true } })).status()).toBe(202);
  const since = async () => (((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? []) as { to: string[]; subject: string; link: string }[]).slice(already);
  await expect.poll(async () => (await since()).filter(m => m.subject.startsWith("Invitation to submit a proposal")).length, { timeout: 10_000 }).toBe(2);
  const invitations = (await since()).filter(m => m.subject.startsWith("Invitation to submit a proposal"));
  // Both firms lodge on their own link pages.
  for (const [firm, address] of [["Acme Planning", "tenders@acme.test"], ["Bayside Planning", "office@bayside.test"]]) {
    const context = await browser.newContext();
    const guest = await context.newPage();
    await guest.goto(invitations.find(m => m.to.includes(address))!.link);
    const pdf = await (await page.request.get(`/__e2e/proposal.pdf?firm=${encodeURIComponent(firm)}&abn=9&lines=${encodeURIComponent("Fee~100000")}`)).body();
    await guest.locator('input[type="file"]').setInputFiles([{ name: `${firm}.pdf`, mimeType: "application/pdf", buffer: pdf }]);
    await expect(guest.locator(".guest-received li")).toHaveCount(1, { timeout: 20_000 });
    await context.close();
  }
  // The clock passes closing.
  expect((await page.request.post(`/__e2e/close-tender?pkg=${pkg}`)).status()).toBe(204);
  await page.reload();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  const planner = page.getByRole("row", { name: /^Town Planner/ });
  await planner.getByRole("button", { name: /^Tender for Town Planner: Closed/ }).click();
  const sheet = page.getByRole("region", { name: /Town Planner tender/ });
  await expect(sheet.locator(".register-status")).toHaveText("Closed");

  // A clarification: chosen from the three dots, Send opens To that firm alone.
  await sheet.getByRole("button", { name: "Town Planner tender actions" }).click();
  await page.getByRole("menuitem", { name: "Send a clarification…" }).click();
  let dialog = page.getByRole("dialog");
  await dialog.getByLabel("Firm").selectOption({ label: "Bayside Planning" });
  await dialog.getByRole("button", { name: "Open Send" }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: "Clarification to Bayside Planning" })).toBeVisible();
  await expect(dialog.getByLabel("To")).toHaveValue("office@bayside.test");
  await expect(dialog.getByLabel("To")).toHaveAttribute("readonly", "");
  await expect(dialog.getByLabel("Subject")).toHaveValue("Clarification: Town Planner proposal");
  await expect(dialog.getByLabel("Note")).toHaveValue(/^Bayside Planning,\n\nWe are reviewing your proposal for Town Planner/);
  const clarified = page.waitForResponse(r => r.url().endsWith(`/projects/${project}/transmittals`) && r.request().method() === "POST");
  await dialog.getByRole("button", { name: "Send", exact: true }).click();
  expect((await clarified).status()).toBe(202);
  await page.reload();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  await planner.getByRole("button", { name: /^Tender for Town Planner: Closed/ }).click();
  await expect(sheet.getByLabel("History")).toContainText(/Clarification sent to Bayside Planning, TR-\d{3}/);

  // Awarded to Acme: Close-out letters is the primary action.
  expect((await page.request.post(`/api/projects/${project}/cost-plan/prepare`, { headers: origin, data: {} })).ok()).toBeTruthy();
  expect((await page.request.post(`/__e2e/award?pkg=${pkg}&firm=${encodeURIComponent("Acme Planning")}`)).status()).toBe(204);
  await page.reload();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  await planner.getByRole("button", { name: /^Tender for Town Planner: Awarded/ }).click();
  await expect(sheet.locator(".register-status")).toHaveText("Awarded");
  await sheet.getByRole("button", { name: "Close-out letters" }).click();
  dialog = page.getByRole("dialog");
  const letters = dialog.locator(".tender-closeout-letter h3");
  await expect(letters).toHaveText(["Award letter · Acme Planning", "Unsuccessful notice · Bayside Planning"]);
  await expect(dialog).toContainText("Firms that did not tender get nothing.");
  await expect(dialog.getByLabel("Letter to Bayside Planning")).toHaveValue(/not successful/);
  await expect(dialog.getByLabel("Letter to Bayside Planning")).not.toHaveValue(/Acme/);
  await page.screenshot({ path: "test-results/tender-close-out.png", fullPage: true });
  const sent = page.waitForResponse(r => r.url().endsWith(`${base}/close-out`) && r.request().method() === "POST");
  await dialog.getByRole("button", { name: "Send 2 letters" }).click();
  expect((await sent).status()).toBe(202);
  await expect(dialog).toHaveCount(0);
  await expect(sheet.locator(".reg-notice")).toHaveText(/^Sent 2 letters \(TR-\d{3}, TR-\d{3}\), the award letter first\./);
  const band = sheet.getByRole("table", { name: "Close-out letters" });
  await expect(band.getByRole("row", { name: /Award letter/ })).toContainText(/TR-\d{3}/);
  await expect(band.getByRole("row", { name: /Unsuccessful notice/ })).toContainText(/TR-\d{3}/);
  await expect(sheet.getByRole("button", { name: "Close-out letters" })).toBeVisible();
  await expect.poll(async () => (await since()).filter(m => m.subject === "Your proposal for Town Planner").length, { timeout: 10_000 }).toBe(2);
  const out = (await since()).filter(m => m.subject === "Your proposal for Town Planner");
  for (const m of out) expect(m.to.filter(a => a.endsWith("acme.test") || a.endsWith("bayside.test"))).toHaveLength(1);

  // The tender record downloads as one PDF.
  await sheet.getByRole("button", { name: "Town Planner tender actions" }).click();
  const download = page.waitForEvent("download");
  await page.getByRole("menuitem", { name: "Tender record (PDF)" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^Tender record.*\.pdf$/);
  const record = await page.request.get(`${base}/record`);
  expect(record.status()).toBe(200);
  expect((await record.body()).subarray(0, 4).toString()).toBe("%PDF");
});
