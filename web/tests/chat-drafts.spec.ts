import { expect, test, type Page } from "@playwright/test";
import { A4, makePdf } from "./pdfFixture";
import { freshOwner, headers, modelSwitch } from "./tender-helpers";

// Chat, drafts and the report (docs/plans/2026-12-05-document-comments.md,
// section 9), against the stand-in model in web/tests/e2eserver/chat.go:
// Ask SiteWise… writes its words in the strip, selected; Draft on a reply
// box and on Send's note asks chat, which writes the words back in. With
// the model off none of them is shown.
test.use({ channel: "chromium" });

async function newProject(page: Page, name: string): Promise<string> {
  const created = await page.request.post("/api/projects", { headers, data: { name } });
  expect(created.ok()).toBeTruthy();
  return (await created.json()).id as string;
}

async function drop(page: Page, name: string, bytes: Buffer): Promise<string> {
  const dataTransfer = await page.evaluateHandle(({ name, b64 }) => {
    const dt = new DataTransfer();
    dt.items.add(new File([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], name, { type: "application/pdf" }));
    return dt;
  }, { name, b64: bytes.toString("base64") });
  await page.dispatchEvent("main", "dragenter", { dataTransfer });
  await page.dispatchEvent("main", "drop", { dataTransfer });
  const row = page.locator(`tbody.reg-doc[data-filename="${name}"]`);
  await expect(row).toHaveAttribute("id", /^doc-/);
  return (await row.getAttribute("id"))!.slice(4);
}

async function addRFI(page: Page, project: string) {
  const add = await page.request.post(`/api/projects/${project}/ops`, { headers, data: { area: "delivery", ops: [
    { op: "delivery.add", fields: { kind: "rfi", title: "Footing depth at the rear wall", raised_on: "2026-11-20", question: "Confirm the footing depth to the rear wall." } }] } });
  expect(add.ok(), await add.text()).toBeTruthy();
}

async function openRFI(page: Page) {
  await page.getByRole("group", { name: "Project views" }).getByRole("button", { name: "Correspondence", exact: true }).click();
  await page.getByRole("tablist", { name: "Correspondence" }).getByRole("tab", { name: "Register" }).click();
  await page.locator(".register-list tr", { hasText: "Footing depth" }).locator('td[data-field="title"]').click();
  const sheet = page.locator(".register-sheet");
  await expect(sheet.getByRole("textbox", { name: "Reply", exact: true })).toBeVisible();
  return sheet;
}

async function comment(page: Page, project: string, doc: string) {
  // Drawn on the page: a general comment is not sent, so Send would have nothing to carry.
  const body = "Show the setback to the boundary.";
  const shape = { tip: null, at: [100, 100], lines: [body], size: 10, width: 1, page_w: A4.width, page_h: A4.height };
  const made = await page.request.post(`/api/projects/${project}/documents/${doc}/marks`, { headers, data: { kind: "comment", page: 1, body, shape } });
  expect(made.ok(), await made.text()).toBeTruthy();
}

const chatInput = (page: Page) => page.getByRole("region", { name: "Chat", exact: true }).locator("#chat-input");

async function sheetFiled(page: Page, project: string, name: string): Promise<string> {
  const doc = await drop(page, name, makePdf([{ ...A4, text: "A-101 Ground floor plan" }]));
  await expect.poll(async () => {
    const list = await (await page.request.get(`/api/projects/${project}/documents`)).json() as { documents?: { id: string; status: string }[] } | { id: string; status: string }[];
    const docs = Array.isArray(list) ? list : list.documents ?? [];
    return docs.find(d => d.id === doc)?.status;
  }, { timeout: 15_000 }).toBe("filed");
  return doc;
}

test("Ask SiteWise… writes the words in the strip, selected, from the documents menu and the viewer", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  await freshOwner(page, "chat-drafts-ask");
  await modelSwitch(page, true);
  const project = await newProject(page, "Ask about a sheet");
  await page.goto(`/projects/${project}`);
  await sheetFiled(page, project, "plan.pdf");
  await page.reload();

  const row = page.locator('tbody.reg-doc[data-filename="plan.pdf"]');
  await row.locator("td.reg-no").click({ button: "right" });
  const items = page.getByRole("menuitem");
  await expect(items.nth(0)).toHaveText("Open");
  await expect(items.nth(1)).toHaveText("Ask SiteWise…");
  await items.nth(1).click();
  await expect(page.getByRole("region", { name: "Document viewer" })).toBeVisible();
  const input = chatInput(page);
  await expect(input).toHaveValue("Summarise this document.");
  await expect(input).toBeFocused();
  expect(await input.evaluate((el: HTMLInputElement) => [el.selectionStart, el.selectionEnd])).toEqual([0, "Summarise this document.".length]);
  // Nothing was sent: the PM sends it, or types over it.
  await expect(page.locator(".chat-turn")).toHaveCount(0);

  // The viewer's three dots carry it first.
  await input.fill("");
  // The open strip lies over the page; the PM collapses it to reach the viewer.
  await page.getByRole("button", { name: "Collapse chat" }).click();
  const viewer = page.getByRole("region", { name: "Document viewer" });
  await viewer.getByRole("button", { name: "Document actions" }).click();
  await page.getByRole("menuitem", { name: "Ask SiteWise…" }).click();
  await expect(input).toHaveValue("Summarise this document.");
});

test("with the model off, Ask SiteWise… and both Draft links are not shown", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  await freshOwner(page, "chat-drafts-off");
  await modelSwitch(page, false);
  const project = await newProject(page, "No model");
  await addRFI(page, project);
  await page.goto(`/projects/${project}`);
  const doc = await sheetFiled(page, project, "plan.pdf");
  await comment(page, project, doc);
  await page.reload();
  await expect(chatInput(page)).toBeDisabled();

  await page.locator('tbody.reg-doc[data-filename="plan.pdf"] td.reg-no').click({ button: "right" });
  await expect(page.getByRole("menuitem", { name: "Open" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Ask SiteWise…" })).toHaveCount(0);
  await page.keyboard.press("Escape");

  await page.locator('tbody.reg-doc[data-filename="plan.pdf"] td.reg-no').dblclick();
  const viewer = page.getByRole("region", { name: "Document viewer" });
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  await viewer.getByRole("complementary", { name: "Comments" }).getByRole("button", { name: "Send comments…" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("checkbox", { name: "With my comments" })).toBeChecked();
  await expect(dialog.getByRole("button", { name: "Draft", exact: true })).toHaveCount(0);
  await dialog.getByRole("button", { name: "Discard" }).click();

  const sheet = await openRFI(page);
  await expect(sheet.getByRole("button", { name: "Draft", exact: true })).toHaveCount(0);
});

test("Draft on an RFI writes chat's reply in the box; the PM records it", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  await freshOwner(page, "chat-drafts-reply");
  await modelSwitch(page, true);
  const project = await newProject(page, "Draft a reply");
  await addRFI(page, project);
  await page.goto(`/projects/${project}`);
  const sheet = await openRFI(page);
  const box = sheet.getByRole("textbox", { name: "Reply", exact: true });
  // The reply's own Describe bar (an unsent RFI also has one for its question).
  const draft = sheet.getByRole("group", { name: /^Describe the reply to/ }).getByRole("button", { name: "Draft", exact: true });
  await expect(draft).toBeVisible();
  await sheet.locator(".register-reply").screenshot({ path: "test-results/chat-drafts-reply-box.png" });

  await draft.click();
  await expect(box).toHaveValue("The documents we hold do not answer this yet; we will confirm.");
  // The words are in the box, and nothing was recorded.
  const view = await (await page.request.get(`/api/projects/${project}/delivery`)).json() as { items: { title: string; messages?: unknown[] }[] };
  expect(view.items.find(i => i.title.startsWith("Footing depth"))?.messages ?? []).toHaveLength(0);
  // The turn only moved the screen, so chat folded back over the box it
  // filled; the conversation keeps the turn (6 December 2026).
  await expect(page.locator(".chat-turn")).toHaveCount(0);
  await page.getByRole("button", { name: "Expand chat" }).click();
  await expect(page.locator(".chat-turn").last()).toContainText("Draft a reply to RFI-001");
});

test("Draft at Send's note writes the cover note and keeps what the PM typed", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  await freshOwner(page, "chat-drafts-note");
  await modelSwitch(page, true);
  const project = await newProject(page, "Draft a cover note");
  await page.goto(`/projects/${project}`);
  const doc = await sheetFiled(page, project, "plan.pdf");
  await comment(page, project, doc);
  await page.reload();
  await page.locator('tbody.reg-doc[data-filename="plan.pdf"] td.reg-no').dblclick();
  const viewer = page.getByRole("region", { name: "Document viewer" });
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  await viewer.getByRole("complementary", { name: "Comments" }).getByRole("button", { name: "Send comments…" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("checkbox", { name: "With my comments" })).toBeChecked();
  await dialog.getByLabel("To", { exact: true }).fill("Eng Smith <eng@consult.test>");
  const draft = dialog.getByRole("button", { name: "Draft", exact: true });
  await expect(draft).toBeVisible();
  await dialog.screenshot({ path: "test-results/chat-drafts-send-dialog.png" });

  await draft.click();
  await expect(dialog.getByLabel("Message", { exact: true })).toHaveValue("Please see my comments marked on the attached sheets.");
  await expect(dialog.getByLabel("To", { exact: true })).toHaveValue("Eng Smith <eng@consult.test>");
  await expect(dialog.getByRole("checkbox", { name: "With my comments" })).toBeChecked();
  await expect(dialog.locator(".send-docs li")).toHaveCount(1);
  const sent = (await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? [];
  expect(sent.some((m: { to: string[] }) => m.to.includes("eng@consult.test"))).toBeFalsy();
});
