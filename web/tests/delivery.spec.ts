import { expect, test, type Page } from "@playwright/test";

// The register, in Correspondence since 25 November 2026: one list in the middle panel
// with sortable, movable columns, the grey new row, Go's numbers and due
// dates, a row drilled in to as a sheet with a breadcrumb back, a possible
// answer accepted with Undo, keyboard selection, a 409 retry, and a Kind
// filter that lists only kinds with rows. Synthetic project; no Jev, no model.

const headers = { Origin: "http://127.0.0.1:4173" };

/** Five working days after today in Sydney, Monday to Friday (no Program). */
function dueIn5(): string {
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Australia/Sydney", year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date());
  const d = new Date(`${today}T00:00:00Z`);
  const working = (x: Date) => x.getUTCDay() !== 0 && x.getUTCDay() !== 6;
  for (let n = 0; n < 5;) { d.setUTCDate(d.getUTCDate() + 1); if (working(d)) n++; }
  return d.toISOString().slice(0, 10);
}

const views = (page: Page) => page.getByRole("group", { name: "Project views" });
const showRegister = (page: Page) => views(page).getByRole("button", { name: "Correspondence" }).click();
const list = (page: Page) => page.locator(".register-list");
const sheet = (page: Page) => page.locator(".register-sheet");
const back = (page: Page) => page.getByRole("button", { name: "Back to Correspondence" }).click();

async function openRegister(page: Page, name: string) {
  await page.setViewportSize({ width: 1650, height: 920 });
  const { token } = await (await page.request.post("/__e2e/invite?org=a")).json();
  await page.goto(`/#token=${token}`);
  await page.getByLabel("New project").fill(name);
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await page.waitForURL(/\/projects\/[0-9a-f-]{36}$/);
  await showRegister(page);
  return new URL(page.url()).pathname.split("/").pop() as string;
}

async function raise(page: Page, title: string) {
  await page.getByLabel("Raise an RFI").fill(title);
  await page.getByLabel("Raise an RFI").press("Enter");
  await expect(list(page).locator("tr", { hasText: title })).toBeVisible();
}

async function itemOf(page: Page, project: string, title: string, kind = "") {
  const view = await (await page.request.get(`/api/projects/${project}/delivery`)).json();
  return view.items.find((i: { title: string; kind: string }) => i.title === title && (!kind || i.kind === kind));
}

test("an RFI typed in the grey row is numbered and due in five working days; a possible answer is accepted with Undo", async ({ page }) => {
  const project = await openRegister(page, "Synthetic register");
  // The right-hand panel is the documents only; the register is Correspondence's.
  await expect(page.getByRole("tablist", { name: "Right panel" })).toHaveCount(0);
  await expect(views(page).getByRole("button", { name: "Specifications" })).toHaveCount(0);
  await expect(page.getByRole("tablist", { name: "Correspondence" }).getByRole("tab", { name: "Register" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText("Nothing is recorded yet.")).toBeVisible();
  // No Kind or System filter (owner, 25 Nov 2026).
  await expect(page.getByLabel("Kind")).toHaveCount(0);
  await expect(page.getByLabel("System", { exact: true })).toHaveCount(0);

  await raise(page, "Basement wall waterproofing");
  const row = list(page).locator("tr", { hasText: "Basement wall waterproofing" });
  await expect(row.locator("th")).toHaveText("RFI-001");
  await expect(row.locator('td[data-field="due"]')).toContainText(dueIn5());
  await expect(row.locator('td[data-field="status"]')).toHaveText("Draft");
  await expect(row.locator('td[data-field="from"]')).toHaveText("You");

  // Undo puts the register back as it was: empty. The number is not reused
  // (migration 086): the next RFI is RFI-002.
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect(page.getByText("Nothing is recorded yet.")).toBeVisible();
  await raise(page, "Basement wall waterproofing");
  await expect(row.locator("th")).toHaveText("RFI-002");

  // Sent by the PM outside SiteWise: Open. A reply citing it files.
  const rfi = await itemOf(page, project, "Basement wall waterproofing");
  const opened = await page.request.post(`/api/projects/${project}/ops`, { headers, data: { area: "delivery", ops: [{ op: "delivery.edit", fields: { item: rfi.id, version: rfi.version, status: "open", owner_text: "Northline Structural" } }] } });
  expect(opened.ok()).toBeTruthy();
  expect((await page.request.post(`/__e2e/register-reply?project=${project}&text=${encodeURIComponent("Issued in response to RFI-002: sheet membrane, laps 150 mm.")}`)).ok()).toBeTruthy();
  await page.reload();
  // The view is remembered for this viewer.
  await expect(views(page).getByRole("button", { name: "Correspondence" })).toHaveAttribute("aria-current", "page");
  await expect(row.locator('td[data-field="status"]')).toContainText("1 to check");
  await expect(row.locator('td[data-field="with"]')).toHaveText("Northline Structural");

  // The row drills in to its sheet; its history carries the possible answer.
  await row.locator('td[data-field="title"]').click();
  await expect(list(page)).toBeHidden();
  await expect(page.getByRole("navigation", { name: "Breadcrumb" }).locator('[aria-current="page"]')).toHaveText("RFI-002");
  await expect(sheet(page).getByRole("heading", { name: "RFI-002 · Basement wall waterproofing" })).toBeVisible();
  await expect(sheet(page).locator(".register-sheet-head .register-status")).toHaveText("Open · with Northline Structural");
  const history = sheet(page).getByRole("list", { name: "History" });
  await expect(history.locator("li")).toHaveText([/Raised by .+@.+ · draft/, /Draft → Open/, /Possible answer: Engineer's reply/]);
  await history.getByRole("button", { name: "Accept", exact: true }).click();
  await expect(sheet(page).locator(".register-sheet-head .register-status")).toHaveText("Answered · with you");
  await expect(history.locator("li")).toHaveText([/Raised by .+@.+ · draft/, /Draft → Open/, /Open → Answered/, /Answered by Engineer's reply/]);
  await expect(history.locator('li[data-tone="answer"]')).toHaveCount(1);
  await sheet(page).getByRole("button", { name: "Undo", exact: true }).click();
  await expect(sheet(page).locator(".register-sheet-head .register-status")).toHaveText("Open · with Northline Structural");
  // The breadcrumb goes back to the list.
  await back(page);
  await expect(sheet(page)).toHaveCount(0);
  await expect(row.locator('td[data-field="status"]')).toContainText("1 to check");
});

test("keyboard selection, F2 to edit, sorting and moving columns, and a 409 retry", async ({ page }) => {
  const project = await openRegister(page, "Synthetic register keys");
  await raise(page, "Window head flashing");
  await raise(page, "Stair balustrade height");
  const table = page.getByTestId("register-table");
  const first = list(page).locator("tr", { hasText: "Window head flashing" });
  await first.locator('td[data-field="title"]').click({ modifiers: ["Control"] });
  await table.press("ArrowDown");
  await expect(list(page).locator("tr", { hasText: "Stair balustrade height" })).toHaveAttribute("aria-selected", "true");
  await table.press("Control+a");
  await expect(list(page).locator('tr[aria-selected="true"]')).toHaveCount(2);
  await table.press("Escape");
  await expect(list(page).locator('tr[aria-selected="true"]')).toHaveCount(0);

  // A heading sorts; a second click reverses.
  const subjects = list(page).locator('tbody td[data-field="title"]');
  await page.getByRole("button", { name: "Subject", exact: true }).click();
  await expect(subjects).toHaveText(["Stair balustrade height", "Window head flashing"]);
  await page.getByRole("button", { name: "Subject", exact: true }).click();
  await expect(subjects).toHaveText(["Window head flashing", "Stair balustrade height"]);
  // A heading dragged onto another moves its column, and the order is kept.
  const dt = await page.evaluateHandle(() => new DataTransfer());
  await list(page).locator("thead th", { hasText: "Status" }).dispatchEvent("dragstart", { dataTransfer: dt });
  await list(page).locator("thead th", { hasText: "Type" }).dispatchEvent("dragover", { dataTransfer: dt });
  await list(page).locator("thead th", { hasText: "Type" }).dispatchEvent("drop", { dataTransfer: dt });
  await expect(list(page).locator("thead th").first()).toHaveText(/Status/);
  await page.reload();
  await expect(list(page).locator("thead th").first()).toHaveText(/Status/);
  await page.getByRole("button", { name: "Register actions" }).click();
  await page.getByRole("menuitem", { name: "Reset columns" }).click();
  await expect(list(page).locator("thead th").first()).toHaveText(/Type/);

  // Another tab edits the row first. The screen keeps the old version (its
  // reads are held stale until the conflict), so its edit gets 409; the
  // register is read again and the second try saves.
  const before = await (await page.request.get(`/api/projects/${project}/delivery`)).json();
  let stale = true;
  await page.route("**/api/projects/*/delivery", route => stale ? route.fulfill({ json: before }) : route.continue());
  page.on("response", r => { if (r.url().endsWith("/ops") && r.status() === 409) stale = false; });
  const item = before.items.find((i: { title: string }) => i.title === "Window head flashing");
  await page.request.post(`/api/projects/${project}/ops`, { headers, data: { area: "delivery", ops: [{ op: "delivery.edit", fields: { item: item.id, version: item.version, owner_text: "Arc Architects" } }] } });
  await first.locator('td[data-field="title"]').click({ modifiers: ["Control"] });
  await table.focus();
  await table.press("F2");
  await page.keyboard.press("Control+a");
  await page.keyboard.type("Window head flashing detail");
  await page.keyboard.press("Enter");
  await expect(list(page).getByRole("alert")).toContainText("changed while you were editing");
  await expect(first.locator('td[data-field="with"]')).toHaveText("Arc Architects");
  await table.focus();
  await table.press("F2");
  await page.keyboard.press("Control+a");
  await page.keyboard.type("Window head flashing detail");
  await page.keyboard.press("Enter");
  await expect(list(page).locator("tr", { hasText: "Window head flashing detail" }).locator('td[data-field="with"]')).toHaveText("Arc Architects");
});

test("an RFI's sheet: To, Cc and Subject kept over a reload, Ref only as their ref, the transmittal from the documents, Send with its reason", async ({ page }) => {
  const project = await openRegister(page, "Synthetic RFI sheet");
  expect((await page.request.post(`/__e2e/file-document?project=${project}&title=${encodeURIComponent("Slab edge detail")}&kind=drawing`, { data: "Slab edge detail, sheet S-101." })).ok()).toBeTruthy();
  await raise(page, "Slab edge set-down");
  // One raised by someone else, with their number.
  expect((await page.request.post(`/api/projects/${project}/ops`, { headers, data: { area: "delivery", ops: [{ op: "delivery.add", fields: { kind: "rfi", title: "Builder query on stair", ref: "BLD-RFI-12", raised_by: "Main builder", raised_on: "2026-11-18" } }] } })).ok()).toBeTruthy();
  await page.reload();

  const row = list(page).locator("tr", { hasText: "Slab edge set-down" });
  await row.locator('td[data-field="title"]').click();
  const s = sheet(page);
  await expect(s.getByRole("heading", { name: "RFI-001 · Slab edge set-down" })).toBeVisible();
  // Ref is not on an RFI the PM raised.
  await expect(s.getByLabel("Their ref", { exact: true })).toHaveCount(0);
  await expect(s.getByLabel("Subject", { exact: true })).toHaveAttribute("placeholder", "RFI-001 Slab edge set-down");
  const send = s.getByRole("button", { name: "Send", exact: true });
  await expect(send).toBeDisabled();
  await expect(s.locator(".register-send-what")).toHaveText("Add who it goes to under To.");

  await s.getByLabel("To", { exact: true }).fill("eng@consult.test");
  await s.getByLabel("Cc", { exact: true }).fill("site@builder.test");
  await s.getByLabel("Subject", { exact: true }).fill("RFI-001 Slab edge set-down at the balcony");
  await s.getByLabel("Question", { exact: true }).click();
  await expect(s.getByRole("button", { name: "Undo", exact: true })).toBeVisible();
  await expect(send).toHaveAttribute("title", "Send to 2 addresses with 0 documents");

  // The transmittal from the documents beside it, with the RFI still open.
  await page.locator(".reg-doc").filter({ hasText: "Slab edge detail" }).locator("tr.reg-line").click();
  await s.getByRole("button", { name: "Update Transmittal" }).click();
  await expect(s.locator(".rfp-transmittal-table tbody tr")).toContainText("Slab edge detail");
  await expect(send).toHaveAttribute("title", "Send to 2 addresses with 1 document");

  // A reload keeps what the PM typed. The sheet's tab is kept too, so it is open again.
  await page.reload();
  await expect(s).toBeVisible();
  await expect(s.getByLabel("To", { exact: true })).toHaveValue("eng@consult.test");
  await expect(s.getByLabel("Cc", { exact: true })).toHaveValue("site@builder.test");
  await expect(s.getByLabel("Subject", { exact: true })).toHaveValue("RFI-001 Slab edge set-down at the balcony");

  // A refusal is shown in its own words, in place.
  await page.route("**/api/projects/*/transmittals", route => route.fulfill({ status: 403, contentType: "text/plain", body: "Confirm your email address to send mail." }));
  await send.click();
  await expect(s.locator(".register-send-what")).toHaveText("Confirm your email address to send mail.");
  await page.unroute("**/api/projects/*/transmittals");

  // With sending off on the server, Send is off and says why.
  await page.route("**/api/projects/*/delivery", async route => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), send_off: "Sending mail is not set up on this server." } });
  });
  await page.reload();
  await expect(s).toBeVisible();
  await expect(send).toBeDisabled();
  await expect(send).toHaveAttribute("title", "Sending mail is not set up on this server.");
  await expect(s.locator(".register-send-what")).toHaveText("Sending mail is not set up on this server.");
  await page.unroute("**/api/projects/*/delivery");

  // An RFI someone else raised shows their number as Their ref.
  await back(page);
  await list(page).locator("tr", { hasText: "Builder query on stair" }).locator('td[data-field="title"]').click();
  await expect(s.getByLabel("Their ref", { exact: true })).toHaveValue("BLD-RFI-12");
  // Nothing in it needs the PM, so its history is folded until opened.
  await s.locator("details.register-history-fold:not([open]) > summary").click();
  await expect(s.getByRole("list", { name: "History" }).locator("li").first()).toContainText("Raised by Main builder");
});

/** Calendar days after today in Sydney. */
function daysIn(n: number): string {
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Australia/Sydney", year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date());
  const d = new Date(`${today}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

// Correspondence between parties: EOT claims, notices of delay and letters.
test("an EOT claim is numbered in its own run, due by the default, assessed in part with reasons, and moves the agreed date", async ({ page }) => {
  const project = await openRegister(page, "Synthetic EOT");
  await page.getByLabel("Add as").selectOption("eot_claim");
  await page.getByLabel("Record an EOT claim received today").fill("Rain, week 47");
  await page.getByLabel("Record an EOT claim received today").press("Enter");
  const row = list(page).locator("tr", { hasText: "Rain, week 47" });
  await expect(row.locator("th")).toHaveText("EOT-1");
  await expect(row.locator('td[data-field="due"]')).toContainText(daysIn(28));
  await expect(row.locator('td[data-field="due"]')).toHaveAttribute("data-band", "typical");
  // No agreed date yet: the register says nothing has moved.
  await expect(page.locator(".register-completion")).toContainText("No agreed completion date is recorded, so nothing has moved");

  await row.locator('td[data-field="title"]').click();
  const s = sheet(page);
  await expect(s).toContainText("SiteWise's default; check your contract");
  await s.getByLabel("Days claimed").fill("5");
  await s.getByLabel("Days claimed").blur();
  await expect.poll(async () => (await itemOf(page, project, "Rain, week 47")).details.days_claimed).toBe(5);

  // Granted in part needs reasons; the standard words are offered.
  await s.getByLabel("Granted in part").check();
  await s.getByLabel("Days granted").fill("2");
  await expect(s.getByLabel("Reasons")).toHaveValue(/granted in part/);
  await s.getByRole("button", { name: "Record result" }).click();
  await expect(s.locator(".register-result > p .register-result-chip")).toHaveText("2 of 5 days granted");
  // The result is a formal response on the item's thread; a reply is correspondence.
  await expect(s.locator(".register-message .register-result-chip")).toHaveText("2 of 5 days granted");
  await s.getByLabel("Reply", { exact: true }).fill("Please send the site diary for the other three days.");
  await s.getByRole("button", { name: "Record reply" }).click();
  await expect(s.locator(".register-message")).toHaveCount(2);
  // A changed result supersedes the first; both stay.
  await s.getByRole("button", { name: "Change the result" }).click();
  await s.getByLabel("Granted", { exact: true }).check();
  await s.getByLabel("Days granted").fill("5");
  await s.getByRole("button", { name: "Record result" }).click();
  await expect(s.locator(".register-result > p .register-result-chip")).toHaveText("5 of 5 days granted");
  await expect(s.locator(".register-message[data-superseded]")).toHaveCount(1);
  await s.getByRole("button", { name: "Change the result" }).click();
  await s.getByLabel("Granted in part").check();
  await s.getByLabel("Days granted").fill("2");
  await s.getByLabel("Reasons").fill("Two days were critical.");
  await s.getByRole("button", { name: "Record result" }).click();
  await expect(s.locator(".register-result > p .register-result-chip")).toHaveText("2 of 5 days granted");
  await back(page);
  await expect(row.locator('td[data-field="status"]')).toHaveText("Assessed · 2 of 5 days granted");
  await expect(page.locator(".register-completion")).toContainText("2 days granted");

  // The agreed completion date is a project term; the date after EOTs is Go's.
  await page.getByRole("button", { name: "Register actions" }).click();
  await page.getByRole("menuitem", { name: "Project terms…" }).click();
  await page.getByLabel("Agreed completion date").fill("2027-03-01");
  await page.locator(".register-terms").getByRole("button", { name: "Save" }).click();
  await expect(page.locator(".register-completion")).toContainText("now Wednesday 3 March 2027");
  const view = await (await page.request.get(`/api/projects/${project}/delivery`)).json();
  expect(view.completion).toMatchObject({ agreed: "2027-03-01", days_granted: 2, adjusted: "2027-03-03" });

  // A second kind numbers from 1 in its own run.
  await page.getByLabel("Add as").selectOption("delay_notice");
  await page.getByLabel("Record a notice of delay received today").fill("Late steel");
  await page.getByLabel("Record a notice of delay received today").press("Enter");
  await expect(list(page).locator("tr", { hasText: "Late steel" }).locator("th")).toHaveText("NOD-1");
});

// A builder hosting the project lodges an EOT claim with the principal
// (owner, 25 November 2026): raised by us, with them until their result
// comes back, then with the host.
test("an EOT claim raised by us is lodged, with the other party, and their result comes back to us", async ({ page }) => {
  const project = await openRegister(page, "Synthetic raised EOT");
  await page.getByLabel("Add as").selectOption("eot_claim");
  await page.getByLabel("Direction").selectOption("out");
  await page.getByLabel("Raise an EOT claim").fill("Wet weather, week 48");
  await page.getByLabel("Raise an EOT claim").press("Enter");
  const row = list(page).locator("tr", { hasText: "Wet weather, week 48" });
  await expect(row.locator("th")).toHaveText("EOT-1");
  await expect(row.locator('td[data-field="from"]')).toHaveText("You");
  await expect(row.locator('td[data-field="due"]')).toContainText(daysIn(28));

  await row.locator('td[data-field="title"]').click();
  const s = sheet(page);
  await expect(s.getByLabel("Direction")).toHaveValue("out");
  await expect(s.getByLabel("Lodged")).toBeVisible();
  await expect(s).toContainText("Their response due");
  await s.getByLabel("To", { exact: true }).fill("Principal");
  await s.getByLabel("To", { exact: true }).blur();
  await expect.poll(async () => (await itemOf(page, project, "Wet weather, week 48")).with).toBe("Principal");
  await s.getByLabel("Days claimed").fill("3");
  await s.getByLabel("Days claimed").blur();
  await expect.poll(async () => (await itemOf(page, project, "Wet weather, week 48")).details.days_claimed).toBe(3);

  // Their result is recorded as it came back; the claim is then with us.
  await expect(s.getByRole("heading", { name: "Their result" })).toBeVisible();
  await s.getByLabel("Granted", { exact: true }).check();
  await s.getByLabel("Days granted").fill("3");
  await s.getByRole("button", { name: "Record result" }).click();
  await expect(s.locator(".register-sheet-head .register-status")).toHaveText("Assessed · 3 of 3 days granted · with you");
});

// A variation claim holds what was claimed. An approved amount above the
// project's approval limit waits for the principal; the Cost Plan moves only
// through its own variation.
test("a variation claim is numbered, approved above the limit waits for the principal, and an instruction is recorded", async ({ page }) => {
  const project = await openRegister(page, "Synthetic variation claim");
  await page.getByRole("button", { name: "Register actions" }).click();
  await page.getByRole("menuitem", { name: "Project terms…" }).click();
  await page.getByLabel("Approval limit in dollars").fill("10,000");
  await page.locator(".register-terms").getByRole("button", { name: "Save" }).click();
  await expect.poll(async () => (await (await page.request.get(`/api/projects/${project}/delivery`)).json()).approval_limit_cents).toBe(1000000);

  await page.getByLabel("Add as").selectOption("variation_claim");
  await page.getByLabel("Record a variation claim received today").fill("Rock excavation");
  await page.getByLabel("Record a variation claim received today").press("Enter");
  const row = list(page).locator("tr", { hasText: "Rock excavation" });
  await expect(row.locator("th")).toHaveText("VC-1");
  await row.locator('td[data-field="title"]').click();
  const s = sheet(page);
  await s.getByLabel("Amount claimed").fill("25000");
  await s.getByLabel("Amount claimed").blur();
  await expect.poll(async () => (await itemOf(page, project, "Rock excavation")).details.claimed_cents).toBe(2500000);

  await s.getByLabel("Approved at an amount").check();
  await s.getByLabel("Amount approved").fill("25,000.00");
  await s.getByRole("button", { name: "Record result" }).click();
  await expect(s).toContainText("waits for the principal's approval");
  await expect(s.locator(".register-sheet-head .register-status")).toHaveText("Approved, waiting for the principal · with Principal");
  expect((await itemOf(page, project, "Rock excavation")).status).toBe("open");
  // Recording the approval is an owner's press: a member is told so, and
  // the result stays held. (The store test covers the owner's approval.)
  await s.getByRole("button", { name: "Record the principal's approval" }).click();
  await expect(s).toContainText("Only an owner of the organisation can record this.");
  expect((await itemOf(page, project, "Rock excavation")).status).toBe("open");
  await back(page);

  // Its time is its own EOT claim, raised from the claim and linked back.
  await row.locator('td[data-field="title"]').click();
  await s.getByRole("button", { name: "Raise the EOT claim for its time" }).click();
  await expect(s).toContainText("Its time is EOT-1.");
  await back(page);
  const eot = await itemOf(page, project, "Rock excavation", "eot_claim");
  expect(eot.details.variation_item_id).toBe((await itemOf(page, project, "Rock excavation", "variation_claim")).id);

  // Another like VC-1: its words and who it is from, never its figures.
  await list(page).locator("tr", { has: page.locator("th", { hasText: "VC-1" }) }).click({ button: "right" });
  await page.getByRole("menuitem", { name: "Another like VC-1" }).click();
  await expect.poll(async () => (await (await page.request.get(`/api/projects/${project}/delivery`)).json()).items.filter((i: { kind: string }) => i.kind === "variation_claim").length).toBe(2);
  const view = await (await page.request.get(`/api/projects/${project}/delivery`)).json();
  const copy = view.items.find((i: { kind: string; number: number }) => i.kind === "variation_claim" && i.number === 2);
  expect(copy.title).toBe("Rock excavation");
  expect(copy.details.claimed_cents ?? null).toBeNull();
  expect(copy.details.result ?? null).toBeNull();
  // The type list's guidance is in the empty fields.
  expect(view.types.find((t: { kind: string }) => t.kind === "variation_claim").guidance.description).toContain("What changed");

  // Grouping is the viewer's own: a heading per type with its count.
  await page.getByRole("button", { name: "Register actions" }).click();
  await page.getByRole("menuitemcheckbox", { name: "Group by type" }).or(page.getByRole("menuitem", { name: "Group by type" })).click();
  await expect(list(page).locator("tr.register-group")).toHaveText(["EOT claims · 1", "Variation claims · 2"]);
  await expect(list(page).locator('td[data-field="activity"]').first()).not.toHaveText("—");
  // One item exports as a PDF.
  const pdf = await page.request.get(`/api/projects/${project}/delivery/${copy.id}/export?format=pdf`);
  expect(pdf.status()).toBe(200);
  expect(pdf.headers()["content-type"]).toBe("application/pdf");

  await page.getByLabel("Add as").selectOption("instruction");
  await page.getByLabel("Direction").selectOption("out");
  await page.getByLabel("Issue an instruction").fill("Use the eastern gate");
  await page.getByLabel("Issue an instruction").press("Enter");
  await expect(list(page).locator("tr", { hasText: "Use the eastern gate" }).locator("th")).toHaveText("INS-1");
});
