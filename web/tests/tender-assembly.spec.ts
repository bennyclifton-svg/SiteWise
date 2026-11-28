import { resolve } from "node:path";
import { expect, test, type Locator, type Page } from "@playwright/test";

// Tender assembly, slice 2 (docs/plans/2026-11-29-tender-assembly.md, 4.4
// and 4.5): a project with a name and little else is tendered from the
// Tenders tab without building an RFT. Every firm and address is invented.
//
// UPDATE_EVIDENCE=1 saves the screenshots for
// docs/evidence/2026-11-29-tender-assembly.md; a plain run saves nothing.

const origin = { Origin: "http://127.0.0.1:4173" };
const evidence = process.env.UPDATE_EVIDENCE === "1";
const evidenceDir = resolve(import.meta.dirname, "../../docs/evidence/2026-11-29-tender-assembly");
// The sheet scrolls inside the app, so a tall window shows the whole page.
async function shot(page: Page, name: string, focus?: Locator) {
  if (!evidence) return;
  const size = page.viewportSize()!;
  await page.setViewportSize({ width: size.width, height: 2400 });
  if (focus) await focus.scrollIntoViewIfNeeded({ timeout: 5_000 });
  await page.screenshot({ path: `${evidenceDir}/${name}.png`, fullPage: true });
  await page.setViewportSize(size);
}

async function newProject(page: Page, name: string): Promise<string> {
  const { token } = await (await page.request.post("/__e2e/invite?org=g")).json();
  await page.goto(`/#token=${token}`);
  await page.request.post("/__e2e/age-accounts");
  await page.getByLabel("New project").fill(name);
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await page.waitForURL(/\/projects\/[0-9a-f-]{36}$/);
  return new URL(page.url()).pathname.split("/").pop()!;
}

/** A real drop of one file on the target, as a PM drags it from the desktop. */
async function dropFile(page: Page, target: Locator, name: string, text: string) {
  const dataTransfer = await page.evaluateHandle(({ name, text }) => {
    const dt = new DataTransfer();
    dt.items.add(new File([text], name, { type: "text/markdown" }));
    return dt;
  }, { name, text });
  await target.dispatchEvent("dragenter", { dataTransfer });
  await target.dispatchEvent("dragover", { dataTransfer });
  await target.dispatchEvent("drop", { dataTransfer });
}

/** Nothing in the element is cut off: it is no wider inside than it shows. */
const fits = (l: Locator) => l.evaluate(el => el.scrollWidth <= el.clientWidth + 1 || `${el.scrollWidth} > ${el.clientWidth}`);
/** No cell in the table cuts its words short with an ellipsis. */
const noCutCells = (l: Locator) => l.evaluate(el => Array.from(el.querySelectorAll("th, td")).every(c => c.scrollWidth <= c.clientWidth + 1));
/** The head's action sits on the title's row, at its right. */
async function onTitleRow(sheet: Locator, action: Locator) {
  const title = (await sheet.locator(".panel-head-title").boundingBox())!;
  const button = (await action.boundingBox())!;
  expect(button.y).toBeLessThan(title.y + title.height);
  expect(button.y + button.height).toBeGreaterThan(title.y);
  expect(button.x).toBeGreaterThan(title.x + title.width);
}

const filed = async (page: Page, project: string) =>
  (await (await page.request.get(`/api/projects/${project}/documents`)).json()).documents.every((d: { status: string }) => d.status === "filed");

test("a thin project tendered from the Tenders tab: own document, a document from Documents, one firm, Release", async ({ page }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1600, height: 1000 });
  const project = await newProject(page, "Assembly test");
  // One drawing already in Documents, to add from the repository.
  expect((await page.request.post(`/__e2e/file-document?project=${project}&title=${encodeURIComponent("Site plan rev C")}&kind=drawing`, { data: "Site plan, sheet A-101 rev C." })).ok()).toBeTruthy();
  await page.reload();

  // The Tenders tab, empty: what a tender is, and New tender.
  await page.getByRole("group", { name: "Project views" }).getByRole("button", { name: "Procurement", exact: true }).click();
  await page.getByRole("tab", { name: "Tenders" }).click();
  await expect(page.getByText(/^A tender sends one package's documents to the firms you name/)).toBeVisible();
  await page.locator(".panel-head").getByRole("button", { name: "New tender", exact: true }).click();
  let dialog = page.getByRole("dialog");
  await dialog.getByLabel("Package").selectOption("title");
  await dialog.getByLabel("Title").fill("Landscaping");
  const created = page.waitForResponse(r => r.url().endsWith(`/projects/${project}/tenders`) && r.request().method() === "POST");
  await dialog.getByRole("button", { name: "Create tender" }).click();
  expect((await created).status()).toBe(201);

  // The Tender page, assembling.
  const sheet = page.getByRole("region", { name: "Landscaping tender" });
  await expect(sheet.getByRole("heading", { level: 1 })).toContainText("Landscaping");
  await expect(sheet.locator(".register-status")).toHaveText("Draft");
  await expect(sheet.getByRole("list", { name: "Blocks release" })).toContainText("Choose the tender document.");

  // Project: the Profile's own fields, written where the Profile writes them.
  const renamed = page.waitForResponse(r => r.url().endsWith(`/api/projects/${project}`) && r.request().method() === "PATCH");
  await sheet.getByLabel("Project name").fill("14 Example Street, Petersham");
  await sheet.getByLabel("Project name").press("Enter");
  expect((await renamed).ok()).toBeTruthy();
  const addressed = page.waitForResponse(r => r.url().includes("/api/sites/") && r.request().method() === "PATCH");
  await sheet.getByLabel("Site address").fill("14 Example Street, Petersham NSW 2049");
  await sheet.getByLabel("Site address").press("Enter");
  expect((await addressed).ok()).toBeTruthy();
  const client = page.waitForResponse(r => r.url().includes("/profile/proj.client") && r.request().method() === "PUT");
  await sheet.getByLabel("Client").fill("Example Holdings Pty Ltd");
  await sheet.getByLabel("Client").press("Enter");
  expect((await client).ok()).toBeTruthy();
  await expect(page.getByRole("heading", { name: "14 Example Street, Petersham" }).first()).toBeVisible();

  // Documents: the own tender document by drop, filed as a drop on Documents is.
  const listed = page.waitForResponse(r => r.url().endsWith("/tender") && r.request().method() === "PATCH");
  await dropFile(page, sheet.locator(".tender-drop"), "Landscaping tender document.md", "# Landscaping tender document\nDocument number: LT-001\nRevision: A\n");
  expect((await listed).ok()).toBeTruthy();
  const docs = sheet.getByRole("table", { name: "Tender documents" });
  await expect(docs.locator("tbody tr")).toHaveCount(1);
  await expect.poll(() => filed(page, project), { timeout: 20_000 }).toBe(true);

  // It becomes the tender document.
  await sheet.getByLabel("Tender document", { exact: true }).selectOption("document");
  const own = sheet.getByLabel("Your document");
  await expect(own.locator("option")).toHaveCount(2);
  const chosen = page.waitForResponse(r => r.url().endsWith("/tender") && r.request().method() === "PATCH");
  await own.selectOption({ index: 1 });
  expect((await chosen).ok()).toBeTruthy();
  await expect(sheet.locator(".register-status")).toHaveText("Ready");
  await expect(docs.getByText("Tender document", { exact: true })).toBeVisible();

  // One more from Documents: selected in the repository, then added.
  await page.locator("tbody.reg-doc", { hasText: "Site plan rev C" }).locator(".reg-title").click();
  await expect(page.locator("tbody.reg-doc[data-selected]")).toHaveCount(1);
  await sheet.getByRole("button", { name: /^Add selected from Documents/ }).click();
  await expect(docs.locator("tbody tr")).toHaveCount(2);
  await expect(docs).toContainText("Site plan rev C");
  // Undo is the change log's: the PATCH's change put back, then added again.
  const undone = page.waitForResponse(r => /\/changes\/[0-9a-f-]{36}\/undo$/.test(r.url()) && r.request().method() === "POST");
  await sheet.getByRole("button", { name: "Undo", exact: true }).click();
  expect((await undone).ok()).toBeTruthy();
  await expect(docs.locator("tbody tr")).toHaveCount(1);
  await sheet.getByRole("button", { name: /^Add selected from Documents/ }).click();
  await expect(docs.locator("tbody tr")).toHaveCount(2);

  // The closing, on the page.
  await sheet.getByLabel("Closing date").fill("2099-12-11");
  await sheet.getByLabel("Closing date").press("Enter");
  await expect(sheet.getByText(/^Closes 11 Dec 2099\./)).toBeVisible();
  await expect(sheet.getByLabel("Closing time")).toHaveValue("17:00");

  // A firm, with its email.
  await expect(sheet.getByRole("list", { name: "Blocks release" })).toContainText("Invite at least one firm.");
  await sheet.getByRole("button", { name: "+ Add firm" }).click();
  const invited = page.waitForResponse(r => r.url().includes("/invitations") && r.request().method() === "POST");
  await sheet.getByLabel("Firm to invite").fill("Greenway Landscapes");
  await sheet.getByLabel("Firm to invite").press("Enter");
  expect((await invited).ok()).toBeTruthy();
  const email = sheet.getByLabel("Email for Greenway Landscapes");
  await email.fill("tenders@greenway.test");
  await email.press("Enter");
  await expect(sheet.getByText("Ready to release to 1 firm.")).toBeVisible();
  // The head: Release and the three dots on the title's row, Release first.
  await onTitleRow(sheet, sheet.getByRole("button", { name: "Release", exact: true }));
  await onTitleRow(sheet, sheet.getByRole("button", { name: "Landscaping tender actions" }));
  expect(await fits(sheet.locator(".tender-scroll").first())).toBe(true);
  await shot(page, "02-assembling");

  // Release: the dialog reads the page's closing; it no longer sets one.
  await sheet.getByRole("button", { name: "Release", exact: true }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Greenway Landscapes: tenders@greenway.test");
  await expect(dialog).toContainText("Friday 11 December 2099 at 5:00 pm AEDT");
  await expect(dialog.getByLabel("Closing date")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Release to 1 firm" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(sheet.locator(".register-status")).toHaveText("Out to tender");

  // The summary strip and the frozen list.
  const strip = sheet.getByLabel("Tender summary");
  await expect(strip).toContainText("Out to tender");
  await expect(strip).toContainText("11 Dec 2099");
  await expect(strip).toContainText("late accepted");
  await expect(strip).toContainText("0 of 1 · sealed until closing");
  const issued = sheet.getByRole("table", { name: "Issued documents" });
  await expect(issued.locator("tbody tr")).toHaveCount(2);
  await expect(issued.getByText("Tender document", { exact: true })).toBeVisible();
  await expect(sheet.getByLabel("Project name")).toHaveCount(0);
  await onTitleRow(sheet, sheet.getByRole("button", { name: "Add addendum", exact: true }));
  // Decline is whole after Release: the firms' table fits its band.
  expect(await fits(sheet.locator(".tender-scroll").first())).toBe(true);
  await expect(sheet.getByRole("button", { name: "Decline…" })).toBeInViewport({ ratio: 1 });
  await shot(page, "03-released", strip);

  // The Tenders tab lists it.
  await sheet.getByRole("button", { name: "Procurement", exact: true }).click();
  const row = page.getByRole("table", { name: "Tenders" }).getByRole("row", { name: /Landscaping/ });
  await expect(row).toContainText("Out to tender");
  await expect(row).toContainText("11 Dec 2099");
  await expect(row).toContainText("0 of 1 held");
  // At the normal panel width every column reads whole: no ellipsis, no scroll.
  const tenders = page.getByRole("table", { name: "Tenders" });
  expect(await fits(page.locator("#procurement-panel-tenders"))).toBe(true);
  expect(await noCutCells(tenders)).toBe(true);
  await expect(row).toContainText("11 Dec 2099, 5 pm");
  await shot(page, "01-tenders-tab");
});

test("the RFP's transmittal is read-only and changes on the tender; Finalise replaces Issue", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const project = await newProject(page, "Assembly RFP");
  expect((await page.request.post(`/api/projects/${project}/packages`, { headers: origin, data: { kind: "services", title: "Architect", discipline_id: "consultant.architect" } })).ok()).toBeTruthy();
  await page.reload();
  await page.getByRole("group", { name: "Project views" }).getByRole("button", { name: "Procurement", exact: true }).click();
  await page.getByRole("tab", { name: "Consultants" }).click();
  await page.getByRole("button", { name: "Create RFP for Architect", exact: true }).click();
  const transmittal = page.getByRole("region", { name: "Transmittal", exact: true });
  await expect(transmittal.getByRole("button", { name: "Change on the tender" })).toBeVisible();
  await expect(transmittal.getByRole("button", { name: /Update Transmittal|Select transmittal documents/ })).toHaveCount(0);
  const finalise = page.getByRole("region", { name: "Finalise", exact: true });
  await expect(finalise.getByRole("button", { name: "Finalise revision" })).toBeVisible();
  await expect(finalise).toContainText("Finalising freezes this revision's wording and PDF. Send it from the tender page.");
  await expect(page.getByLabel("Proposals close", { exact: true })).toHaveCount(0);
  await shot(page, "04-rfp-transmittal", transmittal);

  // The setting route says where it went.
  const reports = await (await page.request.get(`/api/projects/${project}/reports`)).json();
  const report = reports.find((r: { kind: string }) => r.kind === "rfp");
  const view = await (await page.request.get(`/api/reports/${report.id}`)).json();
  const moved = await page.request.put(`/api/reports/${report.id}/settings/transmittal`, { headers: origin, data: { value: [], version: view.draft.version } });
  expect(moved.status()).toBe(409);
  expect((await moved.json()).error).toBe("moved_to_tender");

  await transmittal.getByRole("button", { name: "Change on the tender" }).click();
  const sheet = page.getByRole("region", { name: "Architect tender" });
  await expect(sheet.getByRole("heading", { level: 1 })).toContainText("Architect");
  await expect(sheet.getByLabel("Tender document", { exact: true })).toHaveValue("report");
  await expect(sheet.getByRole("list", { name: "Blocks release" })).toContainText("Finalise RFP — Architect first.");
});

test("the Tender page at 390 px, in dark, and by keyboard alone", async ({ page }) => {
  test.setTimeout(90_000);
  const project = await newProject(page, "Assembly narrow");
  const made = await page.request.post(`/api/projects/${project}/tenders`, { headers: origin, data: { title: "Landscaping", kind: "works" } });
  expect(made.status()).toBe(201);
  const pkg = (await made.json()).package.id as string;
  expect((await page.request.post(`/api/projects/${project}/procurement/packages/${pkg}/invitations`, { headers: origin, data: { name: "Greenway Landscapes" } })).ok()).toBeTruthy();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await page.evaluate(() => { document.documentElement.dataset.theme = "dark"; document.documentElement.style.colorScheme = "dark"; });
  await page.getByRole("button", { name: "Project navigation", exact: true }).click();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  await page.getByRole("tab", { name: "Tenders" }).click();
  await page.getByRole("button", { name: "Open the tender for Landscaping" }).click();
  const sheet = page.getByRole("region", { name: "Landscaping tender" });
  await expect(sheet.getByRole("list", { name: "Blocks release" })).toContainText("Choose the tender document.");

  // Nothing pushes the page sideways; the head's actions are on screen.
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await expect(sheet.getByRole("button", { name: "Release", exact: true })).toBeInViewport({ ratio: 1 });
  await expect(sheet.getByRole("button", { name: "Landscaping tender actions" })).toBeInViewport({ ratio: 1 });
  for (const band of await sheet.locator(".register-band, .tender-drop").all()) {
    const box = (await band.boundingBox())!;
    expect(box.x + box.width).toBeLessThanOrEqual(391);
  }
  await shot(page, "05-narrow-dark");

  // Tab from the breadcrumb reaches every control on the page, each with a visible focus.
  await sheet.getByRole("button", { name: "Procurement", exact: true }).focus();
  const reached: string[] = [];
  const unmarked: string[] = [];
  for (let i = 0; i < 60; i++) {
    await page.keyboard.press("Tab");
    const at = await page.evaluate(() => {
      const el = document.activeElement as HTMLElement | null;
      if (!el || !el.closest(".tender-sheet")) return null;
      const st = getComputedStyle(el);
      return { name: el.getAttribute("aria-label") || el.textContent?.trim() || el.tagName, marked: (st.outlineStyle !== "none" && parseFloat(st.outlineWidth) > 0) || st.boxShadow !== "none" };
    });
    if (!at) break;
    reached.push(at.name);
    if (!at.marked) unmarked.push(at.name);
  }
  for (const name of ["Landscaping tender actions", "Project name", "Site address", "Client", "Tender document", "Questions close", "Closing date",
    "Select in Documents", "choose files", "Email for Greenway Landscapes", "Decline…", "+ Add firm"]) {
    expect(reached.some(r => r === name || r.startsWith(name)), `${name} in ${reached.join(" | ")}`).toBe(true);
  }
  expect(unmarked, "controls with no visible focus").toEqual([]);
});
