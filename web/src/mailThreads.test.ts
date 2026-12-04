import { describe, expect, it } from "vitest";
import type { MailMessage } from "./mailApi";
import { ago, filesOf, forwardFields, groupThreads, inFilter, listDate, matches, people, replyFields, threadOf, threadSubject } from "./mailThreads";

function msg(over: Partial<MailMessage>): MailMessage {
  return {
    id: "m", sender: "jo@builder.example", sender_name: "", subject: "OSD tank volume", to: "seven_hills@sitewise.au", cc: "",
    received_at: "2026-12-05T07:07:00+11:00", status: "filed", reason: "", parts: [], direction: "in", with: "jo@builder.example",
    thread_id: "t1", replied: false, version: 1, ...over,
  };
}

describe("groupThreads", () => {
  const question = msg({ id: "q", received_at: "2026-12-05T07:07:00+11:00" });
  const answer = msg({ id: "a", direction: "out", sender: "pm@x.example", to: "jo@builder.example", with: "jo@builder.example", subject: "Re: OSD tank volume", received_at: "2026-12-05T07:23:00+11:00", send_status: "sent", number: 4 });
  const older = msg({ id: "o", thread_id: "t2", subject: "Footings", received_at: "2026-11-20T09:00:00+11:00" });
  const threads = groupThreads([answer, older, question]);

  it("puts each conversation in one row, newest activity first, its messages oldest first", () => {
    expect(threads.map(t => t.id)).toEqual(["t1", "t2"]);
    expect(threads[0].messages.map(m => m.id)).toEqual(["q", "a"]);
    expect(threads[0].latest.id).toBe("a");
    expect(threadOf(threads, "a")?.id).toBe("t1");
    // The first message names the conversation; the reply's "Re:" does not.
    expect(threadSubject(threads[0])).toBe("OSD tank volume");
  });

  it("names the people as they first wrote, the team as me", () => {
    expect(people(threads[0])).toBe("jo@builder.example, me");
    // The team's own mail alone names who it went to.
    expect(people(groupThreads([answer])[0])).toBe("To jo@builder.example");
    // A firm SiteWise linked is named; a name the sender wrote never is.
    expect(people(groupThreads([msg({ sender_name: "Your Bank", firm: "Axis Studio" })])[0])).toBe("Axis Studio");
    expect(people(groupThreads([msg({ sender_name: "Your Bank" })])[0])).toBe("jo@builder.example");
  });

  it("filters and searches by what the row shows", () => {
    expect(inFilter(threads[0], "in")).toBe(true);
    expect(inFilter(threads[0], "out")).toBe(true);
    expect(inFilter(threads[1], "out")).toBe(false);
    expect(inFilter(threads[1], "held")).toBe(false);
    expect(matches(threads[0], "osd TR-004")).toBe(true);
    expect(matches(threads[0], "footings")).toBe(false);
  });
});

describe("files and answers", () => {
  const received = msg({ id: "q", parts: [
    { n: 0, filename: "OSD tank volume (email 2026-12-05).md", content_type: "text/markdown", byte_size: 90, skipped: "", document_id: "body" },
    { n: 1, filename: "SWM-001.pdf", content_type: "application/pdf", byte_size: 9000, skipped: "", document_id: "swm" },
  ], body: "What is the OSD tank volume?" });

  it("never lists a received message's own words as a file", () => {
    expect(filesOf(received).map(p => p.document_id)).toEqual(["swm"]);
    // A message SiteWise sent starts its files at part 0.
    const sent = msg({ direction: "out", send_status: "sent", parts: [{ n: 0, filename: "Transmittal TR-004.pdf", content_type: "application/pdf", byte_size: 1, skipped: "" }] });
    expect(filesOf(sent)).toHaveLength(1);
  });

  it("replies to the sender and forwards the files with the words quoted", () => {
    expect(replyFields(received)).toEqual({ reply_to: "q", to: "jo@builder.example", subject: "Re: OSD tank volume" });
    const f = forwardFields(received);
    expect(f.subject).toBe("Fwd: OSD tank volume");
    expect(f.documents).toBe("swm");
    expect(f.note).toContain("---------- Forwarded message ----------\nFrom: jo@builder.example\n");
    expect(f.note.endsWith("What is the OSD tank volume?")).toBe(true);
    expect(forwardFields(msg({ subject: "Fwd: x" })).subject).toBe("Fwd: x");
  });

  it("keeps a forwarded note under Send's limit", () => {
    const long = forwardFields(msg({ body: "é".repeat(20000) }));
    expect(new TextEncoder().encode(long.note).length).toBeLessThanOrEqual(9500);
    expect(long.note.endsWith("…")).toBe(true);
  });
});

describe("dates", () => {
  const now = new Date("2026-12-05T07:35:00+11:00");
  it("shows the time today, the day this year, the full date before", () => {
    expect(listDate("2026-12-05T07:23:00+11:00", now)).toMatch(/7:23/);
    expect(listDate("2026-11-20T09:00:00+11:00", now)).toBe("20 Nov");
    expect(listDate("2025-12-05T09:00:00+11:00", now)).toBe("5/12/25");
  });
  it("says how long ago up to a week", () => {
    expect(ago("2026-12-05T07:23:00+11:00", now)).toBe("12 minutes ago");
    expect(ago("2026-12-04T07:00:00+11:00", now)).toBe("1 day ago");
    expect(ago("2026-11-01T07:00:00+11:00", now)).toBe("");
  });
});
