import { expect, test, type Locator, type Page } from "@playwright/test";
import { A1, A4, makePdf } from "./pdfFixture";

// Full Chromium includes the native PDF viewer the fallback frame uses.
test.use({ channel: "chromium" });

async function newProject(page: Page, name: string): Promise<string> {
  const { token } = (await (await page.request.post("/__e2e/invite?org=a")).json()) as { token: string };
  await page.goto(`/#token=${token}`);
  await page.getByLabel("New project").fill(name);
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await expect(page.getByRole("heading", { name, exact: true })).toBeVisible();
  return new URL(page.url()).pathname.split("/").pop()!;
}

async function drop(page: Page, files: { name: string; bytes: Buffer }[]) {
  const dataTransfer = await page.evaluateHandle(list => {
    const dt = new DataTransfer();
    for (const { name, b64 } of list) dt.items.add(new File([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], name, { type: "application/pdf" }));
    return dt;
  }, files.map(f => ({ name: f.name, b64: f.bytes.toString("base64") })));
  await page.dispatchEvent("main", "dragenter", { dataTransfer });
  await page.dispatchEvent("main", "drop", { dataTransfer });
  for (const f of files) await expect(page.locator(`tbody.reg-doc[data-filename="${f.name}"]`)).toHaveAttribute("id", /^doc-/);
}

/** Every CSP report the page or its console raises, kept for the end. */
async function watchCSP(page: Page): Promise<string[]> {
  const seen: string[] = [];
  page.on("console", m => { if (/Content Security Policy|Refused to/i.test(m.text())) seen.push(m.text()); });
  page.on("pageerror", e => { if (/Content Security Policy|Refused to/i.test(e.message)) seen.push(e.message); });
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", e => console.error(`Refused to load: ${e.violatedDirective} ${e.blockedURI}`));
  });
  return seen;
}

const viewerOf = (page: Page) => page.getByRole("region", { name: "Document viewer" });
const drawnPage = (viewer: Locator, n = 1) => viewer.locator(`.document-pdf .page[data-page-number="${n}"] canvas`).first();
const marks = (page: Page) => page.evaluate(() => performance.getEntriesByName("sitewise:pdf-drawn").length);

test("SiteWise draws the pages under the real CSP, with its own page and zoom control", async ({ page }) => {
  const csp = await watchCSP(page);
  await page.setViewportSize({ width: 1600, height: 1000 });
  await newProject(page, "Viewer draws pages");
  const pack = makePdf([1, 2, 3].map(n => ({ ...A4, text: `Report page ${n}` })));
  const sheet = makePdf([{ ...A1, text: "A-101 Ground floor plan", grid: 40 }]);
  await drop(page, [{ name: "report.pdf", bytes: pack }, { name: "sheet.pdf", bytes: sheet }]);

  // The SPA itself is served with the CSP the viewer must live under.
  const spa = await page.request.get("/");
  expect(spa.headers()["content-security-policy"]).toContain("default-src 'self'");
  expect(spa.headers()["content-security-policy"]).not.toContain("wasm-unsafe-eval");

  const fonts: string[] = [];
  page.context().on("response", r => { if (r.url().includes("/assets/pdfjs-")) fonts.push(`${r.status()} ${new URL(r.url()).pathname}`); });
  await page.locator('tbody.reg-doc[data-filename="report.pdf"] td.reg-no').dblclick();
  const viewer = viewerOf(page);
  await expect(drawnPage(viewer)).toBeVisible();
  await expect(viewer.locator("iframe")).toHaveCount(0);
  // The text layer is there, so words on the page can be selected and copied.
  await expect(viewer.locator('.page[data-page-number="1"] .textLayer')).toContainText("Report page 1");

  // Page and zoom: "1 / 3", step a page, zoom in and out, fit again.
  const pill = viewer.getByRole("toolbar", { name: "Page and zoom" });
  await expect(pill).toContainText("1 / 3");
  await expect(pill.getByRole("button", { name: "Previous page" })).toBeDisabled();
  await pill.getByRole("button", { name: "Next page" }).click();
  await expect(pill).toContainText("2 / 3");
  const fitted = await pill.locator(".document-pdf-scale").innerText();
  const before = await marks(page);
  await pill.getByRole("button", { name: "Zoom in" }).click();
  await expect(pill.locator(".document-pdf-scale")).not.toHaveText(fitted);
  await expect.poll(() => marks(page)).toBeGreaterThan(before);
  await page.keyboard.press("-");
  await page.keyboard.press("-");
  await pill.getByRole("button", { name: "Fit to width" }).click();
  await expect(pill.locator(".document-pdf-scale")).toHaveText(fitted);
  await page.screenshot({ path: "test-results/viewer-report.png" });
  // Print: the browser prints the PDF from a hidden same-origin frame, made on demand.
  await viewer.getByRole("button", { name: "Document actions" }).click();
  await page.getByRole("menuitem", { name: "Print" }).click();
  await expect(viewer.locator("iframe.document-print-frame")).toHaveAttribute("src", /\/file\?view=1$/);

  // A large landscape sheet: one page, so the control shows only the zoom.
  // The layer over the page knows the sheet's size in points.
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await expect(viewer).toHaveCount(0);
  await page.locator('tbody.reg-doc[data-filename="sheet.pdf"] td.reg-no').dblclick();
  await expect(drawnPage(viewer)).toBeVisible();
  await expect(pill.getByRole("button", { name: "Next page" })).toHaveCount(0);
  await expect(pill.getByRole("button", { name: "Zoom in" })).toBeVisible();
  const layer = viewer.locator('.document-pdf-layer[data-page="1"]');
  await expect(layer).toHaveAttribute("data-width", "2384");
  await expect(layer).toHaveAttribute("data-height", "1684");
  await page.screenshot({ path: "test-results/viewer-sheet.png" });
  // Ctrl+wheel zooms about the pointer.
  const scale = await pill.locator(".document-pdf-scale").innerText();
  const box = (await viewer.locator(".document-pdf-scroll").boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.keyboard.down("Control");
  await page.mouse.wheel(0, -200);
  await page.keyboard.up("Control");
  await expect(pill.locator(".document-pdf-scale")).not.toHaveText(scale);
  // Escape works with the page itself focused, which the browser's frame prevented.
  await viewer.locator(".document-pdf-scroll").focus();
  await page.keyboard.press("Escape");
  await expect(viewer).toHaveCount(0);

  // A narrow window: the page still fits, the control still sits on it.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator('tbody.reg-doc[data-filename="report.pdf"] td.reg-no').dblclick();
  await expect(drawnPage(viewer)).toBeVisible();
  const narrow = (await viewer.boundingBox())!;
  expect(narrow.x + narrow.width).toBeLessThanOrEqual(391);
  const sheetBox = (await viewer.locator('.page[data-page-number="1"]').boundingBox())!;
  expect(sheetBox.x + sheetBox.width).toBeLessThanOrEqual(narrow.x + narrow.width + 1);
  await viewer.scrollIntoViewIfNeeded();
  await page.screenshot({ path: "test-results/viewer-narrow.png" });

  // A font the PDF names without embedding (ZapfDingbats) is read from our own origin.
  expect(fonts.some(f => /^200 \/assets\/pdfjs-[\d.]+\/standard_fonts\/FoxitDingbats\.pfb$/.test(f))).toBe(true);
  expect(fonts.filter(f => !f.startsWith("200 "))).toEqual([]);
  expect(csp).toEqual([]);
});

test("a file PDF.js cannot open shows in the browser's own frame instead", async ({ page }) => {
  const csp = await watchCSP(page);
  await page.setViewportSize({ width: 1600, height: 1000 });
  await newProject(page, "Viewer falls back");
  await drop(page, [{ name: "odd.pdf", bytes: makePdf([{ ...A4, text: "Odd" }]) }]);
  const row = page.locator('tbody.reg-doc[data-filename="odd.pdf"]');
  const file = `/api/documents/${(await row.getAttribute("id"))!.slice(4)}/file`;
  // The viewer's own read gets bytes PDF.js cannot parse; the frame's read is untouched.
  await page.route(url => url.pathname === file && url.search === "", route => route.fulfill({ status: 200, contentType: "application/pdf", body: "not a pdf at all" }));
  await row.locator("td.reg-no").dblclick();
  const viewer = viewerOf(page);
  await expect(viewer.locator("iframe")).toHaveAttribute("src", `${file}?view=1#toolbar=0&navpanes=0&view=FitH`);
  await expect(viewer.locator(".document-pdf")).toHaveCount(0);
  // Silent: no message about it, and the frame is the browser's own viewer.
  await expect(viewer.getByRole("alert")).toHaveCount(0);
  await expect.poll(() => page.frames().some(frame => frame.url().startsWith("chrome-extension://"))).toBe(true);
  expect(csp).toEqual([]);
});

test("the arrows and Alt+Up and Alt+Down step through the documents panel in its order", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  await newProject(page, "Viewer steps");
  await drop(page, ["one.pdf", "two.pdf", "three.pdf"].map(name => ({ name, bytes: makePdf([{ ...A4, text: name }]) })));
  const order = await page.locator("tbody.reg-doc").evaluateAll(rows => rows.map(r => r.getAttribute("data-filename")));
  expect(order).toHaveLength(3);
  const viewer = viewerOf(page);
  await page.locator(`tbody.reg-doc[data-filename="${order[0]}"] td.reg-no`).dblclick();
  await expect(viewer).toHaveAttribute("data-filename", order[0]!);
  await expect(viewer.getByRole("button", { name: "Previous document" })).toHaveCount(0);
  await viewer.getByRole("button", { name: "Next document" }).click();
  await expect(viewer).toHaveAttribute("data-filename", order[1]!);
  await expect(page.locator(`tbody.reg-doc[data-filename="${order[1]}"]`)).toHaveAttribute("data-open", "true");
  await expect(drawnPage(viewer)).toBeVisible();
  await page.keyboard.press("Alt+ArrowDown");
  await expect(viewer).toHaveAttribute("data-filename", order[2]!);
  await expect(viewer.getByRole("button", { name: "Next document" })).toHaveCount(0);
  await page.keyboard.press("Alt+ArrowUp");
  await expect(viewer).toHaveAttribute("data-filename", order[1]!);
  await viewer.getByRole("button", { name: "Previous document" }).click();
  await expect(viewer).toHaveAttribute("data-filename", order[0]!);
});

test("a suggestion's page link moves the drawn pages there", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  await newProject(page, "Viewer shows a page");
  await drop(page, [{ name: "pack.pdf", bytes: makePdf([1, 2, 3].map(n => ({ ...A4, text: `Pack page ${n}` }))) }]);
  const row = page.locator('tbody.reg-doc[data-filename="pack.pdf"]');
  const id = (await row.getAttribute("id"))!.slice(4);
  await expect.poll(async () => (await (await page.request.get(`/api/documents/${id}`)).json()).status).toBe("filed");
  await page.route(`**/api/documents/${id}/visual-review`, r => r.fulfill({ json: { status: "ready", result: { pages: 3, suggestions: { revision: { value: "C", page: 3 } }, images: [] } } }));
  await row.locator("td.reg-no").dblclick();
  const viewer = viewerOf(page);
  await expect(drawnPage(viewer)).toBeVisible();
  const pill = viewer.getByRole("toolbar", { name: "Page and zoom" });
  await expect(pill).toContainText("1 / 3");
  await page.getByRole("button", { name: "Hide documents" }).click();
  await expect(viewer).toHaveAttribute("data-layout", "beside");
  await viewer.getByRole("region", { name: "Image-assisted filing review" }).getByRole("button", { name: "Page 3" }).click();
  await expect(pill).toContainText("3 / 3");
});
