import { expect, test } from "@playwright/test";
import { freshOwner, headers, modelSwitch } from "./tender-helpers";

// The Projects page's strip (plan 2026-12-02, Slice 4): an instruction that
// names its project first opens that project and is sent to its chat as if
// typed there. "Brief me" is Go's on both sides; no model answers here.

test("\"Hand-off: brief me\" on the Projects page opens the project and briefs it there", async ({ page }) => {
  await freshOwner(page, "chat-brief");
  await modelSwitch(page, true);
  const created = await page.request.post("/api/projects", { headers, data: { name: "Hand-off" } });
  const id = (await created.json()).id as string;
  const sent: Record<string, unknown>[] = [];
  page.on("request", r => { if (r.method() === "POST" && r.url().endsWith(`/projects/${id}/chat`)) sent.push(r.postDataJSON()); });

  await page.goto("/");
  const strip = page.getByRole("region", { name: "Chat" });
  const input = strip.getByRole("textbox", { name: "Ask what needs you, or open a project by name" });
  await input.fill("brief me");
  await input.press("Enter");
  await expect(strip).toContainText("Nothing is owed today on any project.");

  await input.fill("Hand-off: brief me");
  await input.press("Enter");
  await expect(page).toHaveURL(new RegExp(`/projects/${id}`));
  const chat = page.getByRole("region", { name: "Chat" });
  await expect(chat.locator(".chat-turn").last()).toContainText("Nothing is owed today.");
  expect(sent[0]).toMatchObject({ text: "brief me" });
});
