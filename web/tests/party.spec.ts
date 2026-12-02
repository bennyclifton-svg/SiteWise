import { expect, test, type Page } from "@playwright/test";

// A person from outside the host organisation: the emailed link opens one
// item to read; Reply mails a sign-in link to the same address; signed in,
// they see what is addressed to them, answer it and lodge an item of their
// own. The host sees each step on the item. Synthetic project; no Jev, no
// model; the mail is kept by the test server, never sent.

const sheet = (page: Page) => page.locator(".register-sheet");
const mail = async (page: Page, to: string) => (await (await page.request.get(`/__e2e/account-mail?to=${encodeURIComponent(to)}`)).json()).body as string;

test("an outside address opens its item from the link, signs in from a second link, answers and lodges a claim", async ({ page, browser }) => {
  await page.setViewportSize({ width: 1650, height: 920 });
  const bob = `bob-${Date.now()}@builder.e2e.test`;
  const { token } = await (await page.request.post("/__e2e/invite?org=a")).json();
  await page.goto(`/#token=${token}`);
  await page.getByLabel("New project").fill("Synthetic parties");
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await page.waitForURL(/\/projects\/[0-9a-f-]{36}$/);
  const project = new URL(page.url()).pathname.split("/").pop() as string;
  await page.getByRole("group", { name: "Project views" }).getByRole("button", { name: "Correspondence" }).click();

  // The host writes a letter to Bob and lodges it.
  await page.getByLabel("Add as").selectOption("letter");
  await page.getByLabel("Direction").selectOption("out");
  await page.getByLabel("Write a letter").fill("Hoarding licence");
  await page.getByLabel("Write a letter").press("Enter");
  await page.locator(".register-list tr", { hasText: "Hoarding licence" }).locator('td[data-field="title"]').click();
  const s = sheet(page);
  await s.getByLabel("Letter", { exact: true }).fill("Please confirm the hoarding licence is in place.");
  await s.getByLabel("Letter", { exact: true }).blur();
  await expect.poll(async () => (await (await page.request.get(`/api/projects/${project}/delivery`)).json()).items[0].details.body).toContain("hoarding licence");
  await s.getByLabel("Addressed to").fill(bob);
  await s.getByLabel("Responder").fill(bob);
  await s.getByRole("button", { name: "Lodge and notify" }).click();
  await expect(s).toContainText("not opened yet");
  const notice = await mail(page, bob);
  expect(notice).toContain("LTR-1");
  expect(notice).not.toContain("hoarding licence is in place");
  const link = notice.match(/\/p#t=[0-9a-f]{64}/)![0];

  // Bob, in his own browser: the link opens the one item, to read.
  const bobContext = await browser.newContext();
  const b = await bobContext.newPage();
  await b.goto(link);
  await expect(b.getByRole("heading", { name: "LTR-1 Hoarding licence" })).toBeVisible();
  await expect(b.locator("main")).toContainText("Please confirm the hoarding licence is in place.");
  expect(b.url()).not.toContain("#t=");
  await b.getByRole("button", { name: "Reply" }).click();
  await expect(b.locator("main")).toContainText(`A sign-in link is on its way to ${bob}`);
  const signin = (await mail(page, bob)).match(/\/p#s=[0-9a-f]{64}/)![0];

  // The sign-in link: the terms once, then his own list.
  await b.goto(signin);
  await expect(b.getByRole("button", { name: "Continue" })).toBeDisabled();
  await b.getByRole("checkbox").check();
  await b.getByRole("button", { name: "Continue" }).click();
  await b.waitForURL(/\/party\/[0-9a-f-]{36}\/[0-9a-f-]{36}$/);
  await expect(b.getByRole("heading", { name: "LTR-1 Hoarding licence" })).toBeVisible();
  // He is the responder: his answer decides the letter.
  await b.getByLabel("Answered").check();
  await b.getByRole("textbox", { name: "Reply" }).fill("The licence is in place until March.");
  await b.getByRole("button", { name: "Send result" }).click();
  await expect(b.locator("main")).toContainText("Sent. It is on the item's record.");
  await expect(b.locator(".register-message")).toContainText("The licence is in place until March.");

  // His list: nothing waiting now. He lodges an EOT claim.
  await b.goto(`/party/${project}`);
  await expect(b.getByRole("heading", { name: "Nothing is waiting on you" })).toBeVisible();
  await b.getByRole("button", { name: "Lodge an item" }).click();
  await b.getByLabel("Type").selectOption("eot_claim");
  await b.getByLabel("Subject").fill("Rain, week 49");
  await b.getByLabel("Words").fill("Rain stopped the pour.");
  await b.getByLabel("Days claimed").fill("3");
  await b.getByRole("button", { name: "Lodge", exact: true }).click();
  await expect(b.getByRole("heading", { name: "EOT-1 Rain, week 49" })).toBeVisible();
  await expect(b.locator("main")).toContainText("Received");
  // The host's workbench is not his: its routes answer as if nothing is there.
  expect((await b.request.get(`/api/projects/${project}/delivery`)).status()).toBe(404);

  // The host sees the answer and the claim, both from Bob.
  await page.reload();
  await page.getByRole("group", { name: "Project views" }).getByRole("button", { name: "Correspondence" }).click();
  await expect(page.locator(".register-list tr", { hasText: "Rain, week 49" }).locator("th")).toHaveText("EOT-1");
  await expect(page.locator(".register-list tr", { hasText: "Hoarding licence" }).locator('td[data-field="status"]')).toContainText("Answered");
  await page.locator(".register-list tr", { hasText: "Rain, week 49" }).locator('td[data-field="title"]').click();
  await expect(sheet(page)).toContainText("Raised by");
  await expect(sheet(page)).toContainText(bob);
  await bobContext.close();
});
