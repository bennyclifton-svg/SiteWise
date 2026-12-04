import { expect, test } from "@playwright/test";

/** Where a report cell, its first line of words and its field sit, open or closed. Runs in the page. */
function cellGeometry(el: Element) {
  const td = el.closest("td")!;
  const round = (r: DOMRect) => [r.x, r.y, r.width, r.height].map(n => Math.round(n * 10) / 10);
  // Closed, the words are the button's; open, they are the hidden copy the field lies over.
  const text = document.createTreeWalker(td, NodeFilter.SHOW_TEXT).nextNode();
  const range = document.createRange();
  if (text) range.selectNodeContents(text);
  const line = text ? range.getClientRects()[0] : undefined;
  const a = el.getBoundingClientRect(), b = td.getBoundingClientRect(), s = getComputedStyle(el);
  const type = (x: Element) => { const c = getComputedStyle(x); return [c.font, c.letterSpacing, c.wordSpacing, c.padding, c.whiteSpace, c.textAlign].join(" | "); };
  const copy = td.querySelector(".rt-mirror");
  return {
    cell: round(b),
    words: line ? round(line) : null,
    /** The widest gap between the field's edge and the cell's. */
    gap: Math.max(Math.abs(a.x - b.x), Math.abs(a.y - b.y), Math.abs(b.right - a.right), Math.abs(b.bottom - a.bottom)),
    box: { radius: s.borderRadius, border: s.borderTopWidth, outline: s.outlineStyle },
    line: s.boxShadow,
    scrolls: el.scrollHeight - el.clientHeight,
    type: type(el),
    copy: copy ? type(copy) : null,
  };
}

// The project report in the owner's format: Report on the
// left nav, the owner's sections in order, every table editable row by row,
// the earlier sections as review lists that are never issued; Update, issue
// and download, and the PM's words carried into the next report.
test("project report: owner's sections, type over a cell, add and hide rows, issue and carry", async ({ page }, testInfo) => {
  page.on("pageerror", error => { throw error; });
  await page.setViewportSize({ width: 1600, height: 1000 });
  const { token } = await (await page.request.post("/__e2e/invite?org=a")).json();
  await page.goto(`/#token=${token}`);
  await page.getByLabel("New project").fill("Project report check");
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await page.waitForURL(/\/projects\/[0-9a-f-]{36}$/);
  const project = new URL(page.url()).pathname.split("/").pop();

  // Opening Report twice makes one report.
  const report = page.getByRole("group", { name: "Project views" }).getByRole("button", { name: "Report", exact: true });
  await report.dblclick();
  await expect(page.getByRole("heading", { name: "Project report No. 1", exact: true })).toBeVisible();
  const reports = await (await page.request.get(`/api/projects/${project}/reports`)).json();
  expect(reports.filter((r: { kind: string }) => r.kind === "monthly")).toHaveLength(1);
  // A draft made before the owner's format refreshes into it on Update.
  await page.getByRole("button", { name: "Update", exact: true }).click();
  for (const section of ["01 Site and project context", "02 Executive summary", "03 Statutory approvals", "04 Programme review", "05 Cost planning",
    "06 Design management", "07 Site activity", "08 Variation and change control", "09 Insurances, security and bonds", "Attachment A Payment schedules"]) {
    await expect(page.getByRole("heading", { name: section, exact: true })).toBeVisible();
  }
  // The earlier sections are review lists, kept out of the issued report.
  await expect(page.getByText(/At a glance \(\d+\)/)).toBeVisible();
  await expect(page.getByLabel("Period to")).not.toHaveValue("");

  // Type over a cell: the words are the PM's, marked as theirs.
  const site = page.getByRole("table", { name: "Site activity" });
  await site.getByRole("button", { name: "Edit Summary, Safety and induction" }).click();
  await site.getByLabel("Summary, Safety and induction").fill("Inductions held for all new starters.");
  await site.getByLabel("Summary, Safety and induction").press("Enter");
  await expect(site.getByText("Inductions held for all new starters.")).toBeVisible();
  await expect(site.locator(".rt-dot")).toHaveCount(1);

  // An open cell is edited as the Profile's first card is: a square 1px line
  // at the cell's own edge, a field with no box of its own, and no row,
  // column or word moving when it opens.
  const summary = site.getByRole("button", { name: "Edit Summary, Safety and induction" });
  const field = site.getByLabel("Summary, Safety and induction", { exact: true });
  const long = "Inductions held for all new starters. Toolbox talks ran each Monday and covered working at heights, the crane lift plan and the revised site access from the northern gate.";
  await summary.click();
  await field.fill(long);
  await field.press("Enter");
  await expect(site.getByText("northern gate")).toBeVisible();
  const closed = await summary.evaluate(cellGeometry);
  await summary.click();
  const open = await field.evaluate(cellGeometry);
  expect(open.cell, "the row and its columns stay where they were").toEqual(closed.cell);
  expect(open.words, "the first line of words stays where it was").toEqual(closed.words);
  expect(open.gap, "the field is the whole cell").toBeLessThanOrEqual(1);
  expect(open.box).toEqual({ radius: "0px", border: "0px", outline: "none" });
  expect(open.line).toMatch(/ 0px 0px 0px 1px inset$/);
  expect(open.scrolls, "the field is as tall as its words").toBe(0);
  expect(open.type, "the field sets its words as the cell does").toEqual(open.copy);
  // More words: the row grows and the field is still the whole cell.
  await field.fill(`${long}\n\nThe hoist was commissioned on the last Friday of the period.`);
  const grown = await field.evaluate(cellGeometry);
  expect(grown.cell[3]).toBeGreaterThan(open.cell[3]);
  expect(grown.gap).toBeLessThanOrEqual(1);
  expect(grown.scrolls).toBe(0);
  await field.press("Escape");
  await expect(summary).toBeVisible();
  expect((await summary.evaluate(cellGeometry)).cell).toEqual(closed.cell);
  // The add-row field is its whole cell too.
  const add = site.getByLabel("New row in Site activity");
  await add.focus();
  const adding = await add.evaluate(cellGeometry);
  expect(adding.gap).toBeLessThanOrEqual(1);
  expect(adding.box).toEqual({ radius: "0px", border: "0px", outline: "none" });
  expect(adding.line).toMatch(/ 0px 0px 0px 1px inset$/);
  await add.blur();

  // Add a row of the PM's own, and hide a standard one.
  const approvals = page.getByRole("table", { name: "Authority approvals" });
  await approvals.getByLabel("New row in Authority approvals").fill("Sydney Water");
  await approvals.getByLabel("New row in Authority approvals").press("Enter");
  await expect(approvals.getByRole("button", { name: "Edit Authority, Sydney Water" })).toBeVisible();
  await approvals.getByRole("button", { name: "Row Energy distributor actions" }).click();
  await page.getByRole("menuitem", { name: "Hide row" }).click();
  await expect(page.getByText("1 row hidden")).toBeVisible();
  await expect(approvals.getByRole("button", { name: "Edit Authority, Energy distributor" })).toHaveCount(0);
  // An image dropped on a cell: saved by its bytes, shown under the words.
  const context = page.getByRole("table", { name: "Site and project context" });
  const cell = context.getByRole("button", { name: "Edit Detail, Development description" });
  await cell.evaluate(async el => {
    const canvas = document.createElement("canvas");
    canvas.width = 80; canvas.height = 40;
    const ctx = canvas.getContext("2d")!;
    ctx.fillStyle = "#1f4ea8"; ctx.fillRect(0, 0, 80, 40);
    const blob: Blob = await new Promise(r => canvas.toBlob(b => r(b!), "image/png"));
    const dt = new DataTransfer();
    dt.items.add(new File([blob], "site-sketch.png", { type: "image/png" }));
    el.closest("td")!.dispatchEvent(new DragEvent("drop", { dataTransfer: dt, bubbles: true, cancelable: true }));
  });
  await expect(context.getByRole("img", { name: "site-sketch" })).toBeVisible();
  await site.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("report-tables.png") });

  // Issue: the owner's format, as a PDF.
  await page.getByRole("button", { name: "Issue report", exact: true }).click();
  await expect(page.getByLabel("Include internal budget amounts in this external report")).toHaveCount(0);
  await page.getByLabel("Reporting date", { exact: true }).fill("2026-11-28");
  const stale = page.getByLabel("Issue the saved state despite changed or incomplete sources");
  if (await stale.count()) {
    await stale.check();
    await page.getByLabel("Reason for using saved state").fill("No profile yet on this test project.");
  }
  await page.getByRole("button", { name: "Freeze and issue PDF", exact: true }).click();
  const link = page.getByRole("link", { name: /Download issue 1/ });
  await expect(link).toBeVisible();
  const download = await page.request.get((await link.getAttribute("href"))!);
  expect(download.headers()["content-type"]).toContain("application/pdf");
  expect((await download.body()).subarray(0, 5).toString()).toBe("%PDF-");

  // The next draft is report 2 and carries the PM's words and rows.
  await page.getByRole("button", { name: "Update", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Project report No. 2", exact: true })).toBeVisible();
  await expect(site.getByText("Inductions held for all new starters.")).toBeVisible();
  await expect(approvals.getByRole("button", { name: "Edit Authority, Sydney Water" })).toBeVisible();
  await expect(page.getByText("1 row hidden")).toBeVisible();
  await page.getByRole("button", { name: "Show them again" }).click();
  await expect(approvals.getByRole("button", { name: "Edit Authority, Energy distributor" })).toBeVisible();
  await expect(link).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();

  // Report is a view of its own: no Back, and the nav marks it.
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toHaveCount(0);
  await expect(report).toHaveAttribute("aria-current", "page");
});
