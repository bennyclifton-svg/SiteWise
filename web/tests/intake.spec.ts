import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test, type Browser, type Locator, type Page } from "@playwright/test";
import { closeDocument, showFiling, toggleFiling } from "./filing";

// Full Chromium includes the native PDF viewer; headless-shell does not.
test.use({ channel: "chromium" });

const fixtures = resolve(import.meta.dirname, "../../testdata/identity");
const fixture = (name: string) => readFileSync(resolve(fixtures, name));

async function signIn(browser: Browser, org: "a" | "b"): Promise<Page> {
  const context = await browser.newContext();
  const page = await context.newPage();
  const res = await page.request.post(`/__e2e/invite?org=${org}`);
  expect(res.ok()).toBeTruthy();
  const { token } = (await res.json()) as { token: string };
  await page.goto(`/#token=${token}`);
  await expect(page.getByRole("heading", { name: "Projects" })).toBeVisible();
  // The token is consumed and removed from the address bar.
  expect(page.url()).not.toContain("token");
  return page;
}

// One register entry; filing details now live in the centre workspace.
function block(page: Page, filename: string): Locator {
  return page.locator(`tbody.reg-doc[data-filename="${filename}"]`);
}

async function open(b: Locator) {
  if ((await b.getAttribute("data-open")) !== "true") await b.locator("td.reg-no").dblclick();
  await expect(b).toHaveAttribute("data-open", "true");
  await showFiling(b.page());
}

function cell(b: Locator, field: string): Locator {
  return b.page().locator(`.document-workspace .cell[data-field="${field}"]`);
}

async function dropFile(page: Page, name: string, bytes: Buffer, type: string) {
  const dataTransfer = await page.evaluateHandle(
    ({ name, b64, type }) => {
      const dt = new DataTransfer();
      const raw = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
      dt.items.add(new File([raw], name, { type }));
      return dt;
    },
    { name, b64: bytes.toString("base64"), type },
  );
  await page.dispatchEvent("main", "dragenter", { dataTransfer });
  await expect(page.locator(".project-side-panel .register")).toHaveAttribute("data-over", "true");
  await page.dispatchEvent("main", "drop", { dataTransfer });
}

test("file each format, correct a field, reconnect, and keep other orgs out", async ({ browser }) => {
  const page = await signIn(browser, "a");

  await page.getByLabel("New project").fill("14 Hale Street, Petersham");
  await page.getByRole("button", { name: "Create project" }).click();
  await expect(page.getByRole("heading", { name: "14 Hale Street, Petersham" })).toBeVisible();
  const projectUrl = page.url();
  const projectId = projectUrl.split("/projects/")[1];
  await expect(page.locator(".reg-live")).toHaveText("Live");

  // A real drag and drop.
  await dropFile(page, "identity-page.pdf", fixture("identity-page.pdf"), "application/pdf");
  const pdf = block(page, "identity-page.pdf");
  await open(pdf);
  await expect(page.locator(".document-workspace .tb-state")).toHaveText(/Filed in \d+\.\d\d s/);

  // The keyboard path: the "Drop files here, or browse" row opens the picker.
  const chooser = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: "Drop files here, or browse" }).focus();
  await page.keyboard.press("Enter");
  await (
    await chooser
  ).setFiles([
    { name: "docx-table.docx", mimeType: "application/octet-stream", buffer: fixture("docx-table.docx") },
    { name: "merged-cells.xlsx", mimeType: "application/octet-stream", buffer: fixture("merged-cells.xlsx") },
    { name: "fire-strategy.md", mimeType: "text/markdown", buffer: Buffer.from("# Fire strategy\nDocument number: FS-101\nRevision: A\n") },
    { name: "site-notes.markdown", mimeType: "text/plain", buffer: Buffer.from("# Site inspection\nDocument number: SI-102\nRevision: B\n") },
    { name: "blank.md", mimeType: "text/markdown", buffer: Buffer.from(" \n\t") },
    { name: "scanned-empty.pdf", mimeType: "application/pdf", buffer: fixture("scanned-empty.pdf") },
    { name: "slow-padded-document.docx", mimeType: "application/octet-stream", buffer: fixture("padded-document.docx") },
  ]);

  for (const name of ["docx-table.docx", "merged-cells.xlsx", "fire-strategy.md", "site-notes.markdown"]) {
    await open(block(page, name));
    await expect(page.locator(".document-workspace .tb-state")).toHaveText(/Filed/);
    await expect(cell(block(page, name), "number")).toBeVisible();
  }

  const blank = block(page, "blank.md");
  await open(blank);
  await expect(page.locator(".document-workspace .tb-state")).toHaveText("Stored · not filed");
  await expect(page.locator(".document-workspace")).toContainText("This file contains no readable text");
  await expect(blank.getByRole("button", { name: "Retry OCR" })).toHaveCount(0);

  // Stored but not filed says so in words, not only colour.
  const scan = block(page, "scanned-empty.pdf");
  await expect(scan.locator(".reg-title")).toContainText("Needs title review");
  await expect(scan.locator(".reg-title")).toContainText("scanned-empty.pdf");
  await expect(scan.locator("tr.reg-line")).toContainText("Not filed · no readable text");
  await open(scan);
  await expect(page.locator(".document-workspace .tb-state")).toHaveText("Stored · not filed");
  await expect(page.locator(".document-workspace")).toContainText("no selectable text and has not been read with OCR");

  // Jev missed its deadline: the unanswered boxes read "Not checked" and
  // carry no value, so they cannot pass for a judgement.
  const slow = block(page, "slow-padded-document.docx");
  await open(slow);
  await expect(page.locator(".document-workspace .tb-state")).toHaveText(/Filed/, { timeout: 15_000 });
  const grey = page.locator('.document-workspace .cell[data-state="unchecked"]');
  await expect(grey.first()).toContainText("Not checked");
  await expect(grey.first().locator(".cell-value")).toHaveText("—");

  // Every filed box states its band in text.
  await open(pdf);
  const whys = await page.locator(".document-workspace .cell-why").allInnerTexts();
  expect(whys.length).toBe(8);
  for (const why of whys) {
    expect(why).toMatch(/From document|Confirmed · Jev|Check · Jev|Not set|Not checked|Set by you|No earlier filing/);
  }

  // Correct the title in place; focus returns to the box.
  const title = page.locator('.document-workspace button.cell[data-field="title"]');
  await title.click();
  const input = page.locator(".document-workspace").getByLabel("Title");
  await expect(input).toBeFocused();
  await input.fill("Ground Floor Plan");
  await input.press("Enter");
  await expect(title).toContainText("Ground Floor Plan");
  await expect(title).toContainText("Set by you");
  await expect(title).toHaveAttribute("data-state", "user");
  await expect(title).toBeFocused();
  // One line per document: the row shows the corrected title too.
  await expect(pdf.locator("tr.reg-line td.reg-title")).toContainText("Ground Floor Plan");

  // Reload: the correction is durable.
  await page.reload();
  await open(block(page, "identity-page.pdf"));
  await expect(cell(block(page, "identity-page.pdf"), "title")).toContainText("Ground Floor Plan");
  await expect(page.locator(".reg-live")).toHaveText("Live");

  // Drop the stream, correct from elsewhere, reconnect: the event replays
  // from the cursor without a reload.
  const docId = (await block(page, "identity-page.pdf").getAttribute("id"))!.replace("doc-", "");
  await page.context().setOffline(true);
  expect((await page.request.post("/__e2e/drop-streams")).ok()).toBeTruthy();
  await expect(page.locator(".reg-live")).not.toHaveText("Live");
  const put = await page.request.put(`/api/documents/${docId}/fields/revision`, {
    data: { value: "C" },
    headers: { Origin: new URL(projectUrl).origin },
  });
  expect(put.ok()).toBeTruthy();
  await page.context().setOffline(false);
  await expect(page.locator(".reg-live")).toHaveText("Live", { timeout: 20_000 });
  const rev = cell(block(page, "identity-page.pdf"), "revision");
  await expect(rev).toContainText("C", { timeout: 20_000 });
  await expect(rev).toContainText("Set by you");

  // Re-dropping stored bytes returns the existing filing.
  await dropFile(page, "identity-page.pdf", fixture("identity-page.pdf"), "application/pdf");
  // The upload row folds into the existing filing rather than adding one.
  await expect(block(page, "identity-page.pdf")).toHaveCount(1);
  await expect(page.locator(".document-workspace .tb-state")).toHaveText("Already filed in this project");

  // Another org cannot open the project or its documents.
  const other = await signIn(browser, "b");
  await expect(other.getByText("No projects yet.")).toBeVisible();
  await other.goto(projectUrl);
  await expect(other.getByRole("banner").getByText("This project isn't available.")).toBeVisible();
  const list = await other.request.get(`/api/projects/${projectId}/documents`);
  expect(list.status()).toBe(404);
  const doc = await other.request.get(`/api/documents/${docId}`);
  expect(doc.status()).toBe(404);
  const steal = await other.request.put(`/api/documents/${docId}/fields/title`, {
    data: { value: "stolen" },
    headers: { Origin: new URL(projectUrl).origin },
  });
  expect(steal.status()).toBe(404);
});

test("document columns keep their width when details open and the repository resizes", async ({ browser }) => {
  const page = await signIn(browser, "a");
  await page.setViewportSize({ width: 1600, height: 1000 });
  await page.getByLabel("New project").fill("Register column stability");
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Register column stability", exact: true })).toBeVisible();
  await dropFile(page, "layout.md", Buffer.from("# Elevations\nDocument number: A-101\nRevision: A\n"), "text/markdown");
  const row = block(page, "layout.md");
  await expect(row.locator(".reg-line")).toBeVisible();
  const dimensions = () => row.locator(".reg-line > td").evaluateAll(cells => cells.map(cell => ({
    x: cell.getBoundingClientRect().x - cell.closest("table")!.getBoundingClientRect().x,
    width: cell.getBoundingClientRect().width,
  })));
  // Exercise both responsive breakpoints and the full register, including
  // resizing while details are already open.
  for (const width of [480, 380, 900]) {
    await page.locator(".project-side-panel").evaluate((panel, width) => {
      (panel as HTMLElement).style.width = `${width}px`;
      (panel as HTMLElement).style.maxWidth = "none";
    }, width);
    if (await row.getAttribute("data-open") === "true") {
      await closeDocument(page);
    }
    const closed = await dimensions();
    await open(row);
    await expect(page.locator(".reg-detail")).toHaveCount(0);
    await expect(page.locator(".project-main-panel .document-workspace")).toBeVisible();
    expect(await dimensions()).toEqual(closed);

  }
  await page.context().close();
});




test("centre viewer opens full PDFs and Markdown, with separate filing details and safe access", async ({ browser }) => {
  const page = await signIn(browser, "a");
  await page.setViewportSize({ width: 1600, height: 1000 });
  await page.getByLabel("New project").fill("Document workspace");
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Document workspace", exact: true })).toBeVisible();
  const projectId = new URL(page.url()).pathname.split("/").pop();
  await dropFile(page, "identity-page.pdf", fixture("identity-page.pdf"), "application/pdf");
  const row = block(page, "identity-page.pdf");
  await expect(row).toHaveAttribute("id", /^doc-/);
  const docId = (await row.getAttribute("id"))!.slice(4);
  const file = `/api/documents/${docId}/file`;
  const response = await page.request.get(`${file}?view=1`);
  expect(response.status()).toBe(200);
  expect(response.headers()["content-disposition"]).toContain("inline");
  expect(response.headers()["content-security-policy"]).toContain("frame-ancestors 'self'");
  expect(await response.body()).toEqual(fixture("identity-page.pdf"));
  expect((await page.request.get(file)).headers()["content-disposition"]).toContain("attachment");
  const other = await signIn(browser, "b");
  expect((await other.request.get(`${file}?view=1`)).status()).toBe(404);
  expect((await page.request.get('/api/documents/not-a-uuid/file?view=1')).status()).toBe(404);
  expect((await page.request.get('/api/documents/00000000-0000-4000-8000-000000000000/file?view=1')).status()).toBe(404);
  await other.context().close();

  await row.locator(".reg-line").click({ modifiers: ["Control"] });
  await expect(row).toHaveAttribute("data-selected", "true");
  await expect(page.getByRole("region", { name: "Document viewer" })).toHaveCount(0);
  await row.locator("td.reg-no").dblclick();
  const viewer = page.getByRole("region", { name: "Document viewer" });
  // SiteWise draws the page itself; the browser's frame is only the fallback.
  await expect(viewer.locator(".document-pdf .page canvas").first()).toBeVisible();
  await expect(viewer.locator("iframe")).toHaveCount(0);
  await expect(viewer.getByRole("button", { name: "Close", exact: true })).toHaveAttribute("title", "Close (Esc)");
  await expect(viewer.getByRole("button", { name: /^Back to / })).toHaveCount(0);
  // Beside the register the pane is too narrow for both, so filing waits to be asked for.
  await expect(viewer.getByRole("region", { name: "Image-assisted filing review" })).toHaveCount(0);
  await expect(page.locator(".profile-col")).toBeHidden();
  await expect(row).toHaveAttribute("data-selected", "true");
  await page.screenshot({ path: "test-results/document-workspace-desktop.png", fullPage: true });
  // Filing is in the three dots, not on the header's row; a count to check
  // shows on its item, and as a dot on the three dots.
  await expect(viewer.locator("header").getByRole("button", { name: /^Filing/ })).toHaveCount(0);
  const dots = viewer.getByRole("button", { name: /^Document actions/ });
  await dots.click();
  const filingItem = page.getByRole("menuitemcheckbox", { name: /^Filing/ });
  await expect(filingItem).toHaveAttribute("aria-checked", "false");
  const warned = (await dots.getAttribute("aria-label"))!.includes("to check");
  await expect(viewer.locator(".more-menu-dot")).toHaveCount(warned ? 1 : 0);
  if (warned) await expect(filingItem).toContainText("to check");
  await page.screenshot({ path: "test-results/document-filing-menu.png" });
  await page.keyboard.press("Escape");
  await expect(filingItem).toHaveCount(0);
  // Filing takes the page's place and gives it back without drawing the PDF again.
  await viewer.locator(".document-pdf").evaluate(el => { (el as HTMLElement).dataset.kept = "yes"; });
  await showFiling(page);
  await expect(viewer.locator('.cell[data-field="title"]')).toBeVisible();
  await toggleFiling(page);
  await expect(viewer.locator(".document-filing")).toHaveCount(0);
  await expect(viewer.locator(".document-pdf")).toHaveAttribute("data-kept", "yes");
  // With the register put away there is room for both, side by side, and only the page scrolls.
  await page.getByRole("button", { name: "Hide documents" }).click();
  await expect(viewer).toHaveAttribute("data-layout", "beside");
  await expect(viewer.locator(".document-filing")).toBeVisible();
  // Filing's own cross closes it, without going back to the three dots.
  await viewer.getByRole("button", { name: "Close filing" }).click();
  await expect(viewer.locator(".document-filing")).toHaveCount(0);
  await toggleFiling(page);
  await expect(viewer.locator(".document-filing")).toBeVisible();
  await expect(viewer.locator(".document-pdf .page canvas").first()).toBeVisible();
  await expect(viewer.locator(".document-pdf")).toHaveAttribute("data-kept", "yes");
  expect(await page.locator(".cockpit-scroll").evaluate(panel => panel.scrollHeight - panel.clientHeight)).toBe(0);
  await page.getByRole("button", { name: "Show documents" }).click();
  // Escape closes, as the cross does, and leaves the selection alone.
  await row.locator(".reg-line").focus();
  await page.keyboard.press("Escape");
  await expect(viewer).toHaveCount(0);
  await expect(row).toHaveAttribute("data-selected", "true");
  await expect(row.locator(".reg-line")).toBeFocused();
  await row.locator("td.reg-no").dblclick();
  await page.setViewportSize({ width: 390, height: 844 });
  const bounds = await viewer.boundingBox();
  expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(391);
  await viewer.scrollIntoViewIfNeeded();
  await page.screenshot({ path: "test-results/document-workspace-mobile.png", fullPage: true });
  await page.setViewportSize({ width: 1600, height: 1000 });
  await closeDocument(page);
  await expect(page.locator(".profile-col")).toBeVisible();
  await expect(row.locator(".reg-line")).toBeFocused();

  await dropFile(page, "notes.md", Buffer.from('# Site notes\n<script>alert("untrusted")</script>\n'), "text/markdown");
  const notes = block(page, "notes.md");
  await expect(notes).toHaveAttribute("id", /^doc-/);
  await notes.locator("td.reg-no").dblclick();
  await expect(viewer.locator(".document-text")).toContainText('<script>alert("untrusted")</script>');
  await expect(viewer.locator("script")).toHaveCount(0);
  await expect(viewer.locator("iframe")).toHaveCount(0);
  await closeDocument(page);
  await page.route('**/api/documents/*/file', route => route.fulfill({ status: 404, body: 'File unavailable' }));
  await notes.locator("td.reg-no").dblclick();
  await expect(viewer.getByRole("alert")).toContainText("Could not load this document");
  await page.unroute('**/api/documents/*/file');

  // Existing document-list budget, measured on this local recorded-Jev server.
  const timings = await page.evaluate(async project => {
    const times: number[] = [];
    for (let i = 0; i < 20; i++) {
      const start = performance.now();
      const response = await fetch(`/api/projects/${project}/documents`);
      if (!response.ok) throw new Error('Document list failed');
      await response.json();
      times.push(performance.now() - start);
    }
    return times.sort((a,b) => a-b);
  }, projectId);
  console.log(`project_document_list p50=${timings[9].toFixed(1)}ms p90=${timings[17].toFixed(1)}ms (budget 50/150ms)`);
  expect(timings[9]).toBeLessThanOrEqual(50);
  expect(timings[17]).toBeLessThanOrEqual(150);
  await page.context().close();
});
