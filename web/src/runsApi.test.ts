import { afterEach, expect, test, vi } from "vitest";
import { ApiError } from "./api";
import { runsApi, tailoringRun, type WorkRun } from "./runsApi";

const run = (over: Partial<WorkRun> = {}): WorkRun => ({ id: "run1", kind: "rfp_tailor", title: "Tailor RFP", status: "queued", created_at: "2026-12-08T00:00:00Z", subject: { report: "r1" }, ...over });
const answer = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

afterEach(() => vi.unstubAllGlobals());

test("Tailor posts one rfp_tailor run for the report", async () => {
  const fetch = vi.fn(async () => answer(202, { run: run() }));
  vi.stubGlobal("fetch", fetch);
  const out = await runsApi.tailor("p1", "r1");
  expect(out).toEqual({ run: run(), started: true });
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
