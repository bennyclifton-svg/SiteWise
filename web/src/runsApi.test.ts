import { afterEach, expect, test, vi } from "vitest";
import { ApiError } from "./api";
import { latestRun, refusalWords, runsApi, tailoringRun, type WorkRun } from "./runsApi";

const run = (over: Partial<WorkRun> = {}): WorkRun => ({ id: "run1", kind: "rfp_tailor", title: "Tailor RFP", status: "queued", created_at: "2026-12-08T00:00:00Z", subject: { report: "r1" }, ...over });
const answer = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

afterEach(() => vi.unstubAllGlobals());

test("Tailor posts one rfp_tailor run for the report", async () => {
  const fetch = vi.fn(async () => answer(202, { run: run() }));
  vi.stubGlobal("fetch", fetch);
  const out = await runsApi.tailor("p1", "r1");
  expect(out).toEqual({ run: run(), started: true, note: "" });
  expect(fetch).toHaveBeenCalledTimes(1);
  const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
  expect(url).toBe("/api/projects/p1/runs");
  expect(init.method).toBe("POST");
  expect(JSON.parse(String(init.body))).toEqual({ kind: "rfp_tailor", subject: { report: "r1" } });
});

test("a run already live answers 409 with that run, not an error", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => answer(409, { run: run({ status: "running" }) })));
  const out = await runsApi.tailor("p1", "r1");
  expect(out.started).toBe(false);
  expect(out.run.status).toBe("running");
});

test("any other refusal is still an error", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => answer(409, { error: "model_off" })));
  await expect(runsApi.tailor("p1", "r1")).rejects.toBeInstanceOf(ApiError);
  vi.stubGlobal("fetch", vi.fn(async () => answer(403, { error: "model_off" })));
  await expect(runsApi.tailor("p1", "r1")).rejects.toMatchObject({ status: 403 });
});

test("the list reads runs, and only a live tailoring run of this report shows", async () => {
  const runs = [run({ id: "a", status: "done" }), run({ id: "b", subject: { report: "r2" } }), run({ id: "c", kind: "other" }), run({ id: "d", status: "running" })];
  vi.stubGlobal("fetch", vi.fn(async () => answer(200, { runs })));
  const listed = await runsApi.list("p1");
  expect(listed).toHaveLength(4);
  expect(tailoringRun(listed, "r1")?.id).toBe("d");
  expect(tailoringRun(listed, "r3")).toBeUndefined();
});

test("a run refused over the month's limit is not started, and carries SiteWise's words", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => answer(202, { run: run({ status: "refused", note: "Background work has reached this month's limit." }) })));
  const out = await runsApi.tailor("p1", "r1");
  expect(out.started).toBe(false);
  expect(out.note).toBe("Background work has reached this month's limit.");
});

test("a refusal's own words are read from its body", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => answer(409, { error: "The model is switched off for your organisation." })));
  const err = await runsApi.respond("p1", { message: "m1" }).catch((e: unknown) => e);
  expect(refusalWords(err)).toBe("The model is switched off for your organisation.");
  expect(refusalWords(new Error("x"))).toBe("");
});

test("Prepare a response posts one respond run for its subject", async () => {
  const fetch = vi.fn(async () => answer(202, { run: run({ kind: "respond", subject: { message: "m1" } }) }));
  vi.stubGlobal("fetch", fetch);
  const out = await runsApi.respond("p1", { message: "m1" });
  expect(out.started).toBe(true);
  const [, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
  expect(JSON.parse(String(init.body))).toEqual({ kind: "respond", subject: { message: "m1" } });
  const runs = [run({ id: "x", kind: "respond", status: "done", subject: { message: "m1" } }), run({ id: "y", kind: "respond", subject: { item: "i1" } })];
  expect(latestRun(runs, "respond", { message: "m1" })?.id).toBe("x");
  expect(latestRun(runs, "respond", { item: "i2" })).toBeUndefined();
});
