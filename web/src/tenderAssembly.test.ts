import { describe, expect, it } from "vitest";
import { blockerAction, closesIn, oneAtATime, retryOnConflict, draftList, listedStateWords, withSheets, listsTender, firmsWords, newTenderBody, queriesWords, summaryItems, withDocuments } from "./tenderAssembly";
import { cellWords, type PackageTender, type TenderParticulars, type TenderSheet, type Tenderer } from "./tenderPeriodApi";

const tender = (over: Partial<PackageTender> = {}): PackageTender => ({
  package_id: "p", status: "draft", words: "Draft", released_at: null, closes_at: null, accept_late: true, version: 1, firms: 0, tenders: 0,
  closes_state: "none", held: false, late: 0, addenda_to_check: 0, request_kind: "", addenda: 0, queries: 0, queries_open: 0, has_tender: false, ...over,
});
const particulars = (over: Partial<TenderParticulars> = {}): TenderParticulars => ({
  request_kind: "", document_ids: [], proposed_closes_time: "17:00", time_zone: "Australia/Sydney", ...over,
});
const firm = (over: Partial<Tenderer> = {}): Tenderer => ({
  firm_id: "f", firm_name: "Firm", contact: "", email: "a@b.test", phone: "", invited: true, status: "sent", words: "Sent",
  linked: true, firm_version: 1, addenda: [], ...over,
});

describe("draftList", () => {
  it("keeps the own tender document Go lists first, so a later write does not drop it", () => {
    expect(draftList(particulars({ request_kind: "document", request_document: { id: "own", title: "Own" }, document_ids: ["own", "a", "b"] }))).toEqual(["own", "a", "b"]);
  });
  it("is the list itself with the RFP as the tender document", () => {
    expect(draftList(particulars({ request_kind: "report", document_ids: ["a"] }))).toEqual(["a"]);
  });
});

describe("listed documents not yet filed", () => {
  it("names each state beside the title", () => {
    expect(listedStateWords("pending")).toBe("filing…");
    expect(listedStateWords("not_filed")).toBe("not filed: sent as stored");
    expect(listedStateWords("split")).toBe("split into sheets");
    expect(listedStateWords("filed")).toBe("");
  });
  it("puts a split set's sheets in its place, in page order", () => {
    const docs = [{ id: "s2", source_id: "set", sheet_page: 2 }, { id: "s1", source_id: "set", sheet_page: 1 }, { id: "x" }];
    expect(withSheets(["a", "set", "b", "s1"], "set", docs)).toEqual(["a", "s1", "s2", "b"]);
  });
});

describe("assembly writes (review M5)", () => {
  it("run one at a time, in order, even after a failure", async () => {
    const seen: string[] = [];
    let release!: () => void;
    const gate = new Promise<void>(r => { release = r; });
    const write = oneAtATime(async (name: string) => {
      seen.push(`start ${name}`);
      if (name === "upload") await gate;
      if (name === "fails") throw new Error("no");
      seen.push(`end ${name}`);
      return name;
    });
    const a = write("upload"), b = write("fails"), c = write("remove");
    await Promise.resolve();
    expect(seen).toEqual(["start upload"]);
    release();
    await expect(a).resolves.toBe("upload");
    await expect(b).rejects.toThrow("no");
    await expect(c).resolves.toBe("remove");
    expect(seen).toEqual(["start upload", "end upload", "start fails", "start remove", "end remove"]);
  });
  it("read again and send once more on a conflict, and only then", async () => {
    let version = 1, sends = 0, reads = 0;
    const send = async () => { sends++; if (version === 1) throw Object.assign(new Error("conflict"), { status: 409 }); return version; };
    const got = await retryOnConflict(send, async () => { reads++; version = 2; }, e => (e as { status?: number }).status === 409);
    expect([got, sends, reads]).toEqual([2, 2, 1]);
    await expect(retryOnConflict(async () => { throw new Error("gone"); }, async () => { reads++; }, () => false)).rejects.toThrow("gone");
    expect(reads).toBe(1);
  });
});

describe("withDocuments", () => {
  it("adds each new id once, at the end", () => {
    expect(withDocuments(["a", "b"], ["b", "c", "c"])).toEqual(["a", "b", "c"]);
  });
});

describe("blockerAction", () => {
  it.each([
    ["Choose the tender document.", "document"],
    ["The tender document was removed from Documents. Choose another.", "document"],
    ["Finalise RFT Civil first.", "finalise"],
    ["RFT Civil issue 2 lists other documents. Finalise a new revision, or put the list back.", "finalise"],
    ["Wait for site.pdf to finish filing.", "documents"],
    ["A listed document was removed from Documents. Take it off the list.", "documents"],
    ["Add an email for Avalon Planning, or remove it.", "email"],
    ["Invite at least one firm.", "firm"],
    ["This package is awarded.", ""],
  ])("%s", (words, action) => expect(blockerAction(words)).toBe(action));
});

describe("closesIn", () => {
  it("reads Go's days", () => {
    expect(closesIn("Out to tender · closes in 9 days")).toBe("9 days");
    expect(closesIn("Out to tender · closes tomorrow")).toBe("tomorrow");
    expect(closesIn("Closed · 3 tenders")).toBe("");
  });
});

describe("summaryItems", () => {
  it("names each count from Go's figures", () => {
    const sheet = {
      tender: tender({ status: "out_to_tender", words: "Out to tender · closes in 9 days", released_at: "2099-12-01T00:00:00Z", closes_at: "2099-12-11T06:00:00Z", held: true, tenders: 1, queries: 2, queries_open: 1, addenda: 1 }),
      tenderers: [
        firm({ addenda: [{ report_id: "a1", number: 1, state: "acknowledged" }] }),
        firm({ firm_id: "g", addenda: [{ report_id: "a1", number: 1, state: "to_check" }] }),
        firm({ firm_id: "h", declined_at: "2099-12-02T00:00:00Z", addenda: [{ report_id: "a1", number: 1, state: "not_sent" }] }),
      ],
    } as unknown as TenderSheet;
    expect(summaryItems(sheet)).toEqual([
      { label: "Status", value: "Out to tender" },
      { label: "Released", value: "1 Dec 2099" },
      { label: "Closes", value: "11 Dec 2099 · 9 days · late accepted" },
      { label: "Lodged", value: "1 of 2 · sealed until closing" },
      { label: "Queries", value: "2 · 1 to answer" },
      { label: "Addenda", value: "1 · acknowledged 1 of 2" },
    ]);
  });
});

describe("Tenders tab cells", () => {
  it("lists a package with a tender row or a tender document", () => {
    expect(listsTender(tender())).toBe(false);
    expect(listsTender(tender({ has_tender: true }))).toBe(true);
    expect(listsTender(tender({ request_kind: "report" }))).toBe(true);
    expect(listsTender(undefined)).toBe(false);
  });
  it("words the firms, what they lodged, and queries", () => {
    expect(firmsWords(tender())).toBe("—");
    expect(firmsWords(tender({ firms: 2 }))).toBe("2 invited");
    expect(firmsWords(tender({ released_at: "x", held: true, tenders: 2, firms: 3 }))).toBe("2 of 3 held");
    expect(firmsWords(tender({ released_at: "x", tenders: 3, firms: 3, late: 1 }))).toBe("3 of 3 lodged · 1 late");
    expect(queriesWords(tender({ queries: 3, queries_open: 1 }))).toBe("3 · 1 open");
    expect(queriesWords(tender())).toBe("—");
  });
  it("shows Draft on the Procurement cell once a tender row exists", () => {
    expect(cellWords(tender())).toBe("");
    expect(cellWords(tender({ has_tender: true }))).toBe("Draft");
    expect(cellWords(tender({ status: "issued" }))).toBe("Release");
  });
});

describe("newTenderBody", () => {
  it("reads the dialog's choice", () => {
    expect(newTenderBody("p:abc", "", "works")).toEqual({ package_id: "abc" });
    expect(newTenderBody("d:trade.civil", "", "works")).toEqual({ discipline_id: "trade.civil" });
    expect(newTenderBody("title", "  Fit-out ", "services")).toEqual({ title: "Fit-out", kind: "services" });
    expect(newTenderBody("title", " ", "works")).toBeNull();
    expect(newTenderBody("", "", "works")).toBeNull();
  });
});
