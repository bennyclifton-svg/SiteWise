import { expect, test, type Locator, type Page } from "@playwright/test";
import { writeFileSync } from "node:fs";
import { A1, makePdf } from "./pdfFixture";

// The next revision and Snip (docs/plans/2026-12-05-document-comments.md,
// section 11): a revision lists the sent comments of the one it supersedes
// under "From Rev A", each with a tick to close it; Snip copies a region of
// the page with its marks and can add it to the report.
test.use({ channel: "chromium" });

async function newProject(page: Page, name: string): Promise<string> {
  const { token } = (await (await page.request.post("/__e2e/invite?org=a")).json()) as { token: string };
  await page.goto(`/#token=${token}`);
  // A free account sends after a week (review MEDIUM-3).
  await page.request.post("/__e2e/age-accounts");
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

interface ServerMark { number?: number; body: string; sent_message_id?: string; closed_at?: string }
const marksOf = async (page: Page, project: string, doc: string) =>
  ((await (await page.request.get(`/api/projects/${project}/documents/${doc}/marks`)).json()).marks as ServerMark[]);

/** A comment drawn on page 1 of the open document, in comment mode. */
async function comment(page: Page, words: string) {
  const viewer = viewerOf(page);
  const layer = viewer.locator('.marks-layer[data-page="1"]');
  await drag(page, await at(layer, 0.3, 0.4), await at(layer, 0.45, 0.25));
  await expect(viewer.getByRole("textbox", { name: "Comment", exact: true })).toBeFocused();
  await page.keyboard.type(words);
  const made = saved(page, "POST");
  await page.keyboard.press("Enter");
  await made;
}

test("Rev B lists Rev A's sent comments: close, reopen, and open Rev A at the comment", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const project = await newProject(page, "The next revision");
  await drop(page, [
    { name: "plan-a.pdf", bytes: makePdf([{ ...A1, text: "A-201 Level 1 plan", grid: 40 }]) },
    { name: "plan-b.pdf", bytes: makePdf([{ ...A1, text: "A-201 Level 1 plan amended", grid: 30 }]) },
  ]);
  const a = await docId(page, "plan-a.pdf");
  const b = await docId(page, "plan-b.pdf");
  for (const [id, rev] of [[a, "A"], [b, "B"]]) {
    const put = await page.request.put(`/api/documents/${id}/fields/revision`, { data: { value: rev }, headers: { Origin: new URL(page.url()).origin } });
    expect(put.ok()).toBeTruthy();
  }
  expect((await page.request.post(`/__e2e/supersede?doc=${b}&prior=${a}`)).ok()).toBeTruthy();

  // A comment on Rev A, sent.
  await open(page, "plan-a.pdf");
  const viewer = viewerOf(page);
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  await comment(page, "Check the fall to the outlet");
  const sent = await page.request.post(`/api/projects/${project}/transmittals`, {
    data: { to: ["eng@consult.test"], subject: "Comments on A-201", note: "See my comment.", document_ids: [a], comments: "marked" },
    headers: { Origin: new URL(page.url()).origin },
  });
  expect(sent.status()).toBe(202);
  await expect.poll(async () => (await marksOf(page, project, a)).every(m => !!m.sent_message_id)).toBeTruthy();

  // Rev B, in comment mode: the fold, open while a comment is open; nothing drawn on B.
  await page.reload();
  await open(page, "plan-b.pdf");
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  const column = viewer.getByRole("complementary", { name: "Comments" });
  const fold = column.getByRole("region", { name: "From Rev A" });
  const foldLine = fold.locator(".comments-sent-line");
  await expect(foldLine).toHaveText("From Rev A · 1 open");
  await expect(foldLine).toHaveAttribute("aria-expanded", "true");
  const line = fold.locator(".comment-row");
  await expect(line).toHaveCount(1);
  await expect(line).toContainText("Check the fall to the outlet");
  await expect(line.locator(".comment-no")).toHaveText("1");
  await expect(viewer.locator('.marks-layer[data-page="1"] .mark')).toHaveCount(0);
  expect(await marksOf(page, project, b)).toEqual([]);
  await column.screenshot({ path: "test-results/comments-from-rev-a.png" });
  await page.screenshot({ path: "test-results/comments-from-rev-a-page.png" });

  // Close, then reopen, then close again: the record each time.
  const closing = saved(page, "PATCH");
  await fold.getByRole("button", { name: "Close comment 1" }).click();
  await closing;
  await expect(fold.getByRole("button", { name: "Reopen comment 1" })).toHaveAttribute("aria-pressed", "true");
  await expect(foldLine).toHaveText("From Rev A · 1 closed");
  await expect(line).toHaveAttribute("data-closed", "");
  expect((await marksOf(page, project, a))[0].closed_at).toBeTruthy();
  await column.screenshot({ path: "test-results/comments-from-rev-a-closed.png" });

  const reopening = saved(page, "PATCH");
  await fold.getByRole("button", { name: "Reopen comment 1" }).click();
  await reopening;
  await expect(fold.getByRole("button", { name: "Close comment 1" })).toHaveAttribute("aria-pressed", "false");
  await expect(foldLine).toHaveText("From Rev A · 1 open");
  expect((await marksOf(page, project, a))[0].closed_at ?? "").toBe("");

  const again = saved(page, "PATCH");
  await fold.getByRole("button", { name: "Close comment 1" }).click();
  await again;

  // The line opens Rev A at the comment: its own column shows it closed.
  await line.locator(".comment-go").click();
  await expect(column.getByRole("region", { name: "From Rev A" })).toHaveCount(0);
  const chosen = column.locator(".comment-row[data-selected]");
  await expect(chosen).toContainText("Check the fall to the outlet");
  await expect(chosen).toHaveAttribute("data-closed", "");
  await expect(chosen.getByRole("button", { name: "Reopen comment 1" })).toHaveAttribute("aria-pressed", "true");
  await expect(viewer.locator('.marks-layer[data-page="1"] .mark')).not.toHaveCount(0);
  // The counts on the row are unchanged: a sent comment is not unsent.
  await expect(page.locator(`tbody.reg-doc[data-filename="plan-a.pdf"] .reg-comments`)).toHaveCount(0);
});

test("Snip copies the region with its marks at the canvas's resolution; Add to report lands it", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.setViewportSize({ width: 1600, height: 1000 });
  const project = await newProject(page, "Snip a sheet");
  await drop(page, [{ name: "sheet.pdf", bytes: makePdf([{ ...A1, text: "A-101 Ground floor plan", grid: 40 }]) }]);
  const doc = await docId(page, "sheet.pdf");
  await open(page, "sheet.pdf");
  const viewer = viewerOf(page);
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  await comment(page, "Check the fall to the outlet");
  const before = (await marksOf(page, project, doc)).length;

  // S picks Snip; the seven tools are one strip.
  const tools = viewer.getByRole("toolbar", { name: "Comment tools" });
  await viewer.locator(".document-pdf-scroll").focus();
  await page.keyboard.press("s");
  await expect(tools.getByRole("button", { name: "Snip", exact: true })).toHaveAttribute("aria-pressed", "true");
  expect(await tools.locator(".comment-tool[aria-pressed]").evaluateAll(els => els.map(e => e.getAttribute("aria-label")))).toEqual(["Select", "Comment", "Box", "Cloud", "Line", "Polygon", "Snip"]);
  await tools.screenshot({ path: "test-results/comment-tools-seven.png" });

  // Esc cancels a snip in progress: nothing copied, no note.
  const layer = viewer.locator('.marks-layer[data-page="1"]');
  const s0 = await at(layer, 0.2, 0.2);
  await page.mouse.move(s0.x, s0.y);
  await page.mouse.down();
  await page.mouse.move(s0.x + 120, s0.y + 80, { steps: 4 });
  await expect(viewer.locator(".snip-region")).toHaveCount(1);
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(viewer.locator(".snip-note")).toHaveCount(0);
  await expect(tools.getByRole("button", { name: "Snip", exact: true })).toHaveAttribute("aria-pressed", "true");

  // A region over the comment, on the sheet as it opened (fit to the page).
  const canvas = await viewer.locator('.page[data-page-number="1"] .canvasWrapper canvas').evaluate((c: HTMLCanvasElement) => ({ w: c.width, h: c.height }));
  const box = (await layer.boundingBox())!;
  const from = await at(layer, 0.2, 0.15), to = await at(layer, 0.6, 0.5);
  await drag(page, from, to);
  const note = viewer.locator(".snip-note");
  await expect(note).toContainText("Copied");
  await expect(note.getByRole("button", { name: "Add to report" })).toBeVisible();
  await page.screenshot({ path: "test-results/snip-note-page.png" });
  await viewer.locator(".document-pdf-scroll").screenshot({ path: "test-results/snip-note.png" });
  const image = await page.evaluate(async () => {
    const items = await navigator.clipboard.read();
    const blob = await items[0].getType("image/png");
    const bitmap = await createImageBitmap(blob);
    // The page is drawn in greys; the comment in its colour.
    const c = document.createElement("canvas");
    c.width = bitmap.width; c.height = bitmap.height;
    const ctx = c.getContext("2d")!;
    ctx.drawImage(bitmap, 0, 0);
    const px = ctx.getImageData(0, 0, c.width, c.height).data;
    let coloured = 0;
    for (let i = 0; i < px.length; i += 4) if (Math.max(px[i], px[i + 1], px[i + 2]) - Math.min(px[i], px[i + 1], px[i + 2]) > 60) coloured++;
    const bytes = new Uint8Array(await blob.arrayBuffer());
    let b64 = "";
    for (let i = 0; i < bytes.length; i += 0x8000) b64 += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return { type: blob.type, w: bitmap.width, h: bitmap.height, coloured, png: btoa(b64) };
  });
  writeFileSync("test-results/snip-clipboard.png", Buffer.from(image.png, "base64"));
  expect(image.type).toBe("image/png");
  expect(image.coloured).toBeGreaterThan(50);
  // At fit-to-page the screen holds few pixels for the region: the snip is
  // drawn afresh at about 1,600 px on its long side, in the region's shape.
  const wantW = ((to.x - from.x) / box.width) * canvas.w, wantH = ((to.y - from.y) / box.height) * canvas.h;
  expect(Math.max(wantW, wantH)).toBeLessThan(1000);
  expect(Math.max(image.w, image.h)).toBeGreaterThanOrEqual(1500);
  expect(Math.max(image.w, image.h)).toBeLessThanOrEqual(4000);
  expect(Math.abs(image.w / image.h - wantW / wantH)).toBeLessThan(0.02);
  // What it shows is what the screen shows: shrunk to the screen's pixels it
  // lines up with the page canvas's region to within a screen pixel.
  const match = await page.evaluate(async ({ png, fx, fy, fw, fh }) => {
    const bytes = Uint8Array.from(atob(png), c => c.charCodeAt(0));
    const bitmap = await createImageBitmap(new Blob([bytes], { type: "image/png" }));
    const screen = document.querySelector<HTMLCanvasElement>('.page[data-page-number="1"] .canvasWrapper canvas')!;
    const sx = Math.floor(fx * screen.width), sy = Math.floor(fy * screen.height);
    const sw = Math.round(fw * screen.width), sh = Math.round(fh * screen.height);
    const grey = (c: HTMLCanvasElement) => {
      const d = c.getContext("2d")!.getImageData(0, 0, c.width, c.height).data;
      const out: number[] = [];
      for (let i = 0; i < d.length; i += 4) out.push(Math.max(d[i], d[i + 1], d[i + 2]) - Math.min(d[i], d[i + 1], d[i + 2]) > 60 ? -1 : (d[i] + d[i + 1] + d[i + 2]) / 3);
      return out;
    };
    const at = (dx: number, dy: number) => {
      const c = document.createElement("canvas");
      c.width = sw; c.height = sh;
      c.getContext("2d")!.drawImage(screen, sx + dx, sy + dy, sw, sh, 0, 0, sw, sh);
      return grey(c);
    };
    const shrunk = document.createElement("canvas");
    shrunk.width = sw; shrunk.height = sh;
    const ctx = shrunk.getContext("2d")!;
    ctx.imageSmoothingQuality = "high";
    ctx.drawImage(bitmap, 0, 0, sw, sh);
    const snip = grey(shrunk);
    // Correlation, so the fresh drawing's finer lines (lighter once shrunk)
    // count by where they are, not how dark.
    const correlation = (other: number[]) => {
      const pairs: [number, number][] = [];
      for (let i = 0; i < snip.length; i++) if (snip[i] >= 0 && other[i] >= 0) pairs.push([snip[i], other[i]]);
      const ma = pairs.reduce((s, p) => s + p[0], 0) / pairs.length, mb = pairs.reduce((s, p) => s + p[1], 0) / pairs.length;
      let ab = 0, aa = 0, bb = 0;
      for (const [a, b] of pairs) { ab += (a - ma) * (b - mb); aa += (a - ma) ** 2; bb += (b - mb) ** 2; }
      return ab / Math.sqrt(aa * bb || 1);
    };
    let best = { dx: 0, dy: 0, r: -2 };
    for (let dy = -3; dy <= 3; dy++) for (let dx = -3; dx <= 3; dx++) {
      const r = correlation(at(dx, dy));
      if (r > best.r) best = { dx, dy, r };
    }
    return best;
  }, { png: image.png, fx: (from.x - box.x) / box.width, fy: (from.y - box.y) / box.height, fw: (to.x - from.x) / box.width, fh: (to.y - from.y) / box.height });
  console.log(`snip against the screen: best shift ${match.dx},${match.dy} screen px, r=${match.r.toFixed(3)}`);
  expect(Math.abs(match.dx)).toBeLessThanOrEqual(1);
  expect(Math.abs(match.dy)).toBeLessThanOrEqual(1);
  expect(match.r).toBeGreaterThan(0.5);
  // A snip saves no mark.
  expect((await marksOf(page, project, doc)).length).toBe(before);

  // Add to report: the image is saved by the report and shown in 06 Design management.
  const uploaded = page.waitForResponse(r => /\/reports\/[^/]+\/images\?/.test(r.url()) && r.request().method() === "POST");
  await note.getByRole("button", { name: "Add to report" }).click();
  expect((await uploaded).ok()).toBeTruthy();
  await expect(note).toContainText("Added to the report, under 06 Design management.");
  await page.screenshot({ path: "test-results/snip-note-added.png" });
  const reports = (await (await page.request.get(`/api/projects/${project}/reports`)).json()) as { id: string; kind: string }[];
  const monthly = reports.filter(r => r.kind === "monthly");
  expect(monthly).toHaveLength(1);
  const view = JSON.stringify(await (await page.request.get(`/api/reports/${monthly[0].id}`)).json());
  expect(view).toContain("](image:");

  await page.getByRole("group", { name: "Project views" }).getByRole("button", { name: "Report", exact: true }).click();
  const design = page.getByRole("table", { name: "Design management" });
  await expect(design.getByRole("img")).toHaveCount(1);
  await expect(design.getByRole("img")).toBeVisible();
  await design.screenshot({ path: "test-results/snip-in-report.png" });
});
