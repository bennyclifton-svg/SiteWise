import { expect, test } from "@playwright/test";

// The public front door: a signed-out visitor at "/" sees the sample project
// being built, and its one action leads to the create-account panel.

const HEADLINE = "Tenders, RFIs and claims, done by asking.";
const STEPS = ["Builds your project profile.", "Builds your cost plan.", "Marks up drawings and sends them back.", "Builds your program.", "Sets up and evaluates your tenders."];

test("a signed-out visitor sees the landing page and can start an account", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1, name: HEADLINE })).toBeVisible();
  // The opening shows chat being told what to do; a dot shows that example
  // finished. The fourth answers council on noise: one plan of two steps.
  await page.getByRole("button", { name: /^Example 4 of 19, Planning/ }).click();
  await expect(page.locator(".told-turn:not(.told-reserve) .told-card")).toContainText("2 steps ready");
  // The times the page states are the sample project's measured ones.
  await expect(page.locator(".landing-speed")).toContainText("48 documents");
  // The profile plays first, as an Update: the strip shows documents being read.
  // The stage waits until it is on screen, and the opening now fills the first
  // screen at this size, so scroll down to it as a visitor does.
  await expect(page.getByRole("tab", { name: STEPS[0] })).toHaveAttribute("aria-selected", "true");
  await expect(page.locator(".lp-strip[data-mode=rest]")).toBeVisible();
  await page.locator("#stage").scrollIntoViewIfNeeded();
  await expect(page.locator(".lp-strip[data-mode=run]")).toBeVisible({ timeout: 5000 });
  // Each step can be chosen; Pause holds the stage where it is.
  await page.getByRole("tab", { name: STEPS[4] }).click();
  await expect(page.getByRole("tab", { name: STEPS[4] })).toHaveAttribute("aria-selected", "true");
  await page.getByRole("button", { name: "Pause" }).click();
  await expect(page.getByRole("button", { name: "Play" })).toBeVisible();
  await page.getByRole("button", { name: "Start a project free" }).first().click();
  await expect(page).toHaveURL(/\/signup$/);
  await expect(page.getByRole("heading", { name: "Create your account" })).toBeVisible();
  // Back returns to the landing page; Sign in opens the sign-in panel.
  await page.goBack();
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page).toHaveURL(/\/signin$/);
  await expect(page.getByRole("heading", { name: "Sign in", exact: true })).toBeVisible();
});

test("the landing page fits a phone and reads without motion", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/welcome");
  await expect(page.getByRole("heading", { level: 1, name: HEADLINE })).toBeVisible();
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
  // With reduced motion nothing is covered and nothing moves by itself: the
  // profile shows finished, and the steps still switch the screen.
  await expect(page.locator(".shot-layer")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Pause" })).toHaveCount(0);
  // The chat opening is a still stack of finished turns, with no dots to step.
  await expect(page.locator(".told-still .told-turn")).toHaveCount(3);
  await expect(page.locator(".told-dots")).toHaveCount(0);
  await expect(page.locator(".lp-strip[data-mode=done]")).toBeVisible();
  await page.getByRole("tab", { name: STEPS[1] }).click();
  await expect(page.getByRole("tab", { name: STEPS[1] })).toHaveAttribute("aria-selected", "true");
  // The drawing shows marked up and sent: three comments, and the original unchanged.
  await page.getByRole("tab", { name: STEPS[2] }).click();
  await expect(page.locator(".lm-list li")).toHaveCount(3);
  await expect(page.locator(".lm-sent")).toContainText("unchanged");
});

test("a link from an email opens the sign-in panel, not the landing page", async ({ page }) => {
  await page.goto("/#reset=0123456789abcdef");
  await expect(page.getByRole("heading", { name: "Choose a new password" })).toBeVisible();
});

test("How it works opens from the landing page and runs under the server's policy", async ({ page }) => {
  const blocked: string[] = [];
  page.on("console", m => { if (/Content Security Policy/i.test(m.text())) blocked.push(m.text()); });
  await page.goto("/");
  await page.getByRole("link", { name: "How it works" }).click();
  await expect(page).toHaveURL(/\/how-it-works\.html$/);
  await expect(page.getByRole("heading", { level: 1, name: "How does it work?" })).toBeVisible();
  // The register is complete at rest, then replays: a sheet goes back to queued.
  await expect(page.locator("#reg li")).toHaveCount(12);
  await expect(page.locator("#reg li[data-state=queued]").first()).toBeVisible({ timeout: 5000 });
  await page.getByRole("link", { name: "What it builds" }).click();
  await expect(page.getByRole("heading", { level: 1, name: HEADLINE })).toBeVisible();
  expect(blocked).toEqual([]);
});
