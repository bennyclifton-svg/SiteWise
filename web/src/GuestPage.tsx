import { useEffect, useRef, useState, type DragEvent } from "react";
import { TraceBand } from "./TracePage";
import { Wordmark } from "./Wordmark";
import { closedWords, clockWords, dayWords, daysUntil, receiptWords, zoneWords } from "./tenderTime";

// The one page a guest sees (docs/plans/2026-11-17-guest-access.md, Task 9):
// what was shared, nothing else. No navigation, no account, no chat, no
// sign-up. The token rides in the link's fragment, which the browser never
// sends to a server; it is posted once for the guest cookie and cleared
// from the address bar.

interface GuestDocument { id: string; number: string; title: string; revision: string }
interface GuestIssue { id: string; number: number; reporting_date: string }
interface Page {
  /** The link this page was opened on; sent back on every download and upload. */
  share: string;
  kind: "documents" | "report" | "package";
  title: string;
  project: string;
  from: string;
  to: string;
  works_until: string;
  documents: GuestDocument[];
  issues: GuestIssue[];
  quote?: {
    closed?: string; received: Received[];
    /** The link came with a Release: its closing (absent for none), the late rule, and whether it is out to tender now. */
    released?: boolean; closes_at?: string; accept_late?: boolean; out_to_tender?: boolean;
  };
}

interface Received { filename: string; received_on: string; received_at?: string }

/** One file of a lodgement, as it goes. */
interface Sending { key: string; name: string; sent: number; size: number; state: "waiting" | "sending" | "done" | "failed"; words: string }

const GONE = "This link has expired or been withdrawn. Ask the person who sent it for a new one.";
const QUOTE_TYPES = [".pdf", ".docx", ".xlsx"];
const MAX_QUOTE = 50 << 20;
// A link released for tender takes tender packages too big for email (owner, 26 November 2026).
const MAX_TENDER = 200 << 20;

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

/** The closing line at the head of a released link's page, or null. */
function closingLine(q: NonNullable<Page["quote"]>, now: Date): string | null {
  if (!q.released || !q.closes_at || q.closed === "This tender has been awarded.") return null;
  if (now < new Date(q.closes_at)) {
    return `Closes ${daysUntil(q.closes_at, now)}, ${dayWords(q.closes_at)} at ${clockWords(q.closes_at)} ${zoneWords(q.closes_at)}`;
  }
  if (q.closed) return q.closed;
  return `Tenders closed at ${closedWords(q.closes_at)}. You can still lodge; it will be marked late.`;
}

/** sendFile lodges one file with its progress; it resolves with the server's receipt. */
function sendFile(file: File, share: string, onProgress: (sent: number) => void): Promise<Received> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", `/api/guest/quote?name=${encodeURIComponent(file.name)}`);
    xhr.withCredentials = true;
    if (share) xhr.setRequestHeader("X-Guest-Share", share);
    xhr.upload.onprogress = e => { if (e.lengthComputable) onProgress(e.loaded); };
    xhr.onload = () => {
      if (xhr.status === 201) { try { resolve(JSON.parse(xhr.responseText) as Received); } catch { reject(new Error("The file was sent, but the receipt could not be read. Reload the page.")); } return; }
      reject(new Error(xhr.status === 401 ? GONE : xhr.responseText.trim() || "The file could not be sent. Try again."));
    };
    xhr.onerror = () => reject(new Error("The upload was interrupted. Send the file again."));
    xhr.send(file);
  });
}

export default function GuestPage() {
  const [page, setPage] = useState<Page | null>(null);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [sending, setSending] = useState(false);
  const [files, setFiles] = useState<Sending[]>([]);
  const [over, setOver] = useState(false);
  const input = useRef<HTMLInputElement>(null);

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

  const tender = !!page?.quote?.released;
  const max = page?.quote?.out_to_tender ? MAX_TENDER : MAX_QUOTE;
  const maxWords = `${max >> 20} MB`;
  // Several files go one after another, each with its own progress line
  // and the server's receipt. A refused file says why; the rest still go.
  const send = async (chosen: File[]) => {
    if (!chosen.length || sending) return;
    const batch: Sending[] = chosen.map((f, i) => {
      const ext = f.name.slice(f.name.lastIndexOf(".")).toLowerCase();
      const why = !QUOTE_TYPES.includes(ext) ? "Send a PDF, Word or Excel file." : f.size > max ? `The file is larger than ${maxWords}.` : "";
      return { key: `${Date.now()}-${i}`, name: f.name, sent: 0, size: f.size, state: why ? "failed" : "waiting", words: why };
    });
    setFiles(batch); setSending(true); setStatus("");
    const patch = (key: string, change: Partial<Sending>) => setFiles(all => all.map(x => x.key === key ? { ...x, ...change } : x));
    for (const [i, file] of chosen.entries()) {
      const item = batch[i];
      if (item.state === "failed") continue;
      patch(item.key, { state: "sending" });
      try {
        const got = await sendFile(file, page?.share ?? "", sent => patch(item.key, { sent }));
        patch(item.key, { state: "done", sent: file.size, words: receipt({ ...got, filename: got.filename || file.name }) });
      } catch (e) {
        const words = e instanceof Error ? e.message : "The file could not be sent. Try again.";
        patch(item.key, { state: "failed", words });
        if (words === GONE) { setSending(false); setPage(null); setError(GONE); return; }
      }
    }
    setSending(false);
    await load();
    // A received file is in the page's receipts now; only refusals stay listed.
    setFiles(all => all.filter(x => x.state === "failed"));
  };
  const drop = (e: DragEvent) => {
    e.preventDefault(); setOver(false);
    void send(Array.from(e.dataTransfer.files));
  };
  const closing = page?.quote ? closingLine(page.quote, new Date()) : null;
  // Download all: the issue and every document in one zip, beside the first list.
  const downloadAll = page && <> <a className="btn btn-small" href={`/api/guest/documents.zip?share=${page.share}`} download>Download all</a></>;

  return (
    <div className="trace-home guest-page">
      <header className="trace-home-bar"><Wordmark height={28} /></header>
      <main id="main" className="trace-home-sheet">
        {!page ? <div className="guest-gone">
          {error ? <p role="alert">{error}</p> : <p role="status">Opening…</p>}
        </div> : <>
          <TraceBand title={page.title} meta={<>{page.project} · from {page.from} to {page.to} · works until {shown(page.works_until)}</>} />
          {closing && <p className="guest-closing" role="status">{closing}</p>}
          {page.issues.length > 0 && <section className="guest-section" aria-label="Issues">
            <h2 className="guest-head">{page.kind === "package" ? "Request" : "Report"}{page.documents.length === 0 && downloadAll}</h2>
            <table className="pl-table"><tbody>
              {page.issues.map((i, n) => <tr key={i.id}>
                <th scope="row">Issue {i.number}{n === 0 && page.issues.length > 1 ? " (latest)" : ""}</th>
                <td>{shown(i.reporting_date)}</td>
                <td className="pl-num"><a className="btn btn-small" href={`/api/guest/issues/${i.id}/file?share=${page.share}`} download>Download</a></td>
              </tr>)}
            </tbody></table>
          </section>}
          {page.documents.length > 0 && <section className="guest-section" aria-label="Documents">
            <h2 className="guest-head">Documents{downloadAll}</h2>
            <table className="pl-table">
              <thead><tr><th scope="col">Number</th><th scope="col">Title</th><th scope="col">Revision</th><th scope="col"><span className="sr-only">Download</span></th></tr></thead>
              <tbody>{page.documents.map(d => <tr key={d.id}>
                <th scope="row">{d.number}</th><td>{d.title}</td><td>{d.revision}</td>
                <td className="pl-num"><a className="btn btn-small" href={`/api/guest/documents/${d.id}/file?share=${page.share}`} download>Download</a></td>
              </tr>)}</tbody>
            </table>
          </section>}
          {page.kind === "documents" && page.documents.length === 0 && <p className="guest-note">These documents are no longer shared.</p>}
          {page.quote && <section className="guest-section" aria-label={tender ? "Your tender" : "Your quote"}>
            <h2 className="guest-head">{tender ? "Your tender" : "Your quote"}</h2>
            {page.quote.closed ? <p className="guest-note">{page.quote.closed}</p> : <div className="guest-drop file-drop" data-over={over ? "true" : undefined}
              onDragOver={e => { if (e.dataTransfer.types.includes("Files")) { e.preventDefault(); setOver(true); } }}
              onDragLeave={() => setOver(false)} onDrop={drop}>
              <p>Drop your {tender ? "tender" : "quote"} here, or</p>
              <button type="button" className="btn" disabled={sending} onClick={() => input.current?.click()}>{sending ? "Sending…" : "Choose files"}</button>
              <p className="guest-note">PDF, Word or Excel, several at once, up to {maxWords} each</p>
              {tender && <p className="guest-note">Lodging again before closing replaces the earlier tender.</p>}
              <input ref={input} type="file" hidden multiple accept={QUOTE_TYPES.join(",")} onChange={e => { const f = Array.from(e.target.files ?? []); e.target.value = ""; void send(f); }} />
            </div>}
            {files.length > 0 && <ul className="guest-sending" aria-label="Files sent">{files.map(f => <li key={f.key} data-state={f.state}>
              {f.state === "done" || f.state === "failed"
                ? <span role={f.state === "failed" ? "alert" : "status"}>{f.state === "failed" ? `${f.name}: ${f.words}` : f.words}</span>
                : <><span>{f.name}</span> <progress max={f.size || 1} value={f.sent} aria-label={`Sending ${f.name}`} /> <span className="guest-note">{f.state === "waiting" ? "Waiting" : `${Math.round((f.sent / (f.size || 1)) * 100)}%`}</span></>}
            </li>)}</ul>}
            {status && <p className="guest-note" role="status">{status}</p>}
            {page.quote.received.length > 0 && <ul className="guest-received">
              {page.quote.received.map((r, i) => <li key={i}>{receipt(r)}</li>)}
            </ul>}
          </section>}
        </>}
      </main>
    </div>
  );
}
