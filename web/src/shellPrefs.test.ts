import { describe, expect, it } from "vitest";
import { nextNavMode, shellKey } from "./shellPrefs";

const key = (k: string, code: string, mods: Partial<Record<"ctrlKey" | "altKey" | "metaKey" | "shiftKey", boolean>> = {}) =>
  ({ key: k, code, ctrlKey: false, altKey: false, metaKey: false, shiftKey: false, ...mods });

describe("shell keys", () => {
  it("cycles the left nav full, icons, hidden", () => {
    expect(nextNavMode("full")).toBe("icons");
    expect(nextNavMode("icons")).toBe("hidden");
    expect(nextNavMode("hidden")).toBe("full");
  });

  it("names the shell's keys and nothing else", () => {
    expect(shellKey(key("b", "KeyB", { ctrlKey: true }))).toBe("nav");
    expect(shellKey(key("b", "KeyB", { ctrlKey: true, altKey: true }))).toBe("documents");
    // AltGr layouts report Ctrl+Alt with another key; only B counts.
    expect(shellKey(key("{", "Digit7", { ctrlKey: true, altKey: true }))).toBeNull();
    expect(shellKey(key("w", "KeyW", { altKey: true }))).toBe("close");
    expect(shellKey(key("[", "BracketLeft", { altKey: true }))).toBe("previous");
    expect(shellKey(key("]", "BracketRight", { altKey: true }))).toBe("next");
    expect(shellKey(key("w", "KeyW", { ctrlKey: true }))).toBeNull();
    expect(shellKey(key("b", "KeyB"))).toBeNull();
    expect(shellKey(key("B", "KeyB", { ctrlKey: true, shiftKey: true }))).toBeNull();
  });
});
