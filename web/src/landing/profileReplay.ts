// A replay of the Profile's Update over the sample project, the way a real
// run looks: documents are taken three at a time, each one's passages are
// labelled and then read for evidence, and a value is written the moment the
// first passage that settles it is read. So values land out of order, in a
// different order every time, wherever the document that holds them happens
// to be. The documents, values and quotes are the Seven Hills sample's own
// (docs/landing_demo_corpus/seven-hills/landing-cut): each pair below is a
// document and words that are in it. The motion is a replay, shortened to
// twelve of the folder's 48 documents; the time the strip states at the end
// is the measured one for the whole folder (speed.ts).

import type { Box, Shot } from "./shotMotion";

export interface ReplayDoc { name: string; short: string; units: number }
/** One document's state at a moment, as the workbench strip draws it. */
export interface DocState { state: "queued" | "reading" | "done"; pass: "label" | "evidence"; labelled: number; evidence: number }
export interface Find { at: number; what: string; excerpt: string; where: string }
export interface Replay {
  shot: Shot;
  times: number[];
  docs: ReplayDoc[];
  /** Ends of each passage, per document: [label ends, evidence ends]. */
  passes: { start: number; label: number[]; evidence: number[] }[];
  finds: Find[];
  /** Values the update writes in the title block. */
  filled: number;
  end: number;
}

/** The profile picture's index of its own boxes, written by make-landing-shots. */
export type ProfileShot = Shot & {
  fields: { label: string; boxes: [number, number] }[];
  summary: { text: string; boxes: number[] }[];
  scope: { label: string; cells: number[]; counts: number[] }[];
};

/** How many documents the sample's folder holds. */
export const FOLDER = 48;

const DOCS: { name: string; short: string }[] = [
  { name: "Client development brief", short: "Client brief" },
  { name: "Statement of environmental effects", short: "SEE" },
  { name: "Planning certificate s10.7 - Lots 41-43 DP 1187426", short: "s10.7" },
  { name: "Detail and level survey report", short: "Survey" },
  { name: "Area and accommodation schedule A-SCH-01", short: "A-SCH-01" },
  { name: "NCC 2022 compliance report BCA-001", short: "BCA-001" },
  { name: "Geotechnical investigation report GEO-001", short: "GEO-001" },
  { name: "Outline specification SP-001", short: "SP-001" },
  { name: "C-201 On-site detention tank plan Rev C", short: "C-201 C" },
  { name: "S-101 Ground floor slab and framing plan Rev C", short: "S-101 C" },
  { name: "M-100 Mechanical services plans Rev B", short: "M-100 B" },
  { name: "Access and adaptability assessment ACC-001", short: "ACC-001" },
];
const [BRIEF, SEE, S107, SURVEY, AREA, BCA, GEO, SPEC, C201, S101, M100, ACC] = DOCS.map((_, i) => i);

// Title-block rows by their label on the screen, the summary phrase each one
// fills, and where the folder says it.
type Said = [doc: number, words: string][];
const ADDRESS = "14–18 Wianamatta Avenue, Seven Hills NSW 2147";
const CLIENT = "Client: Wianamatta Developments Pty Ltd";
const FIELDS: { label: string; summary?: string; said: Said }[] = [
  { label: "Site address", said: [[SURVEY, ADDRESS], [GEO, ADDRESS], [ACC, ADDRESS]] },
  { label: "Lot and DP", said: [[S107, "Land: Lots 41, 42 and 43 DP 1187426"], [SEE, "consolidation of Lots 41, 42 and 43 DP 1187426"]] },
  { label: "Local government area", summary: "Blacktown", said: [[SEE, "Consent authority: Blacktown City Council"], [BRIEF, "A development application to Blacktown City Council is required."]] },
  { label: "Zone", summary: "R3 Medium Density Residential", said: [[S107, "The land is zoned R3 Medium Density Residential under Blacktown Local Environmental Plan 2015."], [SEE, "zoned R3 Medium Density Residential under Blacktown Local Environmental Plan 2015"]] },
  { label: "Site sqm", summary: "3240 m²", said: [[SURVEY, "Site area by survey 3,240 m²"], [BRIEF, "Site area 3,240 m², with a 54 m frontage to Wianamatta Avenue"]] },
  { label: "Planning", summary: "DA", said: [[BRIEF, "A development application to Blacktown City Council is required."]] },
  { label: "Work type", summary: "new build", said: [[BRIEF, "New build of 11 attached two storey townhouses"]] },
  { label: "Building category", said: [[SEE, "construction of 11 attached two storey townhouses with garages"]] },
  { label: "Building class", summary: "townhouses (Class 1a)", said: [[BCA, "The 11 townhouses are Class 1a dwellings"]] },
  { label: "Storeys", summary: "two storeys", said: [[AREA, "11 attached two storey townhouses: 8 three-bedroom and 3 four-bedroom"], [BCA, "Rise in storeys: 2"]] },
  { label: "Proposed GFA sqm", summary: "1700 m²", said: [[AREA, "Total gross floor area 1,700 m² on a site of 3,240 m²"]] },
  { label: "3-bed units", summary: "8 three-bed", said: [[BRIEF, "8 three-bedroom townhouses and 3 four-bedroom townhouses"]] },
  { label: "4+ bed units", summary: "3 four-plus-bed", said: [[SEE, "3 four-bedroom townhouses of 172 m² each"], [AREA, "8 three-bedroom and 3 four-bedroom"]] },
  { label: "Client", summary: "Wianamatta Developments Pty Ltd", said: [[SURVEY, CLIENT], [GEO, CLIENT], [BCA, CLIENT]] },
  { label: "Procurement route", said: [[BRIEF, "Procurement: traditional lump sum."]] },
  { label: "Sustainability target", said: [[BCA, "the NatHERS certificates (7.0 stars minimum) and the BASIX certificate"]] },
  { label: "Construction budget (as stated)", summary: "$9,800,000 excluding GST", said: [[BRIEF, "Construction budget: $9,800,000 excluding GST"]] },
];

// Scope rows by their label, with where the folder calls for each system. A
// row with no entry still shades with its neighbours; it has no "latest find".
const SCOPE: Record<string, Said> = {
  "Site, ground and external works": [[C201, "120 m³ tank, 16.0 m by 5.0 m by 1.8 m"], [SPEC, "Reinforced concrete common driveway with a broom finish"]],
  "Substructure": [[GEO, "Footings: stiffened raft slabs on bored piers founded in the residual clay or shale"]],
  "Structure": [[S101, "Steel posts and lintels over garage openings"]],
  "Building envelope": [[SPEC, "Fibre cement weatherboard cladding to the upper storey on a ventilated cavity"], [SPEC, "Face brick veneer to the lower storey"]],
  "Hydraulic services": [[SPEC, "a 3,000 L rainwater tank with pump to each dwelling, and a 315 L heat pump hot water unit"]],
  "Mechanical services": [[M100, "Ducted air conditioning layout, zones and outdoor unit positions"]],
  "Electrical services": [[SPEC, "a 5.0 kW photovoltaic system with inverter"]],
  "Active fire protection": [[BCA, "Smoke alarms are to be interconnected and hard wired, on both storeys of every dwelling."]],
  "Communications and security": [[SPEC, "NBN fibre to each dwelling, with a home distributor and data points"]],
  "Passive fire protection": [[BCA, "Separating walls between dwellings are to achieve FRL 60/60/60"]],
  "Interiors and finishes": [[SPEC, "Laminate kitchens with 20 mm engineered stone benchtops"]],
  "Access and egress": [[ACC, "Townhouse 1 has a step-free entry, a bedroom and an accessible bathroom at entry level"]],
};
const ANYWHERE: Said = [[SPEC, ""], [BRIEF, ""], [SEE, ""]];

const CONCURRENT = 3;
const LEAD = 700; // the Update press, then the first document is taken

/** A small seeded random, so one replay is one consistent run. */
function random(seed: number) {
  let s = seed >>> 0 || 1;
  return () => { s ^= s << 13; s ^= s >>> 17; s ^= s << 5; return (s >>> 0) / 4294967296; };
}

export function makeReplay(profile: ProfileShot, seed = Date.now()): Replay {
  const rnd = random(seed);
  const pick = <T,>(xs: T[]) => xs[Math.floor(rnd() * xs.length)];

  // The documents in the order the worker happens to take them.
  const order = DOCS.map((_, i) => i).sort(() => rnd() - 0.5);
  const docs: ReplayDoc[] = DOCS.map(d => ({ ...d, units: 6 + Math.floor(rnd() * 10) }));
  const passes: Replay["passes"] = DOCS.map(() => ({ start: 0, label: [], evidence: [] }));
  const free = Array.from({ length: CONCURRENT }, (_, i) => LEAD + i * 180);
  for (const d of order) {
    const lane = free.indexOf(Math.min(...free));
    let t = free[lane];
    passes[d].start = t;
    for (let u = 0; u < docs[d].units; u++) passes[d].label.push((t += 45 + rnd() * 80));
    t += 110;
    for (let u = 0; u < docs[d].units; u++) passes[d].evidence.push((t += 80 + rnd() * 150));
    free[lane] = t + 130;
  }
  // When a document first says something: one of its evidence passages.
  const saidIn = (d: number) => pick(passes[d].evidence);
  const firstOf = (said: Said) => said
    .map(([d, words]) => ({ d, words, at: saidIn(d) }))
    .reduce((a, b) => (b.at < a.at ? b : a));

  const times = profile.boxes.map(b => b[5]);
  const finds: Find[] = [];
  let filled = 0;
  for (const row of profile.fields) {
    const f = FIELDS.find(x => x.label === row.label);
    if (!f) continue; // a row this replay has no words for keeps the picture's own time
    const { d, words, at } = firstOf(f.said);
    times[row.boxes[0]] = at;
    times[row.boxes[1]] = at + 220;
    const phrase = f.summary && profile.summary.find(s => s.text === f.summary);
    if (phrase) phrase.boxes.forEach((i, k) => { times[i] = at + 520 + k * 90; });
    finds.push({ at, what: f.label.replace(" (as stated)", ""), excerpt: words, where: docs[d].short });
    filled++;
  }

  // Scope: each system's cells shade as passages that call for them are
  // read; its count is written with its last cell.
  for (const row of profile.scope) {
    const said = SCOPE[row.label] ?? ANYWHERE;
    const hits = row.cells.map(i => {
      const first = firstOf(said);
      times[i] = first.at;
      return first;
    });
    const last = hits.length ? Math.max(...hits.map(x => x.at)) : firstOf(ANYWHERE).at;
    for (const i of row.counts) times[i] = last + 120;
    if (hits.length === 0) continue;
    const first = hits.reduce((a, b) => (b.at < a.at ? b : a));
    if (first.words) finds.push({ at: first.at, what: row.label, excerpt: first.words, where: docs[first.d].short });
  }

  finds.sort((a, b) => a.at - b.at);
  const end = Math.max(...passes.map(p => p.evidence[p.evidence.length - 1]), ...times) + 500;
  return { shot: profile, times, docs, passes, finds, filled, end };
}

/** Each document's state at time t. */
export function docsAt(r: Replay, t: number): DocState[] {
  return r.passes.map(p => {
    const labelled = p.label.filter(x => x <= t).length;
    const evidence = p.evidence.filter(x => x <= t).length;
    const units = p.label.length;
    if (t < p.start) return { state: "queued", pass: "label", labelled: 0, evidence: 0 };
    if (evidence >= units) return { state: "done", pass: "evidence", labelled, evidence };
    return { state: "reading", pass: labelled >= units ? "evidence" : "label", labelled, evidence };
  });
}

/** The latest find at time t, as the strip's "latest find" line shows it. */
export function findAt(r: Replay, t: number): Find | null {
  let latest: Find | null = null;
  for (const f of r.finds) if (f.at <= t) latest = f;
  return latest;
}

/** How many scope cells the picture shades. */
export function scopeCells(shot: Shot): number {
  return shot.boxes.filter((b: Box) => b[6] === "pop").length;
}
