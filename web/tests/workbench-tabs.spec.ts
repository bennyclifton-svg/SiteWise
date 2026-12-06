import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { A1, A4, makePdf } from "./pdfFixture";

// The workbench's tab row and shell (docs/plans/2026-12-06-workbench-tabs.md):
// a document stays open in its tab while the PM goes to another section and
// back; both side panels hide and show from the header and the keys and stay
// as left after a reload; Cost Plan's switcher and the section tab's sub-view;
// a register item and a payment schedule open as tabs; the cross and Alt+W
// close them. A tab or section switch paints within 100 ms p90.

test.use({ channel: "chromium" });

async function newProject(page: Page, name: string): Promise<string> {
  const { token } = (await (await page.request.post("/__e2e/invite?org=a")).json()) as { token: string };
  await page.goto(`/#token=${token}`);
  await page.getByLabel("New project").fill(name);
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await page.waitForURL(/\/projects\/[0-9a-f-]{36}$/);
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

const row = (page: Page) => page.getByRole("tablist", { name: "Open work" });
const sectionTab = (page: Page) => row(page).getByRole("tab").first();
const workTabs = (page: Page) => row(page).locator(".work-tab-slot");
const nav = (page: Page, name: string) => page.getByRole("group", { name: "Project views" }).getByRole("button", { name, exact: true }).click();
const viewer = (page: Page) => page.getByRole("region", { name: "Document viewer" });

/** Times every click from the press to the frame after it is painted. */
async function watchPaints(page: Page) {
  await page.evaluate(() => {
    const w = window as unknown as { __paints: number[] };
    w.__paints = [];
    window.addEventListener("click", () => {
      const t0 = performance.now();
      requestAnimationFrame(() => setTimeout(() => w.__paints.push(performance.now() - t0), 0));
    }, true);
  });
}
const takePaints = (page: Page) => page.evaluate(() => { const w = window as unknown as { __paints: number[] }; const out = w.__paints; w.__paints = []; return out; });

function quantiles(ms: number[]) {
  const s = [...ms].sort((a, b) => a - b);
  const at = (q: number) => s[Math.min(s.length - 1, Math.ceil(q * s.length) - 1)];
  return { n: s.length, p50: Math.round(at(0.5) * 10) / 10, p90: Math.round(at(0.9) * 10) / 10 };
}

async function report(testInfo: TestInfo, what: string, ms: number[]) {
  const q = quantiles(ms);
  testInfo.annotations.push({ type: "timing", description: `${what}: n=${q.n} p50=${q.p50} ms p90=${q.p90} ms` });
  console.log(`[timing] ${what}: n=${q.n} p50=${q.p50} ms p90=${q.p90} ms`);
  return q;
}

test("open work stays in its tab across sections; panels, switcher, sheets and closing", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const project = await newProject(page, "Workbench tabs");
  // A live contract with an invoice on it, for the payment schedule below.
  await page.request.post(`/__e2e/contract?project=${project}`);
  const seeded = await page.request.post(`/__e2e/contract-invoice?project=${project}&number=INV-88&total=1100000&gst=100000`);
  expect(seeded.status(), await seeded.text()).toBe(200);
  await drop(page, [
    { name: "A-101.pdf", bytes: makePdf([{ ...A1, text: "A-101 Ground floor plan", grid: 40 }]) },
    { name: "report.pdf", bytes: makePdf([{ ...A4, text: "Report page 1" }]) },
  ]);

  // Open A-101: a work tab after the section tab, and the viewer in front.
  await page.locator('tbody.reg-doc[data-filename="A-101.pdf"] td.reg-no').dblclick();
  await expect(viewer(page)).toBeVisible();
  await expect(workTabs(page)).toHaveCount(1);
  const docTab = workTabs(page).first().getByRole("tab");
  await expect(docTab).toHaveAttribute("aria-selected", "true");
  await expect(sectionTab(page)).toHaveAccessibleName("Project Profile");

  // Program, then back: A-101 is still open in its tab.
  await nav(page, "Program");
  await expect(viewer(page)).toHaveCount(0);
  await expect(sectionTab(page)).toHaveAccessibleName("Program");
  await expect(sectionTab(page)).toHaveAttribute("aria-selected", "true");
  await expect(workTabs(page)).toHaveCount(1);
  await docTab.click();
  await expect(viewer(page)).toBeVisible();
  // The viewer's next document changes the document in this tab, not a new one.
  const before = await docTab.textContent();
  await viewer(page).locator('.document-step[data-step="next"], .document-step[data-step="previous"]').first().click();
  await expect(workTabs(page)).toHaveCount(1);
  await expect(docTab).not.toHaveText(before ?? "");

  // Cost Plan: the sub-views are one switcher; the section tab carries the one open.
  await nav(page, "Costs");
  const switcher = page.getByRole("tablist", { name: "Cost plan views" });
  await expect(switcher.getByRole("tab")).toHaveText(["Cost Plan", "Claims / Invoices", "Variations"]);
  await expect(page.locator(".panel-head-title", { hasText: "Cost Plan" })).toHaveCount(0);
  await switcher.getByRole("tab", { name: "Claims / Invoices" }).click();
  await expect(sectionTab(page)).toContainText("Cost Plan");
  await expect(sectionTab(page).locator(".work-tab-sub")).toHaveText("· Claims / Invoices");
  // Back from the document, the section lands where the PM left it.
  await docTab.click();
  await sectionTab(page).click();
  await expect(switcher.getByRole("tab", { name: "Claims / Invoices" })).toHaveAttribute("aria-selected", "true");

  // A payment schedule opens as a tab.
  const chip = page.getByRole("region", { name: "Invoices", exact: true }).locator("tbody tr", { hasText: "INV-88" }).locator(".inv-sched-chip");
  await expect(chip).toBeVisible({ timeout: 15_000 });
  await chip.click();
  const schedule = page.getByRole("region", { name: /Payment schedule/ });
  await expect(schedule.getByLabel("Substructure: completed to date, dollars")).toHaveValue("10,000.00");
  await expect(workTabs(page)).toHaveCount(2);
  await expect(workTabs(page).nth(1)).toContainText("payment schedule");
  await expect(workTabs(page).nth(1).getByRole("tab")).toHaveAttribute("aria-selected", "true");

  // A register item opens as a tab.
  await nav(page, "Correspondence");
  await page.getByLabel("Raise an RFI").fill("Slab set-down at the entry");
  await page.getByLabel("Raise an RFI").press("Enter");
  const rfiRow = page.locator(".register-list tr", { hasText: "Slab set-down at the entry" });
  await expect(rfiRow).toBeVisible();
  await rfiRow.locator("th").click();
  await expect(page.locator(".register-sheet")).toBeVisible();
  await expect(workTabs(page)).toHaveCount(3);
  await expect(workTabs(page).nth(2)).toContainText("RFI-001");
  await expect(sectionTab(page)).toHaveAccessibleName("Correspondence");
  await expect(sectionTab(page).locator(".work-tab-sub")).toHaveText("· Register");

  // Kept per project: after a reload the same tabs are open and the RFI shows.
  await page.reload();
  await expect(workTabs(page)).toHaveCount(3);
  await expect(page.locator(".register-sheet")).toBeVisible();
  await expect(workTabs(page).nth(2).getByRole("tab")).toHaveAttribute("aria-selected", "true");

  // Timings: a tab switch and a section switch, from the click to the next paint.
  await watchPaints(page);
  for (let i = 0; i < 12; i++) {
    await sectionTab(page).click();
    await workTabs(page).nth(2).getByRole("tab").click();
  }
  const tabSwitch = await report(testInfo, "tab switch (section tab and RFI sheet)", await takePaints(page));
  for (let i = 0; i < 12; i++) {
    await nav(page, "Program");
    await nav(page, "Correspondence");
  }
  const sectionSwitch = await report(testInfo, "section switch (Program and Correspondence)", await takePaints(page));
  for (let i = 0; i < 6; i++) {
    await docTab.click();
    await expect(viewer(page)).toBeVisible();
    await sectionTab(page).click();
  }
  await report(testInfo, "document tab switch (viewer mounts)", await takePaints(page));
  expect(tabSwitch.p90).toBeLessThan(100);
  expect(sectionSwitch.p90).toBeLessThan(100);

  // Close: the cross on the schedule, then Alt+W on the RFI; each shows the tab to its left.
  await workTabs(page).nth(2).getByRole("tab").click();
  const scheduleTab = workTabs(page).nth(1);
  await scheduleTab.hover();
  await scheduleTab.getByRole("button", { name: /^Close/ }).click();
  await expect(workTabs(page)).toHaveCount(2);
  await expect(workTabs(page).nth(1).getByRole("tab")).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Alt+w");
  await expect(workTabs(page)).toHaveCount(1);
  await expect(viewer(page)).toBeVisible();
  await page.keyboard.press("Alt+w");
  await expect(workTabs(page)).toHaveCount(0);
  await expect(sectionTab(page)).toHaveAttribute("aria-selected", "true");
});

test("both panels hide from the header and the keys and stay hidden after a reload", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await newProject(page, "Workbench panels");
  const shell = page.locator(".cockpit-shell");
  const documents = page.locator("#project-documents");
  const middle = page.locator(".project-main-panel");
  await expect(shell).toHaveAttribute("data-nav", "full");
  await expect(documents).toBeVisible();

  // The header's buttons: documents off; the nav to icons, then hidden.
  await page.getByRole("button", { name: "Hide documents" }).click();
  await expect(documents).toBeHidden();
  await page.getByRole("button", { name: "Show navigation as icons" }).click();
  await expect(shell).toHaveAttribute("data-nav", "icons");
  await expect(page.locator(".leftnav .nav-item[aria-current='page']")).toBeVisible();
  await expect(page.locator(".leftnav .switcher")).toBeHidden();
  await page.getByRole("button", { name: "Hide navigation", exact: true }).click();
  await expect(shell).toHaveAttribute("data-nav", "hidden");
  await expect(page.locator(".leftnav")).toBeHidden();
  // With both hidden the middle takes the width.
  const width = (await middle.boundingBox())!.width;
  expect(width).toBeGreaterThan(1440 - 60);

  await page.reload();
  await expect(shell).toHaveAttribute("data-nav", "hidden");
  await expect(documents).toBeHidden();

  // The keys, not while typing: Ctrl+B cycles the nav back to full, Ctrl+Alt+B the documents.
  await page.keyboard.press("Control+b");
  await expect(shell).toHaveAttribute("data-nav", "full");
  await page.keyboard.press("Control+Alt+b");
  await expect(documents).toBeVisible();
  const chat = page.getByRole("textbox").first();
  if (await chat.count()) {
    await chat.focus();
    await chat.press("Control+b");
    await expect(shell).toHaveAttribute("data-nav", "full");
    await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  }
  await page.keyboard.press("Control+b");
  await expect(shell).toHaveAttribute("data-nav", "icons");
  await page.reload();
  await expect(shell).toHaveAttribute("data-nav", "icons");
  await expect(documents).toBeVisible();
});
