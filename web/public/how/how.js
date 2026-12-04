// The opening's replay. Documents are taken three at a time; each sheet is
// hatched as it is filed, then inked as it is read. While a document is read
// the systems it belongs to flick blue on the drawing, and the screens on the
// right fill with the share of the folder read so far. The page loads with
// everything read, so it is complete without the motion.
const rows = [...document.querySelectorAll("#reg li")];
const sysEls = [...document.querySelectorAll("#draw .sys, #draw .lab")];
const bits = [...document.querySelectorAll("#outs .mini")].map(m => [...m.querySelectorAll(".b")]);
const live = document.getElementById("live");
const count = document.getElementById("reg-count");
const NAMES = { "site": "Site", "substructure": "Substructure", "structure": "Structure", "envelope": "Envelope", "interiors": "Interiors", "fire-passive": "Fire, passive", "fire-active": "Fire, active", "mechanical": "Mechanical", "hydraulic": "Hydraulic", "electrical": "Electrical", "comms-security": "Comms & security", "vertical-transport": "Vertical transport", "access-egress": "Access & egress" };

function paint(row, hatch, ink, state) {
  row.dataset.state = state;
  row.querySelector(".lp-hatch").style.clipPath = `inset(0 0 ${100 - hatch}% 0)`;
  row.querySelector(".lp-ink").style.clipPath = `inset(0 0 ${100 - ink}% 0)`;
}
function fill(share) {
  bits.forEach(set => set.forEach((b, i) => b.classList.toggle("full", share >= (i + 1) / (set.length + .5))));
}
function rest() {
  rows.forEach(r => paint(r, 100, 100, "done"));
  sysEls.forEach(el => el.classList.remove("on"));
  fill(1);
  count.textContent = "12 of 48";
  live.innerHTML = "<b>All 12 read.</b><span>Every document sits on the part of the building it is about.</span>";
}
rest();

function plan() {
  // Three lanes; each document takes the lane that frees first.
  const lanes = [0, 0, 0];
  return rows.map((row, i) => {
    const lane = lanes.indexOf(Math.min(...lanes));
    const start = lanes[lane] + (i < 3 ? i * 140 : 60);
    const file = 320 + Math.random() * 180, read = 900 + Math.random() * 700;
    lanes[lane] = start + file + read;
    return { row, start, file, read, sys: row.dataset.sys.split(" ") };
  });
}
function play() {
  const docs = plan();
  const end = Math.max(...docs.map(d => d.start + d.file + d.read));
  const t0 = performance.now() + 500;
  rows.forEach(r => paint(r, 0, 0, "queued"));
  fill(0);
  let said = "";
  function frame(now) {
    const t = now - t0;
    const on = new Set();
    let inked = 0, done = 0, reading = null;
    for (const d of docs) {
      const a = t - d.start;
      const hatch = Math.max(0, Math.min(1, a / d.file));
      const ink = Math.max(0, Math.min(1, (a - d.file) / d.read));
      inked += ink;
      if (ink >= 1) done++;
      const state = a < 0 ? "queued" : ink >= 1 ? "done" : "reading";
      paint(d.row, hatch * 100, ink * 100, state);
      if (ink > 0 && ink < 1) {
        // A flick, not a hold: each system blinks as passages of the document are read.
        d.sys.forEach((s, k) => { if (Math.floor((a - d.file) / 230 + k) % 2 === 0) on.add(s); });
        reading = d;
      }
    }
    sysEls.forEach(el => el.classList.toggle("on", on.has(el.dataset.sys)));
    fill(inked / docs.length);
    count.textContent = done + " of 12 read";
    if (reading && reading.row !== said) {
      said = reading.row;
      live.innerHTML = "<b>Reading</b><span></span><span class='to'></span>";
      live.children[1].textContent = reading.row.querySelector(".reg-name").textContent;
      live.children[2].textContent = "→ " + reading.sys.map(s => NAMES[s]).join(", ");
    }
    if (t < end) return requestAnimationFrame(frame);
    rest();
    setTimeout(play, 4200);
  }
  requestAnimationFrame(frame);
}
if (!matchMedia("(prefers-reduced-motion: reduce)").matches) setTimeout(play, 1400);

// Who does what: many small calls at the core, a few around it.
const NS = "http://www.w3.org/2000/svg";
function dot(parent, cls, x, y, r, delay) {
  const c = document.createElementNS(NS, "circle");
  c.setAttribute("class", cls); c.setAttribute("cx", x); c.setAttribute("cy", y); c.setAttribute("r", r);
  c.style.animationDelay = delay + "ms";
  parent.appendChild(c);
}
const jd = document.getElementById("jdots"), ld = document.getElementById("ldots");
for (let i = 0; i < 120; i++) {
  const a = i * 2.39996, d = 10 + 50 * Math.sqrt((i + .5) / 120);
  dot(jd, "jd", (120 + d * Math.cos(a)).toFixed(1), (120 + d * Math.sin(a)).toFixed(1), 1.5, -(i * 137) % 1600);
}
for (let i = 0; i < 5; i++) {
  const a = -1.2 + i * 1.257;
  dot(ld, "ld", (120 + 82 * Math.cos(a)).toFixed(1), (120 + 82 * Math.sin(a)).toFixed(1), 5, -i * 680);
}
