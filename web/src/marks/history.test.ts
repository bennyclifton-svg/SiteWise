import { describe, expect, it } from "vitest";
import { emptyHistory, forget, record, redo, undo, type Content } from "./history";
import { listed, nextNumber, type Mark } from "./record";

const content = (body: string, x = 0): Content => ({ kind: "comment", page: 1, shape: { tip: null, at: [x, 0], lines: [body], size: 10, width: 1, page_w: 595, page_h: 842 }, body, colour: "red", report: false });

describe("undo and redo", () => {
  it("undoes a create by deleting, and redoes it by making it again", () => {
    let h = record(emptyHistory, { type: "create", key: "a", after: content("one") });
    const [h1, u] = undo(h);
    expect(u).toEqual({ type: "delete", key: "a" });
    const [h2, r] = redo(h1);
    expect(r).toEqual({ type: "create", key: "a", content: content("one") });
    h = h2;
    expect(h.done).toHaveLength(1);
    expect(h.undone).toHaveLength(0);
  });
  it("undoes a delete by putting the mark back as it was", () => {
    const h = record(emptyHistory, { type: "delete", key: "a", before: content("gone") });
    expect(undo(h)[1]).toEqual({ type: "create", key: "a", content: content("gone") });
  });
  it("undoes a move or an edit to what was there before, and redoes it to after", () => {
    const h = record(emptyHistory, { type: "update", key: "a", before: content("x", 0), after: content("x", 50) });
    const [h1, u] = undo(h);
    expect(u).toEqual({ type: "update", key: "a", content: content("x", 0) });
    expect(redo(h1)[1]).toEqual({ type: "update", key: "a", content: content("x", 50) });
  });
  it("forgets what was undone once something new is done", () => {
    let h = record(emptyHistory, { type: "create", key: "a", after: content("one") });
    h = undo(h)[0];
    h = record(h, { type: "create", key: "b", after: content("two") });
    expect(redo(h)[1]).toBeNull();
  });
  it("records nothing for an edit that changed nothing", () => {
    expect(record(emptyHistory, { type: "update", key: "a", before: content("x"), after: content("x") })).toBe(emptyHistory);
  });
  it("steps back through several changes in order", () => {
    let h = emptyHistory;
    h = record(h, { type: "create", key: "a", after: content("one") });
    h = record(h, { type: "update", key: "a", before: content("one"), after: content("one", 9) });
    h = record(h, { type: "create", key: "b", after: content("two") });
    const order: string[] = [];
    for (;;) { const [next, change] = undo(h); if (!change) break; order.push(`${change.type}:${change.key}`); h = next; }
    expect(order).toEqual(["delete:b", "update:a", "delete:a"]);
  });
  it("drops every step about a mark that can no longer change", () => {
    let h = record(emptyHistory, { type: "create", key: "a", after: content("one") });
    h = record(h, { type: "create", key: "b", after: content("two") });
    h = forget(h, "b");
    expect(undo(h)[1]).toEqual({ type: "delete", key: "a" });
  });
});

const mark = (over: Partial<Mark>): Mark => ({ key: over.id ?? "k", version: 1, createdAt: "2026-12-05T00:00:00Z", state: "saved", number: null, ...content("w"), ...over });

describe("numbering", () => {
  it("expects the next number past the highest shown, deleted ones included", () => {
    expect(nextNumber([], 0)).toBe(1);
    expect(nextNumber([mark({ number: 1 }), mark({ number: 4 })], 0)).toBe(5);
    // Comment 6 was made and deleted in this viewing: 6 is never used again.
    expect(nextNumber([mark({ number: 4 })], 6)).toBe(7);
  });
  it("lists unsent comments by number, one on its way last, and each send's under it", () => {
    const { unsent, sends } = listed([
      mark({ key: "c", number: 3 }),
      mark({ key: "new", number: null, createdAt: "2026-12-05T09:00:00Z" }),
      mark({ key: "a", number: 1 }),
      mark({ key: "shape", number: null, kind: "box", body: "" }),
      mark({ key: "s2", number: 2, sentMessage: "m1", sentAt: "2026-12-01T00:00:00Z" }),
    ]);
    expect(unsent.map(m => m.key)).toEqual(["a", "c", "new"]);
    expect(sends).toHaveLength(1);
    expect(sends[0].marks.map(m => m.key)).toEqual(["s2"]);
  });
});
