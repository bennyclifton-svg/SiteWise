import { expect, test, type Locator, type Page } from "@playwright/test";
import { A1, A4, makePdf } from "./pdfFixture";

// Sending comments (docs/plans/2026-12-05-document-comments.md, section 8):
// draw a comment, Send comments…, the dialog's one extra group, the send,
// then the fold with the comments locked and the link to the message.
// The e2e server's outbox is a stand-in sink.
test.use({ channel: "chromium" });

async function newProject(page: Page, name: string): Promise<string> {
  const { token } = (await (await page.request.post("/__e2e/invite?org=a")).json()) as { token: string };
  await page.goto(`/#token=${token}`);
  // A free account sends after a week (review MEDIUM-3).
  await page.request.post("/__e2e/age-accounts");
  await page.getByLabel("New project").fill(name);
  await page.getByRole("button", { name: "Create project", exact: true }).click();
  await expect(page.getByRole("heading", { name, exact: true })).toBeVisible();
  return new URL(page.url()).pathname.split("/").pop()!;
}

async function drop(page: Page, files: { name: string; bytes: Buffer }[]) {
  const dataTransfer = await page.evaluateHandle(list => {
    const dt = new DataTransfer();
    for (const { name, b64 } of list) dt.items.add(new File([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], name, { type: "application/pdf" }));
    return dt;
  }, files.map(f => ({ name: f.name, b64: f.bytes.toString("base64") })));
  await page.dispatchEvent("main", "dragenter", { dataTransfer });
  await page.dispatchEvent("main", "drop", { dataTransfer });
  for (const f of files) await expect(page.locator(`tbody.reg-doc[data-filename="${f.name}"]`)).toHaveAttribute("id", /^doc-/);
}

async function at(layer: Locator, fx: number, fy: number) {
  const box = (await layer.boundingBox())!;
  return { x: box.x + box.width * fx, y: box.y + box.height * fy };
}

async function drag(page: Page, from: { x: number; y: number }, to: { x: number; y: number }) {
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.mouse.move((from.x + to.x) / 2, (from.y + to.y) / 2, { steps: 4 });
  await page.mouse.move(to.x, to.y, { steps: 4 });
  await page.mouse.up();
}

test("draw a comment, Send comments…, send with a tracked reply, then the fold and the message", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const project = await newProject(page, "Comments go out");
  await drop(page, [
    { name: "sheet.pdf", bytes: makePdf([{ ...A1, text: "A-101 Ground floor plan", grid: 40 }]) },
    { name: "notes.pdf", bytes: makePdf([{ ...A4, text: "Site notes" }]) },
  ]);
  const doc = (await page.locator('tbody.reg-doc[data-filename="sheet.pdf"]').getAttribute("id"))!.slice(4);
  await page.locator('tbody.reg-doc[data-filename="sheet.pdf"] td.reg-no').dblclick();
  const viewer = page.getByRole("region", { name: "Document viewer" });
  const layer = viewer.locator('.marks-layer[data-page="1"]');
  await expect(layer).toBeAttached();

  // A comment on the sheet.
  await viewer.locator("header").getByRole("button", { name: /^Comment/ }).click();
  await drag(page, await at(layer, 0.3, 0.4), await at(layer, 0.45, 0.25));
  await expect(viewer.getByRole("textbox", { name: "Comment", exact: true })).toBeFocused();
  await page.keyboard.type("Check the fall to the outlet");
  const made = page.waitForResponse(r => r.url().includes("/marks") && r.request().method() === "POST" && r.ok());
  await page.keyboard.press("Enter");
  await made;
  const column = viewer.getByRole("complementary", { name: "Comments" });
  await expect(column.locator(".comment-row")).toHaveCount(1);

  // Send comments… opens Send with the group: comments ticked, the
  // commented sheets only, no tracking until the PM asks.
  await column.getByRole("button", { name: "Send comments…" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: "New message" })).toBeVisible();
  const withComments = dialog.getByRole("checkbox", { name: "With my comments" });
  await expect(withComments).toBeChecked();
  await expect(dialog.getByRole("radio", { name: "Commented sheets only" })).toBeChecked();
  await expect(dialog.getByRole("radio", { name: "Entire pack" })).not.toBeChecked();
  const track = dialog.getByRole("checkbox", { name: "Track a reply in the Register" });
  await expect(track).not.toBeChecked();
  await expect(dialog.locator(".send-docs li")).toContainText("1 comment");
  await dialog.getByLabel("Message", { exact: true }).fill("Please see my comment on the fall.");
  await dialog.getByLabel("To", { exact: true }).fill("Eng Smith <eng@consult.test>");
  await dialog.getByLabel("Subject").fill("Comments on A-101");
  await track.check();
  await page.screenshot({ path: "test-results/comments-send-dialog.png" });
  await dialog.screenshot({ path: "test-results/comments-send-dialog-only.png" });

  const sentReply = page.waitForResponse(r => r.url().endsWith(`/projects/${project}/transmittals`) && r.request().method() === "POST");
  await dialog.getByRole("button", { name: "Send", exact: true }).click();
  const reply = await sentReply;
  expect(reply.status()).toBe(202);
  const body = (await reply.json()) as { id: string; number: number; letter?: string; letter_error?: string };
  expect(body.letter).toBeTruthy();
  expect(body.letter_error).toBeFalsy();
  await expect(dialog).toHaveCount(0);
  await expect.poll(async () => ((await (await page.request.get("/__e2e/mail-sent")).json()).sent ?? [])
    .some((m: { subject: string; to: string[] }) => m.subject.includes("Comments on A-101") && m.to.includes("eng@consult.test")), { timeout: 10_000 }).toBeTruthy();

  // The record: one part is the copy, not the filed document, and the
  // marks carry the message.
  const record = await (await page.request.get(`/api/projects/${project}/mail/${body.id}`)).json() as { parts: { filename: string; document_id?: string }[] };
  const copy = record.parts.find(p => p.filename.endsWith(" - comments.pdf"));
  expect(copy).toBeTruthy();
  expect(copy!.document_id ?? "").toBe("");
  const marks = (await (await page.request.get(`/api/projects/${project}/documents/${doc}/marks`)).json()).marks as { sent_message_id?: string; sent_number?: number }[];
  expect(marks.every(m => m.sent_message_id === body.id && m.sent_number === body.number)).toBeTruthy();
  // The letter that tracks the reply is on the Register, out, linked to the message.
  const register = await (await page.request.get(`/api/projects/${project}/delivery`)).json() as { items: { id: string; kind: string; title: string }[] };
  expect(register.items.filter(i => i.kind === "letter").map(i => i.title)).toEqual(["Comments on A-101"]);

  // The column: the send folded to one line, Send comments… gone.
  const fold = column.getByRole("button", { name: /^Sent \d{1,2} \w{3} \d{4} · TR-001 · 1 comment$/ });
  await expect(fold).toBeVisible();
  await expect(fold).toHaveAttribute("aria-expanded", "false");
  await expect(column.getByRole("button", { name: "Send comments…" })).toHaveCount(0);
  await expect(column.locator(".comment-row")).toHaveCount(0);
  await fold.click();
  await expect(fold).toHaveAttribute("aria-expanded", "true");
  const row = column.locator(".comment-row");
  await expect(row).toContainText("Check the fall to the outlet");
  await expect(row.locator(".comment-lock")).toHaveCount(1);
  await expect(column.getByRole("button", { name: "Delete comment" })).toHaveCount(0);
  await page.screenshot({ path: "test-results/comments-send-fold.png" });

  // The link opens the message in Correspondence › Messages, with the copy on it.
  await column.getByRole("button", { name: "Open TR-001 in Messages" }).click();
  await expect(viewer).toHaveCount(0);
  const conversation = page.getByRole("region", { name: "Conversation: Comments on A-101" });
  await expect(conversation).toBeVisible({ timeout: 10_000 });
  await expect(conversation).toContainText(copy!.filename);
});
