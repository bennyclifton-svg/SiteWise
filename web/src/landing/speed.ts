// The times the landing page states. Each was measured on the Seven Hills
// sample project and is recorded, with how it was taken, in
// docs/evidence/2026-12-03-landing-speed.md. Change a figure here only with a
// new measurement written there: the page states no time that was not measured.

export const SPEED = {
  /** Documents in the sample's folder, dropped at once (six in flight). */
  folderDocs: 48,
  /** First upload to the last of the 48 reading filed. */
  folderMs: 2020,
  /** One document, upload to filed: the median of 16. */
  fileMs: 230,
  /** A profile Update over the 48 documents, press to finished. */
  updateMs: 20999,
  /** Opening each screen: the server's reply, median of 20. */
  costMs: 6,
  programMs: 6,
  tenderMs: 27,
  /** "Brief me": Go's answer, no model call, median of 10. */
  briefMs: 78,
  /** The builder's tender turn: one message to the Release card, one run. */
  tenderTurnMs: 2471,
};

/** 2020 -> "2.0 s", 20999 -> "21 s", 27 -> "27 ms". */
export function took(ms: number): string {
  if (ms < 1000) return `${ms} ms`;
  const s = ms / 1000;
  return s < 10 ? `${s.toFixed(1)} s` : `${Math.round(s)} s`;
}
