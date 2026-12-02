import { expect, test, type Page } from "@playwright/test";
import { freshOwner, headers, modelSwitch } from "./tender-helpers";

// Voice in the chat strip (plan 2026-12-02, Slice 3), with the browser's
// recogniser and speech stubbed: nothing is heard or said for real. The
// stand-in model is web/tests/e2eserver/chat.go.

async function stubSpeech(page: Page, heard: string[]) {
  await page.addInitScript((said: string[]) => {
    const w = window as unknown as Record<string, unknown>;
    const log = { starts: 0, langs: [] as string[], spoken: [] as string[] };
    w.__voice = log;
    const results = (list: [string, boolean, number?][]) =>
      Object.assign(list.map(([t, f, c]) => Object.assign([{ transcript: t, confidence: c ?? 0 }], { isFinal: f })), {});
    class FakeRecognition {
      lang = ""; continuous = false; interimResults = false; maxAlternatives = 1;
      onresult: ((e: unknown) => void) | null = null; onerror: ((e: unknown) => void) | null = null; onend: (() => void) | null = null;
      onsoundstart: (() => void) | null = null; onsoundend: (() => void) | null = null;
      private dead = false;
      start() {
        const [words, sure] = (said[log.starts++] ?? "").split("|");
        log.langs.push(this.lang);
        const later = (ms: number, f: () => void) => setTimeout(() => { if (!this.dead) f(); }, ms);
        if (!words) return; // nothing said: the reopened mic closes by itself
        later(80, () => { this.onsoundstart?.(); this.onresult?.({ resultIndex: 0, results: results([[words.split(" ").slice(0, 2).join(" "), false]]) }); });
        later(200, () => this.onresult?.({ resultIndex: 0, results: results([[words, true, sure ? Number(sure) : 0.94]]) }));
        later(260, () => { this.onsoundend?.(); this.end(); });
      }
      private end() { if (this.dead) return; this.dead = true; this.onend?.(); }
      stop() { setTimeout(() => this.end(), 10); }
      abort() { setTimeout(() => this.end(), 10); }
    }
    w.SpeechRecognition = FakeRecognition;
    w.webkitSpeechRecognition = FakeRecognition;
    Object.defineProperty(window, "speechSynthesis", {
      configurable: true,
      value: {
        speak(u: { text: string; onend?: () => void }) { log.spoken.push(u.text); setTimeout(() => u.onend?.(), 60); },
        cancel() {},
        getVoices() { return []; },
      },
    });
  }, heard);
}

test("a spoken command is sent as spoken, read back, and \"undo that\" said into the reopened mic undoes it", async ({ page }) => {
  await stubSpeech(page, ["Add a joinery line to Fitout, $45,000", "undo that"]);
  await freshOwner(page, "chat-voice");
  await modelSwitch(page, true);
  const created = await page.request.post("/api/projects", { headers, data: { name: "Chat voice" } });
  const id = (await created.json()).id as string;
  const bodies: Record<string, unknown>[] = [];
  page.on("request", r => { if (r.method() === "POST" && r.url().endsWith(`/projects/${id}/chat`)) bodies.push(r.postDataJSON()); });

  await page.goto(`/projects/${id}?view=costs`);
  const chat = page.getByRole("region", { name: "Chat" });
  await chat.getByRole("button", { name: "Talk to SiteWise" }).click();
  await expect(chat).toContainText("SiteWise receives only the words.");

  const card = chat.locator(".chat-card").last();
  await expect(card).toContainText('Added "Joinery"');
  expect(bodies[0]).toMatchObject({ text: "Add a joinery line to Fitout, $45,000", spoken: true });

  // The read-back is short and fit for the ear; then the mic reopens once and
  // hears "undo that", which Go answers without the model.
  await expect.poll(() => page.evaluate(() => (window as unknown as { __voice: { spoken: string[] } }).__voice.spoken[0] ?? "")).toContain("Say undo to take it back.");
  const spoken = await page.evaluate(() => (window as unknown as { __voice: { spoken: string[] } }).__voice.spoken[0]);
  expect(spoken).toContain("forty-five thousand dollars");
  await expect(chat.locator(".chat-turn").last()).toContainText("Undone", { timeout: 15_000 });
  expect(bodies[1]).toMatchObject({ text: "undo that", spoken: true });
  const langs = await page.evaluate(() => (window as unknown as { __voice: { langs: string[] } }).__voice.langs);
  expect(langs[0]).toBe("en-AU");

  // A typed turn is never read aloud.
  const before = await page.evaluate(() => (window as unknown as { __voice: { spoken: string[] } }).__voice.spoken.length);
  const input = page.getByRole("textbox", { name: "Tell SiteWise what to change, or ask about this project" });
  await input.fill("Add a joinery line to Fitout, $45,000");
  await input.press("Enter");
  await expect(chat.locator(".chat-card").last()).toContainText('Added "Joinery"');
  await page.waitForTimeout(400);
  expect(await page.evaluate(() => (window as unknown as { __voice: { spoken: string[] } }).__voice.spoken.length)).toBe(before);
  expect(bodies[bodies.length - 1].spoken).toBeUndefined();
});

test("a bare \"send it\" heard unsure waits in the input for the PM to send", async ({ page }) => {
  await stubSpeech(page, ["send it|0.41"]);
  await freshOwner(page, "chat-voice-unsure");
  await modelSwitch(page, true);
  const created = await page.request.post("/api/projects", { headers, data: { name: "Chat unsure" } });
  const id = (await created.json()).id as string;
  let sent = 0;
  page.on("request", r => { if (r.method() === "POST" && r.url().endsWith(`/projects/${id}/chat`)) sent++; });
  await page.goto(`/projects/${id}`);
  const chat = page.getByRole("region", { name: "Chat" });
  await chat.getByRole("button", { name: "Talk to SiteWise" }).click();
  await expect(page.getByRole("textbox", { name: "Tell SiteWise what to change, or ask about this project" })).toHaveValue("send it");
  await expect(chat).toContainText("Press Send if that's right.");
  await page.waitForTimeout(300);
  expect(sent).toBe(0);
});

test("at phone width the open chat fills the screen and the mic is the largest control", async ({ page }) => {
  await stubSpeech(page, []);
  await page.setViewportSize({ width: 390, height: 844 });
  await freshOwner(page, "chat-voice-phone");
  await modelSwitch(page, true);
  const created = await page.request.post("/api/projects", { headers, data: { name: "Chat phone" } });
  const id = (await created.json()).id as string;
  await page.goto(`/projects/${id}`);
  const chat = page.getByRole("region", { name: "Chat" });
  const mic = chat.getByRole("button", { name: "Talk to SiteWise" });
  await expect(mic).toBeVisible();
  const micBox = (await mic.boundingBox())!;
  const sendBox = (await chat.getByRole("button", { name: "Send" }).boundingBox())!;
  expect(micBox.height).toBeGreaterThan(sendBox.height);
  expect(micBox.y + micBox.height).toBeGreaterThan(844 - 80);
  const fontSize = await page.getByRole("textbox", { name: "Tell SiteWise what to change, or ask about this project" }).evaluate(el => getComputedStyle(el).fontSize);
  expect(fontSize).toBe("16px");
  await chat.getByRole("button", { name: "Expand chat" }).click();
  const box = (await chat.boundingBox())!;
  expect(box.height).toBeGreaterThan(800);
  await page.screenshot({ path: "test-results/chat-voice-phone.png" });
});
