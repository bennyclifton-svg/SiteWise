import { describe, expect, it } from "vitest";
import { activeTab, closeTab, MAX_WORK_TABS, NO_TABS, openTab, pruneTabs, readTabs, relabelTab, replaceTab, showSection, showTab, stepTab, tabKey, writeTabs, type TabsState, type WorkTab } from "./workTabState";

const doc = (id: string, label = id): WorkTab => ({ kind: "doc", id, label });
const keys = (s: TabsState) => s.tabs.map(tabKey);

function memory() {
  const data = new Map<string, string>();
  return { data, getItem: (k: string) => data.get(k) ?? null, setItem: (k: string, v: string) => { data.set(k, v); }, removeItem: (k: string) => { data.delete(k); } };
}

describe("work tabs", () => {
  it("opens in the order opened and shows the new tab", () => {
    let s = openTab(NO_TABS, doc("a"));
    s = openTab(s, { kind: "item", id: "r1", label: "RFI-001" });
    expect(keys(s)).toEqual(["doc:a", "item:r1"]);
    expect(s.active).toBe("item:r1");
    expect(activeTab(s)?.label).toBe("RFI-001");
  });

  it("shows a tab already open instead of opening it twice", () => {
    let s = openTab(openTab(NO_TABS, doc("a")), doc("b"));
    s = openTab(s, doc("a", "A-101"));
    expect(keys(s)).toEqual(["doc:a", "doc:b"]);
    expect(s.active).toBe("doc:a");
    expect(s.tabs[0].label).toBe("A-101");
  });

  it("closes the oldest tab not showing past ten, keeping held ones", () => {
    let s = NO_TABS;
    for (let i = 0; i < MAX_WORK_TABS; i++) s = openTab(s, doc(`d${i}`));
    const held = (t: WorkTab) => t.id === "d0";
    s = openTab(s, doc("new"), held);
    expect(s.tabs).toHaveLength(MAX_WORK_TABS);
    expect(keys(s)).toContain("doc:d0");
    expect(keys(s)).not.toContain("doc:d1");
    expect(s.active).toBe("doc:new");
  });

  it("runs over rather than close a tab every rule holds", () => {
    let s = NO_TABS;
    for (let i = 0; i < MAX_WORK_TABS; i++) s = openTab(s, doc(`d${i}`));
    s = openTab(s, doc("new"), () => true);
    expect(s.tabs).toHaveLength(MAX_WORK_TABS + 1);
  });

  it("closing the active tab shows the one to its left, the section last", () => {
    let s = openTab(openTab(openTab(NO_TABS, doc("a")), doc("b")), doc("c"));
    s = showTab(s, "doc:b");
    s = closeTab(s, "doc:b");
    expect(s.active).toBe("doc:a");
    s = closeTab(s, "doc:a");
    expect(s.active).toBeNull();
    expect(keys(s)).toEqual(["doc:c"]);
  });

  it("closing a tab not showing leaves the active one", () => {
    const s = closeTab(openTab(openTab(NO_TABS, doc("a")), doc("b")), "doc:a");
    expect(s.active).toBe("doc:b");
  });

  it("closing goes back to the tab it came from when asked and still open", () => {
    let s = openTab(NO_TABS, { kind: "item", id: "r1", label: "RFI-001" });
    s = openTab(s, doc("x"));
    s = openTab(s, { ...doc("a"), from: "item:r1" });
    expect(closeTab(s, "doc:a", "item:r1").active).toBe("item:r1");
    expect(closeTab(s, "doc:a", null).active).toBeNull();
    expect(closeTab(s, "doc:a", "item:gone").active).toBe("doc:x");
  });

  it("steps round the row, the section tab included", () => {
    let s = openTab(openTab(NO_TABS, doc("a")), doc("b"));
    s = stepTab(s, 1);
    expect(s.active).toBeNull();
    s = stepTab(s, 1);
    expect(s.active).toBe("doc:a");
    s = stepTab(s, -1);
    expect(s.active).toBeNull();
    s = stepTab(s, -1);
    expect(s.active).toBe("doc:b");
  });

  it("puts the previous or next document in the same tab", () => {
    let s = openTab(openTab(NO_TABS, doc("a")), doc("b"));
    s = replaceTab(s, "doc:b", doc("c"));
    expect(keys(s)).toEqual(["doc:a", "doc:c"]);
    expect(s.active).toBe("doc:c");
    // Stepping onto a document open elsewhere keeps one tab for it.
    s = replaceTab(s, "doc:c", doc("a"));
    expect(keys(s)).toEqual(["doc:a"]);
    expect(s.active).toBe("doc:a");
  });

  it("showing the section keeps the work tabs", () => {
    const s = showSection(openTab(NO_TABS, doc("a")));
    expect(s.active).toBeNull();
    expect(keys(s)).toEqual(["doc:a"]);
  });

  it("drops tabs whose record is gone", () => {
    let s = openTab(openTab(openTab(NO_TABS, doc("a")), doc("b")), doc("c"));
    s = pruneTabs(s, t => t.id === "c" || t.id === "a");
    expect(keys(s)).toEqual(["doc:b"]);
    expect(s.active).toBe("doc:b");
  });

  it("relabels only when the words change", () => {
    const s = openTab(NO_TABS, doc("a", ""));
    const t = relabelTab(s, "doc:a", "A-101");
    expect(t.tabs[0].label).toBe("A-101");
    expect(relabelTab(t, "doc:a", "A-101")).toBe(t);
  });

  it("keeps the tabs per project and drops what it cannot read", () => {
    const store = memory();
    const s = openTab(openTab(NO_TABS, doc("a")), { kind: "mail", id: "t1", label: "Mail · Hello" });
    writeTabs("p1", s, store);
    expect(readTabs("p1", store)).toEqual(s);
    expect(readTabs("p2", store)).toEqual(NO_TABS);
    store.setItem("sitewise.tabs.p3.v1", JSON.stringify({ tabs: [{ kind: "doc", id: "a", label: "A" }, { kind: "bogus", id: "x" }, { kind: "doc", id: "a", label: "A" }], active: "doc:zzz" }));
    expect(readTabs("p3", store)).toEqual({ tabs: [{ kind: "doc", id: "a", label: "A" }], active: null });
    store.setItem("sitewise.tabs.p4.v1", "not json");
    expect(readTabs("p4", store)).toEqual(NO_TABS);
    writeTabs("p1", NO_TABS, store);
    expect(store.data.has("sitewise.tabs.p1.v1")).toBe(false);
  });
});
