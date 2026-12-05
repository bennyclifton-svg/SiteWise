import { readFileSync } from "node:fs";
import { basename } from "node:path";
import { expect, test, type Page } from "@playwright/test";

// The viewer's two speed rows (docs/plans/2026-12-05-document-comments.md,
// section 4): click to first page drawn, and one zoom step drawn sharp, on a
// large A1 CAD sheet. A real drawing is a client file and is never committed,
// so this runs only when SITEWISE_VIEWER_SHEET names one on this machine:
//   SITEWISE_VIEWER_SHEET=path/to/sheet.pdf npx playwright test viewer-speed
const sheet = process.env.SITEWISE_VIEWER_SHEET;
test.skip(!sheet, "SITEWISE_VIEWER_SHEET is not set");
test.use({ channel: "chromium" });
test.setTimeout(240_000);

const RUNS = 12;

function quantile(values: number[], q: number): number {
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.min(sorted.length - 1, Math.ceil(q * sorted.length) - 1)];
}

/** Double-clicks the row and waits for the first page drawn sharp; milliseconds from the click. */
async function open(page: Page, name: string): Promise<number> {
  return page.evaluate(async file => {
    const cell = document.querySelector(`tbody.reg-doc[data-filename="${file}"] td.reg-no`)!;
    const start = performance.now();
    cell.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    for (;;) {
      const drawn = performance.getEntriesByName("sitewise:pdf-drawn").find(m => m.startTime > start);
      if (drawn) return drawn.startTime - start;
      if (performance.now() - start > 30_000) throw new Error("never drawn");
      await new Promise(r => setTimeout(r, 5));
    }
  }, name);
}

/** Presses Zoom in and waits for page 1 drawn sharp at the new scale. */
async function zoom(page: Page): Promise<number> {
  return page.evaluate(async () => {
    const button = document.querySelector<HTMLButtonElement>('[aria-label="Zoom in"]')!;
    const start = performance.now();
    button.click();
    for (;;) {
      const drawn = performance.getEntriesByName("sitewise:pdf-drawn").find(m => m.startTime > start && (m as PerformanceMark).detail?.page === 1);
      if (drawn) return drawn.startTime - start;
      if (performance.now() - start > 30_000) throw new Error("never drawn");
      await new Promise(r => setTimeout(r, 5));
    }
  });
}

test("viewer speed on a large A1 sheet", async ({ page }) => {
  const bytes = readFileSync(sheet!);
  const name = basename(sheet!);
  await page.setViewportSize({ width: 1600, height: 1000 });
  const { token } = (await (await page.request.post("/__e2e/invite?org=a")).json()) as { token: string };
  await page.goto(`/#token=${token}`);
  await page.getByLabel("New project").fill("Viewer speed");
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Viewer speed", exact: true })).toBeVisible();
  const dataTransfer = await page.evaluateHandle(({ name, b64 }) => {
    const dt = new DataTransfer();
    dt.items.add(new File([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], name, { type: "application/pdf" }));
    return dt;
  }, { name, b64: bytes.toString("base64") });
  await page.dispatchEvent("main", "dragenter", { dataTransfer });
  await page.dispatchEvent("main", "drop", { dataTransfer });
  const row = page.locator(`tbody.reg-doc[data-filename="${name}"]`);
  await expect(row).toHaveAttribute("id", /^doc-/, { timeout: 60_000 });

  const cold: number[] = [], warm: number[] = [], zooms: number[] = [];
  for (let i = 0; i < RUNS; i++) {
    // A fresh page each time: the code from the browser's cache, a new worker.
    await page.reload();
    await expect(row).toHaveAttribute("id", /^doc-/);
    cold.push(await open(page, name));
    await page.keyboard.press("Escape");
    // The same visit again: the worker already running.
    warm.push(await open(page, name));
    zooms.push(await zoom(page));
    await page.keyboard.press("Escape");
  }
  // A look at the sheet as drawn (test-results is not committed).
  await open(page, name);
  await page.screenshot({ path: "test-results/viewer-speed-sheet.png" });
  await page.getByRole("button", { name: "Zoom in" }).click();
  await page.getByRole("button", { name: "Zoom in" }).click();
  await page.getByRole("button", { name: "Zoom in" }).click();
  await page.waitForTimeout(1500);
  await page.screenshot({ path: "test-results/viewer-speed-zoomed.png" });
  const line = (label: string, values: number[]) =>
    `${label} p50=${quantile(values, 0.5).toFixed(0)}ms p90=${quantile(values, 0.9).toFixed(0)}ms runs=${values.map(v => v.toFixed(0)).join(",")}`;
  console.log(`sheet ${bytes.length} bytes`);
  console.log(line("viewer_first_page (fresh page)", cold));
  console.log(line("viewer_first_page (same visit)", warm));
  console.log(line("viewer_zoom_sharp", zooms));
  // The plan's Playwright bound; the budget itself is 1 s / 2 s, reported in evidence.
  expect(quantile(cold, 0.9)).toBeLessThan(4000);
});
