// Captures the landing page's five animated screens from a running dev
// server, with the boxes its motion plays over (web/src/landing/shots.json).
//
//   node scripts/make-landing-shots.mjs <project-url> <out-dir>
//
// The project must be a sample one (the page is public): the pictures in the
// tree are the Seven Hills Townhouses sample (docs/landing_demo_corpus). It
// writes profile, cost, program, procurement and tender as .webp, plus
// shots.json; copy all six into src/landing/. Run it again only when a
// screen's layout changes; the boxes are measured from the live DOM at the
// same moment as the picture, so the two always agree.
//
// A box is [x, y, w, h, colour, at, how]: position and size as fractions of
// the picture, the colour that hides it (the commonest colour inside it in
// the picture, which is the surface behind the ink), when it is revealed in
// milliseconds, and how ("write" wipes left to right, "pop" fades a mark in,
// "glint" is the cyan wash of a passage being read). Beside the boxes a shot
// may carry an index of them by name, so the stage can re-time a run without
// knowing where anything is: the profile's fields and summary phrases, the
// procurement table's quotes.
import { writeFileSync } from "node:fs";
import { chromium } from "playwright";

const [projectUrl, outDir] = process.argv.slice(2);
if (!projectUrl || !outDir) {
  console.error("usage: node scripts/make-landing-shots.mjs <project-url> <out-dir>");
  process.exit(1);
}
const origin = new URL(projectUrl).origin;
const browser = await chromium.launch();

// Runs in the page. Returns the clip and its boxes in CSS pixels.
function measure(view) {
  const out = [];
  const meta = {};
  const rect = el => el.getBoundingClientRect();
  const union = els => {
    const rs = els.map(rect).filter(r => r.width > 0);
    const left = Math.min(...rs.map(r => r.left)), top = Math.min(...rs.map(r => r.top));
    return { x: left, y: top, width: Math.max(...rs.map(r => r.right)) - left, height: Math.max(...rs.map(r => r.bottom)) - top };
  };
  let clip;
  const inClip = r => r.width > 0 && r.top >= clip.y - 1 && r.bottom <= clip.y + clip.height + 1 && r.left >= clip.x - 1 && r.right <= clip.x + clip.width + 1;
  // "surface" is filled in afterwards from the picture itself (see surfaces);
  // a probe is another rectangle to read the colour from, for a cover that
  // must not take the colour of what it hides (an awarded cell is green).
  const box = (r, colour, at, how, grow = 1.5, extra) => {
    out.push([r.left - clip.x - grow, r.top - clip.y - grow, r.width + grow * 2, r.height + grow * 2, colour, Math.round(at), how, ...(extra ? [extra] : [])]);
    return out.length - 1;
  };
  const inner = (r, dx = 2, dy = 1) => ({ left: r.left + dx, top: r.top + dy, width: r.width - dx * 2, height: r.height - dy * 2 });
  const probeOf = r => ({ probe: [r.left - clip.x + 6, r.top - clip.y + 4, 14, Math.max(4, r.height - 8)] });

  if (view === "profile") {
    const summary = document.querySelector(".pf-summary");
    const entries = [...document.querySelectorAll(".sw-entry")];
    const top = rect(summary).top - 14, bottom = rect(entries[entries.length - 1]).bottom + 8;
    clip = { x: 235, y: top, width: 1350, height: bottom - top };
    // 1. Title block: each row is read (glint), then its value is written.
    const rows = [...document.querySelectorAll(".pf-titleblock .pf-row, .pf-row")]
      .filter((row, i, all) => all.indexOf(row) === i)
      .map(row => {
        const label = row.querySelector("label");
        const field = label && document.getElementById(label.htmlFor);
        return { row, label, field, r: rect(row) };
      })
      .filter(x => x.field && inClip(x.r) && String(x.field.value ?? x.field.textContent ?? "").trim() !== "")
      .sort((a, b) => Math.round(a.r.left / 40) - Math.round(b.r.left / 40) || a.r.top - b.r.top);
    meta.fields = rows.map(({ label, field, r }, i) => {
      const f = rect(field);
      const value = { left: f.left, top: r.top + 1, width: r.right - f.left - 1, height: r.height - 2 };
      return { label: label.textContent.trim(), boxes: [box(r, "", 200 + i * 75, "glint", 0), box(value, "surface", 420 + i * 75, "write", 0)] };
    });
    // 2. The summary sentence: each phrase the documents settled is written in.
    let at = 1650;
    meta.summary = [...document.querySelectorAll(".pf-summary .pf-t")].map(el => {
      const boxes = [];
      for (const r of el.getClientRects()) {
        if (!inClip(r)) continue;
        boxes.push(box({ left: r.left, top: r.top, width: r.width, height: r.height + 5 }, "surface", at, "write"));
        at += 95;
      }
      return { text: el.textContent.trim(), boxes };
    });
    // 3. Scope: the systems the documents call for are shaded in, row by row.
    const empty = document.querySelector(".sw-cell:not([data-on])");
    const cs = empty && getComputedStyle(empty);
    meta.emptyCell = cs ? { background: cs.backgroundColor, border: cs.borderTopColor, radius: cs.borderTopLeftRadius } : null;
    at += 150;
    meta.scope = [];
    for (const entry of entries) {
      if (!inClip(rect(entry))) continue;
      const row = { label: (entry.querySelector(".sw-name, .sw-title, button, span")?.textContent ?? "").trim(), cells: [], counts: [] };
      let t = at;
      for (const cell of entry.querySelectorAll(".sw-cell[data-on], .sw-cell[data-band], .sw-cell[data-check]")) {
        row.cells.push(box(rect(cell), "cell", t, "pop", 0.5));
        t += 22;
      }
      for (const el of entry.querySelectorAll(".sw-count, .sw-flag, .sw-check")) {
        const r = rect(el);
        if (r.width) row.counts.push(box(r, "surface", t + 40, "write"));
      }
      meta.scope.push(row);
      at += 85;
    }
  }

  if (view === "cost") {
    // Lines are set up first, section by section; then each award drops the
    // firm's price into the contract column and the totals follow.
    const grid = document.querySelector(".cost-grid");
    const all = [...grid.querySelectorAll("tbody tr")];
    const g = union([grid.querySelector("thead"), ...all]);
    clip = { x: g.x - 9, y: g.y - 8, width: g.width - 30, height: g.height + 16 };
    let line = 0, fig = 0;
    for (const tr of all) {
      if (!tr.classList.contains("cost-row")) continue;
      const cells = [...tr.children];
      const first = rect(cells[0]), item = rect(cells[2]);
      box({ left: first.left + 2, top: first.top + 1, width: item.right - first.left - 4, height: first.height - 2 }, "surface", 150 + line * 45, "write", 0);
      line++;
    }
    const start = 150 + line * 45 + 350;
    for (const tr of all) {
      const figures = [...tr.querySelectorAll("td.cost-num")].filter(td => /[1-9]/.test(td.textContent));
      if (!figures.length) continue;
      figures.forEach((td, k) => {
        const r = inner(rect(td));
        if (k === 0) box(r, "", start + fig * 120, "glint", 0);
        box(r, "surface", start + fig * 120 + 110 + k * 90, "write", 0);
      });
      fig++;
    }
  }

  if (view === "program") {
    // Activities are listed, then each bar is drawn against its dates.
    const rows = [...document.querySelectorAll(".pg-row")];
    const chartLeft = Math.max(...rows.map(r => rect(r).right));
    const chart = document.querySelector(".pg-layer-bars");
    const first = rect(rows[0]), last = rect(rows[rows.length - 1]);
    const right = Math.min(rect(chart).right, window.innerWidth - 54);
    clip = { x: first.left, y: first.top - 44, width: right - first.left, height: last.bottom - first.top + 46 };
    rows.forEach((row, i) => {
      const r = rect(row);
      box({ left: r.left + 1, top: r.top + 1, width: chartLeft - r.left - 2, height: r.height - 1 }, "surface", 150 + i * 60, "write", 0);
      // The chart's cover overlaps its neighbours by a pixel, so a link that
      // runs along a row's edge stays hidden until that row is drawn.
      box({ left: chartLeft + 1, top: r.top - 1, width: clip.x + clip.width - chartLeft - 2, height: r.height + 2 }, "surface", 420 + i * 85, "write", 0);
    });
  }

  if (view === "procurement") {
    // Every firm's quote lands on its row; a row with its quotes can be evaluated.
    const tables = [...document.querySelectorAll("table.procurement-table")];
    const u = union(tables);
    const evalRight = Math.max(...[...document.querySelectorAll("table.procurement-table thead th:nth-last-child(2)")].map(th => rect(th).right));
    clip = { x: u.x, y: u.y - 1, width: evalRight - u.x, height: u.height + 2 };
    meta.quotes = [];
    meta.evals = [];
    let row = 0;
    for (const tr of document.querySelectorAll("table.procurement-table tbody tr")) {
      const slots = [...tr.querySelectorAll("td.firm-slot")].filter(td => td.querySelector(".firm-card"));
      if (!slots.length) continue;
      // A cover is the row's plain surface (an awarded cell is green): read it
      // from the blank end of the row's Evaluation cell.
      const last = rect(tr.querySelector("td.firm-slot:last-of-type + td") ?? slots[slots.length - 1]);
      const plain = { probe: [last.right - clip.x - 40, last.top - clip.y + 5, 30, last.height - 10] };
      for (const td of slots) {
        const r = inner(rect(td), 1, 1);
        meta.quotes.push({ row, glint: box(r, "", 0, "glint", 0), write: box(r, "surface", 0, "write", 0, { ...plain, mark: "upload" }) });
      }
      const link = [...tr.querySelectorAll("td button.table-action")].find(b => b.textContent.trim() === "Evaluation");
      if (link) meta.evals.push({ row, box: box(rect(link), "surface", 0, "write", 3) });
      row++;
    }
  }

  if (view === "tender") {
    // The evaluation, in the order a PM reads it: who tendered, each line
    // across the three firms, the sums, the gap one firm left, the amount
    // added to close it, like for like, and the award.
    const [asTendered, adds] = [...document.querySelectorAll("table.tender-table")];
    const u = union([asTendered, adds]);
    clip = { x: u.x, y: u.y, width: u.width, height: u.height + 2 };
    const heads = [...asTendered.querySelectorAll("thead th.prices-firm")];
    heads.forEach((th, c) => {
      const name = th.querySelector(".prices-firm-top") ?? th;
      const r = rect(th), n = rect(name);
      box({ left: r.left + 1, top: r.top + 1, width: r.width - 2, height: n.bottom - r.top + 1 }, "surface", 200 + c * 320, "write", 0);
    });
    let at = 1350;
    const body = [...asTendered.querySelectorAll("tbody tr")];
    const plainOf = tr => probeOf(rect(tr.querySelector("td")));
    for (const tr of body) {
      const tds = [...tr.querySelectorAll("td")];
      if (tr.classList.contains("prices-total")) {
        at += 260;
        // The whole cell, so none of the awarded firm's green shows round the cover.
        tds.forEach((td, c) => box(rect(td), "surface", at + c * 150, "write", 0.5, plainOf(tr)));
        at += 700;
      } else if (tr.classList.contains("prices-flags")) {
        tds.forEach((td, c) => box(inner(rect(td), 1, 1), "surface", at + c * 90, "write", 0));
        at += 500;
      } else {
        const gap = tr.querySelector("[data-mark=gap]");
        tds.forEach((td, c) => {
          const r = inner(rect(td), 1, 1);
          box(r, "", at + c * 80, "glint", 0);
          box(r, "surface", at + c * 80 + 170, "write", 0);
        });
        at += gap ? 620 : 330;
      }
    }
    // Adds and subs: the amount typed against the firm that left the tank out.
    meta.addsAt = at;
    adds.querySelectorAll("thead th.prices-firm").forEach((th, c) => box(inner(rect(th), 1, 1), "surface", at + c * 70, "write", 0));
    const [adjust, like] = [...adds.querySelectorAll("tbody tr")];
    at += 450;
    box(inner(rect(adjust.querySelector("th")), 1, 1), "surface", at, "write", 0);
    adjust.querySelectorAll("td").forEach((td, c) => {
      const r = inner(rect(td), 1, 1);
      if (/[0-9]/.test(td.textContent)) box(r, "", at + 420, "glint", 0);
      box(r, "surface", at + 620, "write", 0);
    });
    at += 1500;
    meta.likeAt = at;
    like.querySelectorAll("td").forEach((td, c) => box(rect(td), "surface", at + c * 200, "write", 0.5, plainOf(like)));
    at += 1300;
    // The award: each firm's standing under its name.
    meta.awardAt = at;
    heads.forEach(th => {
      const m = th.querySelector(".prices-firm-meta");
      if (m && m.textContent.trim()) box(rect(m), "surface", at, "pop", 1);
    });
  }
  return { clip, boxes: [...out], meta };
}

// Replaces each "surface" with the commonest colour inside the box (or its
// probe), read from the picture, so a cover matches what is painted there
// whatever paints it. Also re-encodes the picture as WebP.
const sampler = await (await browser.newContext({ deviceScaleFactor: 1 })).newPage();
async function surfaces(png, boxes) {
  const { colours, webp } = await sampler.evaluate(async ({ b64, boxes }) => {
    const img = new Image();
    img.src = "data:image/png;base64," + b64;
    await img.decode();
    const canvas = Object.assign(document.createElement("canvas"), { width: img.width, height: img.height });
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    ctx.drawImage(img, 0, 0);
    const colours = boxes.map(box => {
      if (box[4] !== "surface") return box[4];
      const [x, y, w, h] = box[7]?.probe ?? box;
      const sx = Math.max(0, Math.round(x * 2)), sy = Math.max(0, Math.round(y * 2));
      const d = ctx.getImageData(sx, sy, Math.max(1, Math.min(img.width - sx, Math.round(w * 2))), Math.max(1, Math.min(img.height - sy, Math.round(h * 2)))).data;
      const seen = new Map();
      for (let i = 0; i < d.length; i += 4) {
        const key = (d[i] << 16) | (d[i + 1] << 8) | d[i + 2];
        seen.set(key, (seen.get(key) ?? 0) + 1);
      }
      const [top] = [...seen].sort((a, b) => b[1] - a[1])[0];
      return "#" + top.toString(16).padStart(6, "0");
    });
    return { colours, webp: canvas.toDataURL("image/webp", 0.9).split(",")[1] };
  }, { b64: png.toString("base64"), boxes });
  boxes.forEach((box, i) => { box[4] = colours[i]; });
  return Buffer.from(webp, "base64");
}

// The tender screens are captured narrower, so their figures read at the
// size the stage shows them.
const shots = [
  { name: "profile", width: 1600, nav: "Project Profile" },
  { name: "cost", width: 1600, nav: "Cost Plan", collapse: true },
  { name: "program", width: 1600, nav: "Program", prepare: ["Expand all", "Fit to screen"] },
  { name: "procurement", width: 1280, nav: "Procurement" },
  { name: "tender", width: 1280, nav: "Procurement", open: "Main works" },
];
const result = {};
const pages = {};
for (const shot of shots) {
  let page = pages[shot.width];
  if (!page) {
    page = pages[shot.width] = await (await browser.newContext({ viewport: { width: shot.width, height: 1700 }, deviceScaleFactor: 2, colorScheme: "light" })).newPage();
    await page.goto(origin + "/dev/login", { waitUntil: "networkidle" });
    await page.goto(projectUrl, { waitUntil: "networkidle" });
    await page.waitForTimeout(2000);
    await page.click("button[aria-label='Hide documents']");
    await page.waitForTimeout(800);
  }
  await page.click(`nav button:has-text('${shot.nav}')`);
  await page.waitForTimeout(2500);
  for (const label of shot.prepare ?? []) {
    // Visible only: the cost plan stays mounted behind and has a button of the
    // same name. Already expanded, there is nothing to press.
    await page.click(`button[aria-label='${label}']:visible`, { timeout: 4000 }).catch(() => {});
    await page.waitForTimeout(1200);
  }
  if (shot.collapse) {
    // Each consultant is one line; the builder's contract stays open.
    const open = await page.locator(".cost-grid tbody button.cost-disclosure-toggle[aria-expanded=true]").evaluateAll(bs => bs.map(b => b.getAttribute("aria-label")));
    for (const label of open) {
      if (label && !/Main works/.test(label)) await page.click(`.cost-grid tbody button[aria-label="${label}"]`);
    }
    await page.waitForTimeout(600);
  }
  if (shot.open) {
    await page.locator(`table.procurement-table tr:has-text('${shot.open}') >> text=Evaluation`).first().click();
    await page.waitForTimeout(2500);
  }
  await page.mouse.move(5, 5); // no hover state in the picture
  const { clip, boxes, meta } = await page.evaluate(`(${measure})(${JSON.stringify(shot.name)})`);
  const round = { x: Math.round(clip.x), y: Math.round(clip.y), width: Math.round(clip.width), height: Math.round(clip.height) };
  // The measurement used the unrounded corner; move the boxes by the rounding.
  const dx = clip.x - round.x, dy = clip.y - round.y;
  for (const b of boxes) { b[0] += dx; b[1] += dy; if (b[7]?.probe) { b[7].probe[0] += dx; b[7].probe[1] += dy; } }
  const png = await page.screenshot({ clip: round });
  writeFileSync(`${outDir}/${shot.name}.webp`, await surfaces(png, boxes));
  const f = n => Math.round(n * 1e5) / 1e5;
  const { emptyCell, ...index } = meta;
  result[shot.name] = {
    width: round.width * 2,
    height: round.height * 2,
    // The CSS width the screen was captured at: one of its pixels is
    // 1/cssWidth of the picture, which keeps a drawn line its true weight.
    cssWidth: round.width,
    ...(emptyCell ? { emptyCell } : {}),
    ...index,
    boxes: boxes.map(([x, y, w, h, colour, at, how, extra]) => [f(x / round.width), f(y / round.height), f(w / round.width), f(h / round.height), colour, at, how, ...(extra?.mark ? [extra.mark] : [])]),
  };
  console.log(shot.name, `${round.width}x${round.height}`, boxes.length, "boxes");
}
writeFileSync(`${outDir}/shots.json`, JSON.stringify(result));
await browser.close();
