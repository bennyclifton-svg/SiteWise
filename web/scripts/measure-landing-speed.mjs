// Measures, on a running dev server, the times the landing page states
// (web/src/landing/speed.ts; recorded in docs/evidence/2026-12-03-landing-speed.md).
//
//   node scripts/measure-landing-speed.mjs <corpus dir> <sample project id> <main works package id> <out.json> [steps]
//
// The corpus dir is the sample's folder of documents
// (docs/landing_demo_corpus/seven-hills/landing-cut/1-project-folder). Steps:
// reads,brief,file,folder,update (default all). "file", "folder" and "update"
// make scratch projects, read them with live Jev calls, and delete them at
// the end; "brief" adds chat turns to the sample project.
import { readFileSync, readdirSync, writeFileSync, existsSync } from "node:fs";
import { join } from "node:path";
import { chromium } from "playwright";

const [corpus, sample, mainPkg, outPath, stepsArg] = process.argv.slice(2);
const steps = new Set((stepsArg ?? "reads,brief,file,folder,update").split(","));
const origin = "http://127.0.0.1:8080";
const browser = await chromium.launch();
const ctx = await browser.newContext();
const page = await ctx.newPage();
await page.goto(origin + "/dev/login", { waitUntil: "networkidle" });
const raw = (method, path, data, type) => ctx.request.fetch(`${origin}/api${path}`, { method, data, timeout: 120000, headers: data === undefined ? { Origin: origin } : { "Content-Type": type ?? "application/json", Origin: origin } });
const api = async (method, path, body) => {
  const r = await raw(method, path, body);
  const text = await r.text();
  if (!r.ok()) throw new Error(`${method} ${path} -> ${r.status()} ${text.slice(0, 300)}`);
  try { return JSON.parse(text); } catch { return text; }
};
const sleep = ms => new Promise(r => setTimeout(r, ms));
const stats = xs => { const s = [...xs].sort((a, b) => a - b); const q = p => s[Math.min(s.length - 1, Math.floor(p * s.length))]; return { n: s.length, min: Math.round(s[0]), p50: Math.round(q(0.5)), p90: Math.round(q(0.9)), max: Math.round(s[s.length - 1]) }; };
const out = existsSync(outPath) ? JSON.parse(readFileSync(outPath, "utf8")) : {};
const save = () => writeFileSync(outPath, JSON.stringify(out, null, 1));
out.measured_at = new Date().toISOString();
const files = readdirSync(corpus).filter(f => f.endsWith(".md")).sort();
const scratch = [];
{
  const list = await api("GET", "/projects");
  for (const p of (list.items ?? list.projects ?? list)) if (p.name === "Speed check, one at a time" || p.name === "Speed check, whole folder") {
    const r = await raw("DELETE", `/projects/${p.id}`);
    console.log("cleared leftover", p.name, "->", r.status());
  }
}

if (steps.has("reads")) {
  const S = `/projects/${sample}`;
  const paths = { cost_plan: `${S}/cost-plan`, program: `${S}/program`, tender_evaluation: `${S}/procurement/packages/${mainPkg}/prices`, profile: `${S}/profile`, register: `${S}/delivery` };
  out.reads = {};
  for (const [name, path] of Object.entries(paths)) {
    const ms = [];
    for (let i = 0; i < 21; i++) {
      const t0 = performance.now();
      const r = await raw("GET", path);
      await r.body();
      if (!r.ok()) { console.log(name, "->", r.status()); break; }
      if (i > 0) ms.push(performance.now() - t0); // the first warms the connection
    }
    if (ms.length) { out.reads[name] = stats(ms); console.log("read", name, JSON.stringify(out.reads[name])); }
  }
  save();
}

if (steps.has("brief")) {
  const ms = [];
  let last = "";
  for (let i = 0; i < 6; i++) {
    const t0 = performance.now();
    const r = await raw("POST", `/projects/${sample}/chat`, JSON.stringify({ text: "Brief me" }));
    last = await r.text();
    if (!r.ok()) { console.log("brief ->", r.status(), last.slice(0, 200)); break; }
    if (i > 0) ms.push(performance.now() - t0);
  }
  if (ms.length) { out.brief = stats(ms); console.log("brief", JSON.stringify(out.brief)); console.log(last.slice(0, 700)); }
  save();
}

const filedOnce = async (project, name) => {
  // Upload start to the row reading filed, as the PM sees it.
  const t0 = performance.now();
  const r = await raw("POST", `/projects/${project}/files?name=${encodeURIComponent(name)}`, readFileSync(join(corpus, name)), "application/octet-stream");
  const text = await r.text();
  if (!r.ok()) throw new Error(`upload ${name} -> ${r.status()} ${text.slice(0, 200)}`);
  const up = JSON.parse(text); const id = up.doc?.id ?? up.id;
  const posted = performance.now() - t0;
  for (;;) {
    const docs = await api("GET", `/projects/${project}/documents`);
    const d = (docs.documents ?? docs.items ?? docs).find(x => x.id === id);
    if (d && d.status !== "pending") return { name, ms: performance.now() - t0, posted, status: d.status };
    if (performance.now() - t0 > 60000) return { name, ms: 60000, posted, status: "timeout" };
    await sleep(25);
  }
};

if (steps.has("file")) {
  const p = await api("POST", "/projects", { name: "Speed check, one at a time" });
  scratch.push(p.id);
  const rows = [];
  for (const f of files.slice(0, 16)) { const r = await filedOnce(p.id, f); rows.push(r); console.log("filed", Math.round(r.ms), "ms (reply", Math.round(r.posted) + ")", r.status, f); }
  out.filing_one = { ...stats(rows.map(r => r.ms)), reply: stats(rows.map(r => r.posted)), not_filed: rows.filter(r => r.status !== "filed").length, rows: rows.map(r => ({ name: r.name, ms: Math.round(r.ms), status: r.status })) };
  console.log("filing one at a time", JSON.stringify({ ...out.filing_one, rows: undefined }));
  save();
}

let folderProject = "";
if (steps.has("folder") || steps.has("update")) {
  const p = await api("POST", "/projects", { name: "Speed check, whole folder" });
  scratch.push(p.id);
  folderProject = p.id;
  const t0 = performance.now();
  const queue = [...files];
  const rows = [];
  // Six in flight, as a browser sends a dropped folder.
  await Promise.all(Array.from({ length: 6 }, async () => { for (let f; (f = queue.shift());) rows.push(await filedOnce(p.id, f)); }));
  const total = performance.now() - t0;
  out.folder = { documents: files.length, total_ms: Math.round(total), filed: rows.filter(r => r.status === "filed").length, each: stats(rows.map(r => r.ms)) };
  console.log("folder", JSON.stringify(out.folder));
  save();
}

if (steps.has("update") && folderProject) {
  const P = `/projects/${folderProject}`;
  await sleep(1500);
  const before = await api("GET", `${P}/profile/progress`);
  const t0 = performance.now();
  const r = await raw("POST", `${P}/profile/read`, "{}");
  const first = await r.text();
  console.log("update requested ->", r.status(), first.slice(0, 160));
  let seen = false, quiet = 0, peak = 0, last = {};
  while (performance.now() - t0 < 600000) {
    await sleep(400);
    last = await api("GET", `${P}/profile/progress`);
    const busy = (last.documents?.length ?? 0) + (last.preparing ?? 0);
    peak = Math.max(peak, last.documents?.length ?? 0);
    if (busy > 0) { seen = true; quiet = 0; } else if (seen || performance.now() - t0 > 15000) { if (++quiet >= 3) break; }
  }
  const ms = performance.now() - t0 - 3 * 400;
  const prof = await api("GET", `${P}/profile`);
  const text = JSON.stringify(prof);
  out.update = { total_ms: Math.round(ms), saw_reading: seen, most_in_flight: peak, revision_before: before.revision, revision_after: last.revision, profile_bytes: text.length };
  console.log("update", JSON.stringify(out.update));
  save();
}

for (const id of scratch) {
  const r = await raw("DELETE", `/projects/${id}`);
  console.log("scratch project", id, "delete ->", r.status(), (await r.text()).slice(0, 120));
}
save();
await browser.close();
