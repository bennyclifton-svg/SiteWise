import { expect, type Page } from "@playwright/test";

/** Shows the open document's filing. It sits beside the page on a wide pane,
 * takes the page's place on a narrow one (closed until asked for), and is
 * shown outright for a file with no preview. Filing is in the viewer's
 * three dots. */
export async function showFiling(page: Page) {
  const filing = page.locator(".document-workspace .document-filing");
  await expect(page.locator(".document-workspace")).toBeVisible();
  if ((await filing.count()) === 0) await toggleFiling(page);
  await expect(filing).toBeVisible();
}

/** Opens or shuts the open document's filing from its three dots. */
export async function toggleFiling(page: Page) {
  await page.locator(".document-workspace").getByRole("button", { name: /^Document actions/ }).click();
  await page.getByRole("menuitemcheckbox", { name: /^Filing/ }).click();
}

/** Leaves the open document by the close cross at the head of its viewer. */
export async function closeDocument(page: Page) {
  await page.locator(".document-workspace").getByRole("button", { name: "Close", exact: true }).click();
}
