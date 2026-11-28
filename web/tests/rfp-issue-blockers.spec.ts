import { expect, test, type Page } from "@playwright/test";

// The Issue band lists every item that blocks issue, and "Show first" always
// goes somewhere (owner, 28 Nov 2026: on a certifier RFP it did nothing and
// the band named only a count). Each kind of blocker is made first in turn,
// by answering the ones before it: a project fact on page one, a release
// date, the client agreement in the terms table, and a scope fact that sits
// under a closed stage of the scope table.
const origin = { Origin: "http://127.0.0.1:4173" };

/** The data-control of the element holding the focused field. */
const focusedControl = (page: Page) => page.evaluate(() => document.activeElement?.closest("[data-control]")?.getAttribute("data-control") ?? "");

test("Show first moves to and focuses each kind of blocking item", async ({ page }) => {
  const { token } = await (await page.request.post("/__e2e/invite?org=a")).json();
  await page.goto(`/#token=${token}`);
  await page.getByLabel("New project").fill("RFP issue blockers");
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await expect(page.getByRole("button", { name: "Procurement", exact: true })).toBeVisible();
  const project = new URL(page.url()).pathname.split("/").pop()!;
  const profile = await (await page.request.get(`/api/projects/${project}/profile`)).json();
  for (const [key, value] of [["hdr.work_type", "new"], ["hdr.cond.planning", "da"], ["hdr.cond.procurement_route", "traditional"]]) {
    const r = await page.request.put(`/api/projects/${project}/profile/${key}`, { headers: origin, data: { part_id: profile.parts[0].id, value } });
    expect(r.ok(), `${key}: ${await r.text()}`).toBeTruthy();
  }
  const pkg = await page.request.post(`/api/projects/${project}/packages`, { headers: origin, data: { kind: "services", title: "Certifier", discipline_id: "consultant.certifier" } });
  expect(pkg.ok(), await pkg.text()).toBeTruthy();
  await page.getByRole("button", { name: "Procurement", exact: true }).click();
  await page.getByRole("button", { name: "Create RFP for Certifier", exact: true }).click();
  await expect(page.getByRole("button", { name: "Update", exact: true })).toBeVisible();

  const issue = page.getByRole("region", { name: "Finalise", exact: true });
  const status = issue.locator(".rfp-status");
  const list = issue.getByRole("list", { name: "Blocks issue" });
  const first = async () => (await list.locator("li").first().getAttribute("data-check")) ?? "";
  const count = async () => Number((await status.textContent())?.match(/^(\d+)/)?.[1] ?? 0);
  const showFirst = () => status.getByRole("button", { name: "Show first", exact: true }).click();

  // Every blocking item is listed by name, with an action.
  const n = await count();
  expect(n).toBeGreaterThan(0);
  await expect(list.locator("li")).toHaveCount(n);
  for (let i = 0; i < n; i++) await expect(list.locator("li").nth(i).getByRole("button")).toHaveCount(1);

  // 1. A project fact: the site address, edited where it prints on page one.
  expect(await first()).toBe("slot:project:intro");
  await showFirst();
  await expect.poll(() => focusedControl(page)).toBe("fact:address");
  // Typed into the field itself: a draft refresh may re-render it.
  const addressField = page.locator('.rfp-page-one [data-control="fact:address"] input');
  await addressField.fill("27 Corella Rise, Denistone NSW 2114");
  await addressField.press("Enter");
  await expect(list.locator('li[data-check="slot:project:intro"]')).toHaveCount(0);

  // 2. An issue field: the release date, in the Issue section itself.
  expect(await first()).toBe("fields");
  await showFirst();
  await expect.poll(() => focusedControl(page)).toBe("field:issued");
  const released = page.getByRole("group", { name: "Proposal dates" }).getByLabel("Release date", { exact: true });
  await released.fill("2026-11-28");
  await Promise.all([page.waitForResponse(r => r.request().method() === "PUT" && decodeURIComponent(r.url()).includes("/settings/field:issued")), released.blur()]);
  await expect(list.locator('li[data-check="fields"]')).toHaveCount(0);

  // 3. A terms field: the client agreement's row in the terms table.
  expect(await first()).toBe("terms");
  await showFirst();
  await expect.poll(() => focusedControl(page)).toBe("field:agreement");
  const before = await count();
  // The agreement is named by choosing repository documents; this project
  // has none, so name it through the same setting.
  const id = (await (await page.request.get(`/api/projects/${project}/reports`)).json()).find((r: { kind: string }) => r.kind === "rfp").id;
  const view = await (await page.request.get(`/api/reports/${id}`)).json();
  const named = await page.request.put(`/api/reports/${id}/settings/field%3Aagreement`, { headers: origin, data: { value: "AS 4122 client agreement", version: view.draft.version } });
  expect(named.ok(), await named.text()).toBeTruthy();
  await page.getByRole("button", { name: "Update", exact: true }).click();
  await expect.poll(count).toBeLessThan(before);

  // Another page-one fact, the client, waits in this project; answer it the same way.
  expect(await first()).toBe("details");
  await showFirst();
  await expect.poll(() => focusedControl(page)).toBe("fact:client");
  // Typed into the field itself: a draft refresh may re-render it.
  const clientField = page.locator('.rfp-page-one [data-control="fact:client"] input');
  await clientField.fill("Dan and Mai Nguyen");
  await clientField.press("Enter");
  await expect(list.locator('li[data-check="details"]')).toHaveCount(0);

  // 4. A scope fact under a closed stage: the stage opens, the question's
  //    Scope basis opens, and its Yes/No answer has focus.
  const scopeFact = await first();
  expect(scopeFact).toMatch(/^fact:flag\.bca_/);
  await expect(page.locator(`[data-control="${scopeFact}"]`)).toHaveCount(0);
  await showFirst();
  await expect.poll(() => focusedControl(page)).toBe(scopeFact);
  const row = page.locator(`[data-control="${scopeFact}"]`).first();
  await expect(row).toBeVisible();
  const left = await count();
  await row.locator('input[value="no"]').check({ force: true });
  await expect.poll(count).toBe(left - 1);
  await expect(list.locator(`li[data-check="${scopeFact}"]`)).toHaveCount(0);
});
