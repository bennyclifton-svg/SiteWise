import { expect, test, type Locator, type Page } from "@playwright/test";
import { A1, A4, makePdf } from "./pdfFixture";

// Comment mode (docs/plans/2026-12-05-document-comments.md, section 7): drawn
// on the pages SiteWise draws, kept in document_marks.
test.use({ channel: "chromium" });

async function signIn(page: Page, org = "a") {
  const { token } = (await (await page.request.post(`/__e2e/invite?org=${org}`)).json()) as { token: string };
  await page.goto(`/#token=${token}`);
}

async function newProject(page: Page, name: string): Promise<string> {
  await signIn(page);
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

const viewerOf = (page: Page) => page.getByRole("region", { name: "Document viewer" });
const docId = async (page: Page, name: string) => (await page.locator(`tbody.reg-doc[data-filename="${name}"]`).getAttribute("id"))!.slice(4);
const open = async (page: Page, name: string) => {
  await page.locator(`tbody.reg-doc[data-filename="${name}"] td.reg-no`).dblclick();
  await expect(viewerOf(page).locator('.marks-layer[data-page="1"]')).toBeAttached();
};

/** A point on a page, as fractions of its width and height. */
async function at(layer: Locator, fx: number, fy: number) {
  const box = (await layer.boundingBox())!;
  return { x: box.x + box.width * fx, y: box.y + box.height * fy };
}

async function drag(page: Page, from: { x: number; y: number }, to: { x: number; y: number }) {
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.mouse.move((from.x + to.x) / 2, (from.y + to.y) / 2, { steps: 4 });
  await page.mouse.move(to.x, to.y, { steps: 4 });
  await page.mouse.up();
}

const saved = (page: Page, method: string) => page.waitForResponse(r => r.url().includes("/marks") && r.request().method() === method && r.ok());

test("comment by drag, list, keep through a reload, edit, undo, a general comment and the flag", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const project = await newProject(page, "Comments on a sheet");
  await drop(page, [{ name: "sheet.pdf", bytes: makePdf([{ ...A1, text: "A-101 Ground floor plan", grid: 40 }]) }]);
  const doc = await docId(page, "sheet.pdf");
  await open(page, "sheet.pdf");
  const viewer = viewerOf(page);

  // A one-page sheet opens with the whole page in view; Fit returns there.
  const scroller = (await viewer.locator(".document-pdf-scroll").boundingBox())!;
  const sheet = (await viewer.locator('.page[data-page-number="1"]').boundingBox())!;
  expect(sheet.height).toBeLessThanOrEqual(scroller.height);
  await expect(viewer.getByRole("button", { name: "Fit page" })).toBeVisible();

  // Comment mode: the pen set and the column, Comment the chosen tool.
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  await expect(viewer.locator("header").getByRole("button", { name: /^Comment/ })).toHaveAttribute("aria-pressed", "true");
  const tools = viewer.getByRole("toolbar", { name: "Comment tools" });
  await expect(tools.getByRole("button", { name: "Comment" })).toHaveAttribute("aria-pressed", "true");
  const column = viewer.getByRole("complementary", { name: "Comments" });
  await expect(column).toContainText("Drag from a spot on the page to where your words should sit.");
  await expect(viewer.locator(".document-filing")).toHaveCount(0);

  // Press on the spot, drag to where the words go, let go, type, Enter.
  const layer = viewer.locator('.marks-layer[data-page="1"]');
  await drag(page, await at(layer, 0.3, 0.4), await at(layer, 0.45, 0.25));
  const input = viewer.getByRole("textbox", { name: "Comment", exact: true });
  await expect(input).toBeFocused();
  await page.keyboard.type("Check the fall to the outlet");
  await page.screenshot({ path: "test-results/comments-typing.png" });
  const made = saved(page, "POST");
  await page.keyboard.press("Enter");
  await made;
  await expect(column.locator(".comment-row")).toHaveCount(1);
  await expect(column.locator(".comment-row").first()).toContainText("1Check the fall to the outlet");
  const placed = viewer.locator('.mark[data-kind="comment"]');
  await expect(placed).toHaveCount(1);
  await expect(placed.locator("text").last()).toHaveText("Check the fall to the outlet");

  // The shape saved is in page points, with the page's true size and the zoom's width.
  const marks = async () => (await (await page.request.get(`/api/projects/${project}/documents/${doc}/marks`)).json()).marks as { id: string; kind: string; page: number | null; body: string; shape: Record<string, unknown>; report_at?: string; version: number }[];
  const [first] = await marks();
  expect(first).toMatchObject({ kind: "comment", page: 1, body: "Check the fall to the outlet", shape: { page_w: 2384, page_h: 1684, lines: ["Check the fall to the outlet"] } });
  const shape = first.shape as { tip: number[]; at: number[]; width: number; size: number };
  expect(shape.tip[0]).toBeCloseTo(0.3 * 2384, -1);
  expect(shape.tip[1]).toBeCloseTo(0.4 * 1684, -1);
  expect(shape.width).toBeGreaterThan(0.75);
  expect(shape.size).toBeGreaterThanOrEqual(8);

  // Reload: the comment is still there, on the page and in the column.
  await page.reload();
  await expect(page.locator('tbody.reg-doc[data-filename="sheet.pdf"] .reg-comments')).toContainText("1");
  await open(page, "sheet.pdf");
  await expect(viewer.locator('.mark[data-kind="comment"]')).toHaveCount(1);
  await expect(viewer.locator("header").getByRole("button", { name: /^Comment/ })).toContainText("1");
  // Clicking a mark outside comment mode opens comment mode on it.
  await viewer.locator('.mark[data-kind="comment"] text').last().click();
  await expect(column).toBeVisible();
  await expect(column.locator(".comment-row[data-selected]")).toContainText("Check the fall");
  await expect(viewer.locator(".mark-selection")).toHaveCount(1);
  await page.screenshot({ path: "test-results/comments-selected.png" });

  // Edit by double-clicking the words on the page.
  await viewer.locator('.mark[data-kind="comment"] text').last().dblclick();
  const words = viewer.getByRole("textbox", { name: /^Comment 1/ });
  await expect(words).toBeFocused();
  await words.fill("Check the fall to the outlet, 1:100 min.");
  const edited = saved(page, "PATCH");
  await page.keyboard.press("Enter");
  await edited;
  await expect(column.locator(".comment-row").first()).toContainText("1:100 min.");

  // Undo takes the words back; redo brings them again.
  const undone = saved(page, "PATCH");
  await viewer.locator(".document-pdf-scroll").focus();
  await page.keyboard.press("Control+z");
  await undone;
  await expect(column.locator(".comment-row").first()).not.toContainText("1:100");
  const redone = saved(page, "PATCH");
  await page.keyboard.press("Control+Shift+z");
  await redone;
  await expect(column.locator(".comment-row").first()).toContainText("1:100 min.");

  // A general comment from the ghost line: no page, numbered next.
  const ghost = column.getByRole("textbox", { name: "Add a general comment" });
  await ghost.fill("Coordinate the set with the structural drawings.");
  const general = saved(page, "POST");
  await ghost.press("Enter");
  await general;
  await expect(column.locator(".comment-row")).toHaveCount(2);
  await expect(column.locator('.comment-row .comment-no[data-general]')).toHaveText("2");

  // Flag the first for the report.
  const row = column.locator(".comment-row").first();
  await row.hover();
  const flagged = saved(page, "PATCH");
  await row.getByRole("button", { name: "For the report" }).click();
  await flagged;
  await expect(row.getByRole("button", { name: "For the report" })).toHaveAttribute("aria-pressed", "true");
  expect((await marks()).find(m => m.page === 1)?.report_at).toBeTruthy();

  // The words edit in place in the column too: a click goes to the comment, a second edits.
  await column.locator(".comment-row").nth(1).locator(".comment-go").click();
  await row.locator(".comment-go").click();
  await expect(row).toHaveAttribute("data-selected", "true");
  await row.locator(".comment-go").click();
  const inPlace = column.getByRole("textbox", { name: "Comment 1" });
  await expect(inPlace).toBeFocused();
  await inPlace.fill("Check the fall to the outlet.");
  const again = saved(page, "PATCH");
  await inPlace.press("Enter");
  await again;
  await expect(placed.locator("text").last()).toHaveText("Check the fall to the outlet.");

  // Send comments… opens the send for this document.
  await expect(column.getByRole("button", { name: "Send comments…" })).toBeVisible();
  // The row counts what Send carries: the placed comment, not the general one.
  await expect(page.locator('tbody.reg-doc[data-filename="sheet.pdf"] .reg-comments')).toContainText("1");
});

test("the tools by key, every kind drawn, Delete, and Escape in its order", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const project = await newProject(page, "Comment tools");
  await drop(page, [{ name: "plan.pdf", bytes: makePdf([{ ...A1, text: "A-201 Level 1 plan", grid: 40 }]) }]);
  const doc = await docId(page, "plan.pdf");
  await open(page, "plan.pdf");
  const viewer = viewerOf(page);
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  const tools = viewer.getByRole("toolbar", { name: "Comment tools" });
  const layer = viewer.locator('.marks-layer[data-page="1"]');
  await viewer.locator(".document-pdf-scroll").focus();

  for (const [key, name] of [["v", "Select"], ["c", "Comment"], ["b", "Box"], ["k", "Cloud"], ["l", "Line"], ["p", "Pen"]]) {
    await page.keyboard.press(key);
    await expect(tools.getByRole("button", { name, exact: true })).toHaveAttribute("aria-pressed", "true");
  }

  const count = async () => ((await (await page.request.get(`/api/projects/${project}/documents/${doc}/marks`)).json()).marks as unknown[]).length;
  // Pen: freehand.
  let made = saved(page, "POST");
  const p0 = await at(layer, 0.1, 0.7);
  await page.mouse.move(p0.x, p0.y);
  await page.mouse.down();
  for (let i = 1; i <= 20; i++) await page.mouse.move(p0.x + i * 8, p0.y + Math.sin(i / 2) * 20);
  await page.mouse.up();
  await made;
  // Box and cloud: drag.
  await page.keyboard.press("b");
  made = saved(page, "POST");
  await drag(page, await at(layer, 0.55, 0.55), await at(layer, 0.7, 0.75));
  await made;
  await page.keyboard.press("k");
  made = saved(page, "POST");
  await drag(page, await at(layer, 0.2, 0.15), await at(layer, 0.4, 0.3));
  await made;
  // Blue for what comes next.
  await tools.getByRole("button", { name: "Blue" }).click();
  // Line: click point to point, then double-click ends; Escape first cancels one half drawn.
  await page.keyboard.press("l");
  const a = await at(layer, 0.75, 0.2), b = await at(layer, 0.85, 0.3), c = await at(layer, 0.9, 0.15);
  await page.mouse.click(a.x, a.y);
  await page.mouse.move(b.x, b.y);
  await page.keyboard.press("Escape");
  await expect(viewer.locator(".mark-drawing")).toHaveCount(0);
  await expect(tools).toBeVisible();
  await page.mouse.click(a.x, a.y);
  await page.mouse.click(b.x, b.y);
  made = saved(page, "POST");
  await page.mouse.dblclick(c.x, c.y);
  await made;
  // A comment in blue, by drag.
  await page.keyboard.press("c");
  await drag(page, await at(layer, 0.6, 0.45), await at(layer, 0.72, 0.4));
  await page.keyboard.type("Door swing clashes with the riser");
  made = saved(page, "POST");
  await page.keyboard.press("Enter");
  await made;
  // A click without a drag places words alone.
  const alone = await at(layer, 0.08, 0.1);
  await page.mouse.click(alone.x, alone.y);
  await page.keyboard.type("Title block revision missing");
  made = saved(page, "POST");
  await page.keyboard.press("Enter");
  await made;
  // One near the sheet's bottom edge.
  await drag(page, await at(layer, 0.45, 0.88), await at(layer, 0.58, 0.95));
  await page.keyboard.type("Section mark missing at the stair");
  made = saved(page, "POST");
  await page.keyboard.press("Enter");
  await made;
  expect(await count()).toBe(7);
  await expect(viewer.locator(".mark")).toHaveCount(7);
  // Narrow, the page and the column split the height: the whole sheet is
  // in view above the column, and the page control sits at the page area's foot.
  await expect(viewer).toHaveAttribute("data-layout", "over");
  const sheetBox = (await viewer.locator('.page[data-page-number="1"]').boundingBox())!;
  const columnBox = (await viewer.getByRole("complementary", { name: "Comments" }).boundingBox())!;
  const area = (await viewer.locator(".document-pdf").boundingBox())!;
  const pill = (await viewer.getByRole("toolbar", { name: "Page and zoom" }).boundingBox())!;
  expect(sheetBox.y + sheetBox.height).toBeLessThanOrEqual(columnBox.y);
  expect(sheetBox.y).toBeGreaterThanOrEqual(area.y - 1);
  expect(pill.y + pill.height).toBeGreaterThan(area.y + area.height - 30);
  expect(pill.y + pill.height).toBeLessThanOrEqual(columnBox.y);
  expect(pill.y).toBeGreaterThanOrEqual(sheetBox.y + sheetBox.height - 1);
  await expect(viewer.locator('.mark[data-kind="line"] path').last()).toHaveAttribute("stroke", "#1565C0");
  await viewer.scrollIntoViewIfNeeded();
  await page.mouse.move(5, 500);
  await page.screenshot({ path: "test-results/comments-sheet.png" });
  await page.evaluate(() => { document.documentElement.dataset.theme = "dark"; });
  await page.screenshot({ path: "test-results/comments-sheet-dark.png" });
  await page.evaluate(() => { document.documentElement.dataset.theme = "light"; });

  // Clicking a mark in any tool selects it; Delete removes it; Undo puts it back.
  const corner = await at(layer, 0.55, 0.65);
  await page.mouse.click(corner.x, corner.y);
  await expect(viewer.locator(".mark-selection .mark-handle")).toHaveCount(4);
  await page.screenshot({ path: "test-results/comments-handles.png" });
  const removed = saved(page, "DELETE");
  await page.keyboard.press("Delete");
  await removed;
  await expect(viewer.locator(".mark")).toHaveCount(6);
  made = saved(page, "POST");
  await tools.getByRole("button", { name: "Undo" }).click();
  await made;
  await expect(viewer.locator(".mark")).toHaveCount(7);

  // Escape: leave comment mode, then close.
  await viewer.locator(".document-pdf-scroll").focus();
  await page.keyboard.press("Escape");
  await expect(tools).toHaveCount(0);
  await expect(viewer.locator(".mark")).toHaveCount(7);
  // Hide comments takes them off the page outside comment mode.
  await viewer.getByRole("button", { name: "Document actions" }).click();
  await page.getByRole("menuitemcheckbox", { name: "Hide comments" }).click();
  await expect(viewer.locator(".mark")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await viewer.locator(".document-pdf-scroll").focus();
  await page.keyboard.press("Escape");
  await expect(viewer).toHaveCount(0);
});

test("a sent mark is locked, and another organisation's document gives no marks", async ({ page, browser }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const project = await newProject(page, "Sent comments");
  await drop(page, [{ name: "pack.pdf", bytes: makePdf([1, 2, 3].map(n => ({ ...A4, text: `Pack page ${n}` }))) }]);
  const doc = await docId(page, "pack.pdf");
  const shape = { tip: [100, 200], at: [200, 150], lines: ["Sent earlier"], size: 10, width: 1, page_w: 595, page_h: 842 };
  // Sending is Slice 4: the list is answered with a mark already sent.
  const sent = { id: "00000000-0000-4000-8000-000000000001", document_id: doc, page: 1, kind: "comment", shape, body: "Sent earlier", colour: "red", number: 1,
    sent_message_id: "00000000-0000-4000-8000-000000000002", sent_at: "2026-12-05T01:00:00Z", created_by: "x", created_at: "2026-12-04T01:00:00Z", updated_at: "2026-12-05T01:00:00Z", version: 2 };
  await page.route(`**/api/projects/${project}/documents/${doc}/marks`, r => r.request().method() === "GET" ? r.fulfill({ json: { marks: [sent] } }) : r.continue());
  const writes: string[] = [];
  page.on("request", r => { if (r.url().includes("/marks/") && r.method() !== "GET") writes.push(r.method()); });
  await open(page, "pack.pdf");
  const viewer = viewerOf(page);
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  const column = viewer.getByRole("complementary", { name: "Comments" });
  // Each send is folded to its line; opened, its comments are locked.
  await column.getByRole("button", { name: "Sent 5 Dec 2026 · 1 comment" }).click();
  await expect(column.locator(".comment-row")).toContainText("p. 1");
  await expect(column.getByRole("button", { name: "Delete comment" })).toHaveCount(0);
  await expect(column.getByRole("button", { name: "Send comments…" })).toHaveCount(0);
  const mark = viewer.locator('.mark[data-kind="comment"]');
  const before = (await mark.boundingBox())!;
  await page.mouse.move(before.x + before.width / 2, before.y + before.height / 2);
  await page.mouse.down();
  await page.mouse.move(before.x + before.width / 2 + 80, before.y + before.height / 2 + 60, { steps: 6 });
  await page.mouse.up();
  const after = (await mark.boundingBox())!;
  expect(Math.abs(after.x - before.x)).toBeLessThan(1);
  await expect(viewer.locator(".mark-selection .mark-handle")).toHaveCount(0);
  await page.keyboard.press("Delete");
  await page.mouse.dblclick(before.x + before.width / 2, before.y + before.height / 2);
  await expect(viewer.getByRole("textbox", { name: /^Comment/ })).toHaveCount(0);
  expect(writes).toEqual([]);
  await page.setViewportSize({ width: 390, height: 844 });
  await viewer.scrollIntoViewIfNeeded();
  await page.screenshot({ path: "test-results/comments-narrow.png" });

  // Another organisation cannot read this document's marks.
  const other = await browser.newContext();
  const theirs = await other.newPage();
  await signIn(theirs, "b");
  await expect(theirs.getByLabel("New project")).toBeVisible();
  const res = await theirs.request.get(`/api/projects/${project}/documents/${doc}/marks`);
  expect(res.status()).toBe(404);
  await other.close();
});

test("beside the page on a pack of pages, with a flagged and a general comment, light and dark", async ({ page }) => {
  // Drawing and typing on the page break nothing under the real CSP.
  const csp: string[] = [];
  page.on("console", m => { if (/Content Security Policy|Refused to/i.test(m.text())) csp.push(m.text()); });
  await page.addInitScript(() => document.addEventListener("securitypolicyviolation", e => console.error(`Refused: ${e.violatedDirective} ${e.blockedURI}`)));
  await page.setViewportSize({ width: 1600, height: 1000 });
  await newProject(page, "Comments on a pack");
  await drop(page, [{ name: "pack.pdf", bytes: makePdf([1, 2, 3].map(n => ({ ...A4, text: `Report page ${n}` }))) }]);
  await open(page, "pack.pdf");
  await page.getByRole("button", { name: "Hide documents" }).click();
  const viewer = viewerOf(page);
  await expect(viewer).toHaveAttribute("data-layout", "beside");
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  const column = viewer.getByRole("complementary", { name: "Comments" });
  const layer = viewer.locator('.marks-layer[data-page="1"]');
  await drag(page, await at(layer, 0.25, 0.12), await at(layer, 0.45, 0.2));
  await page.keyboard.type("Add the fire rating to the wall type legend, and confirm the FRL of the riser shaft");
  const typing = (await viewer.locator(".mark-draft").boundingBox())!;
  await page.screenshot({ path: "test-results/comments-typing-zoom.png", clip: { x: typing.x - 20, y: typing.y - 20, width: typing.width + 40, height: typing.height + 40 } });
  let made = saved(page, "POST");
  await page.keyboard.press("Enter");
  await made;
  await page.keyboard.press("k");
  made = saved(page, "POST");
  await drag(page, await at(layer, 0.1, 0.3), await at(layer, 0.6, 0.45));
  await made;
  // Page two: its comment says p. 2.
  await viewer.getByRole("toolbar", { name: "Page and zoom" }).getByRole("button", { name: "Next page" }).click();
  const second = viewer.locator('.marks-layer[data-page="2"]');
  await page.keyboard.press("c");
  await drag(page, await at(second, 0.5, 0.3), await at(second, 0.3, 0.2));
  await page.keyboard.type("Typo in the heading");
  made = saved(page, "POST");
  await page.keyboard.press("Enter");
  await made;
  const ghost = column.getByRole("textbox", { name: "Add a general comment" });
  await ghost.fill("Issue the full set at the next revision.");
  made = saved(page, "POST");
  await ghost.press("Enter");
  await made;
  const row = column.locator(".comment-row").first();
  await row.hover();
  made = saved(page, "PATCH");
  await row.getByRole("button", { name: "For the report" }).click();
  await made;
  await expect(column.locator(".comment-row").nth(1)).toContainText("p. 2");
  await expect(column.locator(".comment-row").first()).toContainText("p. 1");
  await page.mouse.move(5, 500);
  await page.screenshot({ path: "test-results/comments-beside-light.png" });
  await page.evaluate(() => { document.documentElement.dataset.theme = "dark"; });
  await page.screenshot({ path: "test-results/comments-beside-dark.png" });
  // The column's line goes to its mark on the page.
  await column.locator(".comment-row").first().locator(".comment-go").click();
  await expect(viewer.locator(".mark-selection")).toHaveCount(1);
  const drawn = (await viewer.locator('.mark[data-kind="comment"]').first().boundingBox())!;
  await page.screenshot({ path: "test-results/comments-zoom.png", clip: { x: drawn.x - 20, y: drawn.y - 20, width: drawn.width + 40, height: drawn.height + 40 } });
  expect(csp).toEqual([]);
});
