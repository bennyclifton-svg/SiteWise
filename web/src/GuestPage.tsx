import { useEffect, useRef, useState, type DragEvent } from "react";
import { TraceBand } from "./TracePage";
import { Wordmark } from "./Wordmark";
import { requestWords, type RequestWords } from "./requestWords";
import { closedWords, clockWords, dayWords, daysUntil, receiptWords, zoneWords } from "./tenderTime";

// The one page a guest sees (docs/plans/2026-11-17-guest-access.md, Task 9):
// what was shared, nothing else. No navigation, no account, no chat, no
// sign-up. The token rides in the link's fragment, which the browser never
// sends to a server; it is posted once for the guest cookie and cleared
// from the address bar.

interface GuestDocument { id: string; number: string; title: string; revision: string; tender_document?: boolean }
interface GuestIssue { id: string; number: number; reporting_date: string }
/** An issued addendum to the tender: its notice and the documents it issues; new until the link is opened after it. */
interface GuestAddendum { id: string; number: number; issued_on: string; issued_at: string; new: boolean; documents: GuestDocument[] }
/** One of this firm's own questions: sent, answered in an addendum, answered directly, or withdrawn. */
interface GuestAsked { question: string; asked_at: string; state: "sent" | "answered" | "answered_privately" | "withdrawn"; addendum?: number }
/** The Questions section: whether a question is taken now, and the firm's own questions. Never another firm's. */
interface GuestQuestions { open: boolean; closed?: string; closes_on?: string; max: number; asked: GuestAsked[] }
interface Page {
  /** The link this page was opened on; sent back on every download and upload. */
  share: string;
  kind: "documents" | "report" | "package";
  title: string;
  project: string;
  from: string;
  to: string;
  works_until: string;
  /** The link works until the tender is decided (award plus a grace period), so no date is shown. */
  until_decided?: boolean;
  documents: GuestDocument[];
  issues: GuestIssue[];
  /** A tender link's addenda, newest first. */
  addenda?: GuestAddendum[];
  /** A tender link's Questions; absent when the page shows none. */
  questions?: GuestQuestions;
  quote?: {
    closed?: string; received: Received[];
    /** The link came with a Release: its closing (absent for none), the late rule, and whether it is out to tender now. */
    released?: boolean; closes_at?: string; accept_late?: boolean; out_to_tender?: boolean;
    /** The tender as the server's clock has it: "open", "closed_late_accepted", "closed", "awarded"; "" when not released. */
    state?: "" | "open" | "closed_late_accepted" | "closed" | "awarded";
    /** The page takes a tender now with the tender limits (several files, 200 MB each). */
    takes_tender?: boolean;
    /** The request's kind: a consultant's RFP takes proposals, an RFT tenders. */
    request?: "rfp" | "rft";
  };
}

/**
 * Where a link stands, as one value: a plain quote link; out to tender;
 * closed with late tenders still taken; closed; awarded. Every one is the
 * server's judgement at its own clock, never the browser's.
 */
type LinkState = "quote" | "out_to_tender" | "late" | "closed" | "awarded";

interface Received { filename: string; received_on: string; received_at?: string }

/** One file of a lodgement, as it goes. */
interface Sending { key: string; name: string; sent: number; size: number; state: "waiting" | "sending" | "done" | "failed" | "cancelled"; words: string }

const GONE = "This link has expired or been withdrawn. Ask the person who sent it for a new one.";
const QUOTE_TYPES = [".pdf", ".docx", ".xlsx"];
const MAX_QUOTE = 50 << 20;
// A link released for tender takes tender packages too big for email (owner, 26 November 2026).
const MAX_TENDER = 200 << 20;

/** A document's number or revision, "" when the register says it is not stated. */
const known = (v: string) => v && v !== "Not stated" ? v : "";

function shown(iso: string) {
  return new Date(`${iso.slice(0, 10)}T00:00:00`).toLocaleDateString("en-AU", { day: "numeric", month: "short", year: "numeric" });
}

async function guestCall(method: string, path: string, body?: BodyInit, json = false, share = ""): Promise<Response> {
  const headers: Record<string, string> = {};
  if (json) headers["Content-Type"] = "application/json";
  // A second link opened in another tab replaces the cookie; the server
  // refuses an upload from a page opened on the first.
  if (share) headers["X-Guest-Share"] = share;
  const res = await fetch(`/api/guest${path}`, { method, credentials: "same-origin", body, headers });
  if (!res.ok) {
    const text = (await res.text()).trim();
    throw new Error(res.status === 401 ? GONE : text || "Something went wrong. Try again.");
  }
  return res;
}

/** "Received 3:46 pm, Monday 1 December 2026. file.pdf", or the date when the minute is not known. */
function receipt(r: Received) {
  return r.received_at ? `Received ${receiptWords(r.received_at)}. ${r.filename}` : `Received ${r.filename}, ${shown(r.received_on)}`;
}

/**
 * linkState reads the server's state; until every server sends one, it
 * falls back on the fields the server worked out (out_to_tender, closed),
 * which use the server's clock too.
 */
function linkState(q: NonNullable<Page["quote"]>): LinkState {
  if (q.state) return ({ open: "out_to_tender", closed_late_accepted: "late", closed: "closed", awarded: "awarded" } as const)[q.state];
  if (q.state === "" && !q.closed) return "quote";
  if (!q.released) return q.closed ? "awarded" : "quote";
  if (q.out_to_tender) return "out_to_tender";
  if (q.closed) return q.closes_at && !q.accept_late ? "closed" : "awarded";
  return q.closes_at ? "late" : "awarded";
}

/** The closing line at the head of a released link's page, or null. */
function closingLine(q: NonNullable<Page["quote"]>, state: LinkState): string | null {
  if (!q.closes_at) return null;
  const what = requestWords(q.request).many;
  if (state === "out_to_tender") {
    return `${what} close ${daysUntil(q.closes_at)}, ${dayWords(q.closes_at)} at ${clockWords(q.closes_at)} ${zoneWords(q.closes_at)}`;
  }
  if (state === "late") return `${what} closed at ${closedWords(q.closes_at)}. You can still lodge; it will be marked late.`;
  return null;
}

/** A refusal in words: the server's own plain sentence, or ours for anything else (an HTML error page, a proxy's limit). */
function refusal(xhr: XMLHttpRequest): string {
  if (xhr.status === 401) return GONE;
  if (xhr.status === 413) return "This file is larger than the limit.";
  const text = xhr.responseText.trim();
  const plain = (xhr.getResponseHeader("Content-Type") ?? "").startsWith("text/plain");
  return plain && text && text.length <= 300 ? text : "The file could not be sent. Try again.";
}

/** sendFile lodges one file with its progress; it resolves with the server's receipt. abort cancels it. */
function sendFile(file: File, share: string, onProgress: (sent: number) => void): { done: Promise<Received>; abort: () => void } {
  const xhr = new XMLHttpRequest();
  const done = new Promise<Received>((resolve, reject) => {
    xhr.open("POST", `/api/guest/quote?name=${encodeURIComponent(file.name)}`);
    xhr.withCredentials = true;
    if (share) xhr.setRequestHeader("X-Guest-Share", share);
    xhr.upload.onprogress = e => { if (e.lengthComputable) onProgress(e.loaded); };
    xhr.onload = () => {
      if (xhr.status === 201) { try { resolve(JSON.parse(xhr.responseText) as Received); } catch { reject(new Error("The file was sent, but the receipt could not be read. Reload the page.")); } return; }
      reject(new Error(refusal(xhr)));
    };
    xhr.onerror = () => reject(new Error("The upload was interrupted. Send the file again."));
    xhr.onabort = () => reject(new Error(CANCELLED));
    xhr.send(file);
  });
  return { done, abort: () => xhr.abort() };
}

const CANCELLED = "Cancelled.";

/** What became of a question the firm asked, in the server's time. */
function askedWords(a: GuestAsked, words: RequestWords): string {
  const sent = `Sent ${receiptWords(a.asked_at)}.`;
  switch (a.state) {
    case "answered": return `${sent} Answered in Addendum ${a.addendum ?? ""}`.trim() + ".";
    case "answered_privately": return `${sent} Answered to you directly.`;
    case "withdrawn": return `${sent} Withdrawn.`;
    default: return `${sent} The answer will reach every ${words.firm} in an addendum.`;
  }
}

export default function GuestPage() {
  const [page, setPage] = useState<Page | null>(null);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [sending, setSending] = useState(false);
  const [files, setFiles] = useState<Sending[]>([]);
  const [over, setOver] = useState(false);
  const [question, setQuestion] = useState("");
  const [asking, setAsking] = useState(false);
  const [askNote, setAskNote] = useState<{ error?: string; done?: string } | null>(null);
  const input = useRef<HTMLInputElement>(null);
  // The upload in flight, by file, so each can be cancelled.
  const aborts = useRef(new Map<string, () => void>());
  const cancelled = useRef(new Set<string>());

  const load = async () => {
    try { setPage(await (await guestCall("GET", "")).json() as Page); setError(""); }
    catch (e) { setPage(null); setError(e instanceof Error ? e.message : GONE); }
  };

  useEffect(() => {
    document.title = "Shared with you · SiteWise";
    const token = new URLSearchParams(window.location.hash.slice(1)).get("t");
    // Clear the token from the address bar and history before anything else.
    if (window.location.hash) window.history.replaceState(null, "", "/g");
    void (async () => {
      if (token) {
        try { await guestCall("POST", "/session", JSON.stringify({ token }), true); }
        catch (e) { setError(e instanceof Error ? e.message : GONE); return; }
      }
      await load();
    })();
  }, []);

  // Leaving the page while a file goes stops it; the browser asks first.
  useEffect(() => {
    if (!sending) return;
    const warn = (e: BeforeUnloadEvent) => { e.preventDefault(); };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [sending]);

  const state = page?.quote ? linkState(page.quote) : "quote";
  const tender = !!page?.quote?.released;
  // An RFP's link reads proposals; an RFT's tenders (F61).
  const words = requestWords(page?.quote?.request);
  const max = (page?.quote?.takes_tender ?? (state === "out_to_tender" || state === "late")) ? MAX_TENDER : MAX_QUOTE;
  const maxWords = `${max >> 20} MB`;
  // Several files go one after another, each with its own progress line
  // and the server's receipt. A refused file says why; the rest still go.
  const send = async (chosen: File[]) => {
    if (!chosen.length) return;
    if (sending) { setStatus("Files are still being sent. Add these once they have gone."); return; }
    const batch: Sending[] = chosen.map((f, i) => {
      const ext = f.name.slice(f.name.lastIndexOf(".")).toLowerCase();
      const why = !QUOTE_TYPES.includes(ext) ? "Send a PDF, Word or Excel file." : f.size > max ? `The file is larger than ${maxWords}.` : "";
      return { key: `${Date.now()}-${i}`, name: f.name, sent: 0, size: f.size, state: why ? "failed" : "waiting", words: why };
    });
    setFiles(batch); setSending(true); setStatus(""); cancelled.current.clear();
    const patch = (key: string, change: Partial<Sending>) => setFiles(all => all.map(x => x.key === key ? { ...x, ...change } : x));
    for (const [i, file] of chosen.entries()) {
      const item = batch[i];
      if (item.state === "failed" || cancelled.current.has(item.key)) continue;
      patch(item.key, { state: "sending" });
      const upload = sendFile(file, page?.share ?? "", sent => patch(item.key, { sent }));
      aborts.current.set(item.key, upload.abort);
      try {
        const got = await upload.done;
        patch(item.key, { state: "done", sent: file.size, words: receipt({ ...got, filename: got.filename || file.name }) });
      } catch (e) {
        const words = e instanceof Error ? e.message : "The file could not be sent. Try again.";
        patch(item.key, { state: words === CANCELLED ? "cancelled" : "failed", words });
        if (words === GONE) { setSending(false); setPage(null); setError(GONE); return; }
      } finally { aborts.current.delete(item.key); }
    }
    setSending(false);
    await load();
    // A received file is in the page's receipts now; only refusals and cancels stay listed.
    setFiles(all => all.filter(x => x.state === "failed" || x.state === "cancelled"));
  };
  const drop = (e: DragEvent) => {
    e.preventDefault(); setOver(false);
    void send(Array.from(e.dataTransfer.files));
  };
  const cancel = (key: string) => {
    cancelled.current.add(key);
    const abort = aborts.current.get(key);
    if (abort) abort(); else setFiles(all => all.map(x => x.key === key ? { ...x, state: "cancelled", words: CANCELLED } : x));
  };
  // A question goes as plain text; the server stamps the time and the page reads it back.
  const sendQuestion = async () => {
    const text = question.trim();
    if (!text || asking) return;
    setAsking(true); setAskNote(null);
    try {
      await guestCall("POST", "/question", JSON.stringify({ question: text }), true, page?.share ?? "");
      setQuestion("");
      setAskNote({ done: "Your question was sent." });
      await load();
    } catch (e) {
      const words = e instanceof Error ? e.message : "Your question was not sent. Try again.";
      if (words === GONE) { setPage(null); setError(GONE); return; }
      setAskNote({ error: words });
      await load();
    } finally { setAsking(false); }
  };
  const closing = page?.quote ? closingLine(page.quote, state) : null;
  // Download all: the issue and every document in one zip, beside the first list (not in its heading).
  const downloadAll = page && <p className="guest-all"><a className="btn btn-small" href={`/api/guest/documents.zip?share=${page.share}`} download>Download all</a></p>;

  return (
    <div className="trace-home guest-page">
      <header className="trace-home-bar"><Wordmark height={28} /></header>
      <main id="main" className="trace-home-sheet">
        {!page ? <div className="guest-gone">
          {error ? <p role="alert">{error}</p> : <p role="status">Opening…</p>}
        </div> : <>
          <TraceBand title={page.title} meta={<>{page.project} · from {page.from} to {page.to} · {page.until_decided ? `works until the ${words.request} is decided` : `works until ${shown(page.works_until)}`}</>} />
          <div className="trace-home-body">
          {closing && <p className="guest-closing" role="status">{closing}</p>}
          {page.issues.length > 0 && <section className="guest-section" aria-label="Issues">
            <h2 className="guest-head">{page.kind === "package" ? "Request" : "Report"}</h2>
            {page.documents.length === 0 && downloadAll}
            <table className="pl-table"><tbody>
              {page.issues.map((i, n) => <tr key={i.id}>
                <th scope="row">Issue {i.number}{n === 0 && page.issues.length > 1 ? " (latest)" : ""}</th>
                <td>{shown(i.reporting_date)}</td>
                <td className="pl-num"><a className="btn btn-small" href={`/api/guest/issues/${i.id}/file?share=${page.share}`} download>Download</a></td>
              </tr>)}
            </tbody></table>
          </section>}
          {(page.addenda?.length ?? 0) > 0 && <section className="guest-section" aria-label="Addenda">
            <h2 className="guest-head">Addenda</h2>
            <p className="guest-note">Each addendum forms part of the {words.documents}. Acknowledge each by its number in your {words.one}.</p>
            <table className="pl-table"><tbody>
              {page.addenda!.map(a => <tr key={a.id}>
                <th scope="row">Addendum {a.number}{a.new && <span className="guest-new"> New</span>}</th>
                <td>{shown(a.issued_on)}{a.documents.length > 0 && <ul className="guest-addendum-docs">{a.documents.map(d => <li key={d.id}>
                  {known(d.number) ? `${d.number} ` : ""}{d.title}{known(d.revision) ? ` rev ${d.revision}` : ""}{" "}
                  <a className="btn btn-small" href={`/api/guest/documents/${d.id}/file?share=${page.share}`} download>Download</a></li>)}</ul>}</td>
                <td className="pl-num"><a className="btn btn-small" href={`/api/guest/addenda/${a.id}/file?share=${page.share}`} download>Download notice</a></td>
              </tr>)}
            </tbody></table>
          </section>}
          {page.documents.length > 0 && <section className="guest-section" aria-label="Documents">
            <h2 className="guest-head">Documents</h2>
            {downloadAll}
            <table className="pl-table">
              <thead><tr><th scope="col">Number</th><th scope="col">Title</th><th scope="col">Revision</th><th scope="col"><span className="sr-only">Download</span></th></tr></thead>
              <tbody>{page.documents.map(d => <tr key={d.id}>
                <th scope="row">{d.number}</th><td>{d.title}</td><td>{d.revision}</td>
                <td className="pl-num"><a className="btn btn-small" href={`/api/guest/documents/${d.id}/file?share=${page.share}`} download>Download</a></td>
              </tr>)}</tbody>
            </table>
          </section>}
          {page.kind === "documents" && page.documents.length === 0 && <p className="guest-note">These documents are no longer shared.</p>}
          {page.questions && <section className="guest-section" aria-label="Questions">
            <h2 className="guest-head">Questions</h2>
            {page.questions.open ? <form className="guest-question" onSubmit={e => { e.preventDefault(); void sendQuestion(); }}>
              <p className="guest-note">Ask the project team a question about this {words.request}{page.questions.closes_on ? `, up to ${shown(page.questions.closes_on)}` : ""}. Answers go to every {words.firm} in an addendum; no other {words.firm} is told who asked.</p>
              <label className="sr-only" htmlFor="guest-question">Your question</label>
              <textarea id="guest-question" className="input" rows={4} maxLength={page.questions.max} value={question} disabled={asking} placeholder="Type your question" onChange={e => setQuestion(e.target.value)} />
              <p><button className="btn" disabled={asking || !question.trim()}>{asking ? "Sending…" : "Send question"}</button>
                {question.length > page.questions.max - 200 && <span className="guest-note"> {page.questions.max - question.length} characters left</span>}</p>
            </form> : page.questions.closed ? <p className="guest-note">{page.questions.closed}</p> : null}
            {askNote && <p className="guest-note" role={askNote.error ? "alert" : "status"}>{askNote.error ?? askNote.done}</p>}
            {page.questions.asked.length > 0 && <ul className="guest-asked" aria-label="Your questions">
              {page.questions.asked.map((a, i) => <li key={i}><p className="guest-asked-question">{a.question}</p><p className="guest-note">{askedWords(a, words)}</p></li>)}
            </ul>}
          </section>}
          {page.quote && <section className="guest-section" aria-label={tender ? `Your ${words.one}` : "Your quote"}>
            <h2 className="guest-head">{tender ? `Your ${words.one}` : "Your quote"}</h2>
            {state === "closed" || state === "awarded" ? <p className="guest-note">{page.quote.closed || (state === "awarded" ? words.decided : `${words.many} have closed.`)}</p> : <div className="guest-drop file-drop" data-over={over ? "true" : undefined}
              onDragOver={e => { if (e.dataTransfer.types.includes("Files")) { e.preventDefault(); setOver(true); } }}
              onDragLeave={() => setOver(false)} onDrop={drop}>
              <p>Drop your {tender ? words.one : "quote"} here, or</p>
              <button type="button" className="btn" disabled={sending} onClick={() => input.current?.click()}>{sending ? "Sending…" : "Choose files"}</button>
              <p className="guest-note">PDF, Word or Excel, several at once, up to {maxWords} each</p>
              <input ref={input} type="file" hidden multiple accept={QUOTE_TYPES.join(",")} onChange={e => { const f = Array.from(e.target.files ?? []); e.target.value = ""; void send(f); }} />
            </div>}
            {tender && state === "out_to_tender" && <p className="guest-note">Lodging again before closing replaces the earlier {words.one}.</p>}
            {files.length > 0 && <ul className="guest-sending" aria-label="Files sent">{files.map(f => <li key={f.key} data-state={f.state}>
              {f.state === "done" ? <span role="status">{f.words}</span>
                : f.state === "failed" || f.state === "cancelled" ? <span role={f.state === "failed" ? "alert" : "status"}>{f.name}: {f.words}</span>
                : <><span>{f.name}</span> <progress max={f.size || 1} value={f.sent} aria-label={`Sending ${f.name}`} /> <span className="guest-note">{f.state === "waiting" ? "Waiting" : `${Math.round((f.sent / (f.size || 1)) * 100)}%`}</span>
                  {" "}<button type="button" className="btn btn-small" onClick={() => cancel(f.key)}>Cancel</button></>}
            </li>)}</ul>}
            {status && <p className="guest-note" role="status">{status}</p>}
            {page.quote.received.length > 0 && <ul className="guest-received" aria-label="Received">
              {page.quote.received.map((r, i) => <li key={i}>{receipt(r)}</li>)}
            </ul>}
          </section>}
          </div>
        </>}
      </main>
    </div>
  );
}
