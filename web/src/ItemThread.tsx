// The responses on a register item: who wrote, when, to whom, and what a
// formal one decided. A reply is quick; a result is asked for on the kind's
// own form, so nobody decides a claim by accident. A response is frozen
// once sent: a later one supersedes it. Nothing here calls Jev or the model.

import { useEffect, useState } from "react";
import { centsWords, type DeliveryRecord, type ItemMessage } from "./deliveryApi";
import { askChat, useChatOn } from "./chatBrief";
import { Band, rowLabel, type SheetFill } from "./RegisterSheet";
import type { RegisterData } from "./registerData";
import { resultWords } from "./registerKinds";

/** "3:46 pm, Monday 23 November 2026" in Sydney, from an instant. */
export function stamp(at: string): string {
  const d = new Date(at);
  if (Number.isNaN(d.getTime())) return at;
  const time = d.toLocaleTimeString("en-AU", { hour: "numeric", minute: "2-digit", timeZone: "Australia/Sydney" });
  const day = d.toLocaleDateString("en-AU", { weekday: "long", day: "numeric", month: "long", year: "numeric", timeZone: "Australia/Sydney" });
  return `${time}, ${day}`;
}

/** What a formal response decided, in a few words. */
export function messageResult(m: ItemMessage, row: DeliveryRecord): string {
  const r = m.result;
  if (!r) return "";
  if (row.kind === "eot_claim") return resultWords(r, (row.details as { days_claimed?: number | null }).days_claimed);
  if (r.outcome === "approved") return `Approved at ${centsWords(r.approved_cents)}${r.held ? ", waiting for the principal" : ""}`;
  if (r.outcome === "rejected") return "Rejected";
  if (r.outcome === "more_information") return "More information asked for";
  return "Answered";
}

export function Responses({ row, data, onOpenDocument, fill }: { row: DeliveryRecord; data: RegisterData; onOpenDocument: (id: string) => void; fill?: SheetFill }) {
  const messages = row.messages ?? [];
  const out = (row.details as { direction?: string }).direction === "out";
  const [body, setBody] = useState("");
  // Chat opened the form with its words written in, unsent, for the PM to check.
  useEffect(() => { if (fill?.reply !== undefined) setBody(fill.reply); }, [fill]);
  const [to, setTo] = useState("");
  const [from, setFrom] = useState("");
  const closed = row.status === "withdrawn";
  // Draft asks chat for the reply's words, which land in the box for the PM
  // to edit; it reads Drafting… until chat's turn ends.
  const chatOn = useChatOn();
  const [drafting, setDrafting] = useState(false);
  const draft = () => {
    setDrafting(true);
    void askChat(`Draft a reply to ${rowLabel(row)} and put it in the reply box.`).finally(() => setDrafting(false));
  };
  const send = async () => {
    const list = to.split(/[,;\n]/).map(s => s.trim()).filter(Boolean);
    if (await data.respond(row, { body, to: list, from: from.trim() || undefined }, "Reply recorded.")) { setBody(""); setTo(""); setFrom(""); }
  };
  if (messages.length === 0 && closed) return null;
  return <Band title="Responses" className="register-thread">
    {messages.length === 0 && <p className="register-muted">No responses yet.</p>}
    {messages.map(m => <article key={m.id} className="register-message" data-side={m.side} data-superseded={m.superseded || undefined}>
      <p className="register-message-head">
        <strong>{m.recorded_for ? m.recorded_for : m.author}</strong>
        {m.recorded_for ? <span className="register-muted"> · recorded by {m.author}</span> : null}
        <span className="register-muted"> · {stamp(m.at)}</span>
        {m.formal && <> <span className="register-chip register-result-chip" data-outcome={m.result?.outcome}>{messageResult(m, row)}</span></>}
        {m.superseded && <span className="register-muted"> · superseded</span>}
      </p>
      {((m.to?.length ?? 0) > 0 || (m.cc?.length ?? 0) > 0) && <p className="register-muted register-message-to">
        {m.to?.length ? `To ${m.to.join(", ")}` : ""}{m.cc?.length ? `${m.to?.length ? " · " : ""}Cc ${m.cc.join(", ")}` : ""}</p>}
      {m.body && <blockquote className="register-quote">{m.body}</blockquote>}
      {(m.documents?.length ?? 0) > 0 && <p>{m.documents!.map(doc => <button key={doc.id} type="button" className="cell-link" onClick={() => onOpenDocument(doc.id)}>{doc.title}</button>)}</p>}
    </article>)}
    {!closed && <form className="register-reply" onSubmit={e => { e.preventDefault(); if (body.trim()) void send(); }}>
      <textarea className="register-body field-plain" aria-label="Reply" value={body} maxLength={20000} rows={2} placeholder={out ? "Write a reply, or record theirs" : "Write a reply"} onChange={e => setBody(e.target.value)} />
      {body.trim() !== "" && <div className="register-reply-fields">
        <label className="register-field">To <input className="input" value={to} maxLength={1000} placeholder="Addresses, separated by commas (optional)" aria-label="To" onChange={e => setTo(e.target.value)} /></label>
        <label className="register-field">Said by <input className="input" value={from} maxLength={200} placeholder="Leave blank when it is yours; name them when you are recording their reply" aria-label="Said by" onChange={e => setFrom(e.target.value)} /></label>
      </div>}
      <p className="register-reply-actions"><button className="btn btn-small" disabled={data.busy || !body.trim()}>Record reply</button>
        <span className="register-muted"> A reply is correspondence, not a direction. Only a result decides the item.</span>
        {chatOn && !body.trim() && <button type="button" className="cell-link register-draft" disabled={drafting} onClick={draft}>{drafting ? "Drafting…" : "Draft"}</button>}</p>
    </form>}
  </Band>;
}

/**
 * Who an item is addressed to, and Lodge: the PM's press that links and
 * mails each outside address. A person outside the organisation opens the
 * item from that email, and signs in from a second link to reply. Shown
 * only where the server has outside parties switched on.
 */
export function Addressed({ row, data }: { row: DeliveryRecord; data: RegisterData }) {
  const list = row.addressees ?? [];
  const of = (role: string) => list.filter(a => a.role === role).map(a => a.email).join(", ");
  const [to, setTo] = useState(of("to"));
  const [cc, setCc] = useState(of("cc"));
  const [responder, setResponder] = useState(of("responder"));
  if (!data.view?.parties) return null;
  const out = (row.details as { direction?: string }).direction === "out";
  const split = (s: string) => s.split(/[,;\n]/).map(x => x.trim()).filter(Boolean);
  const changed = to !== of("to") || cc !== of("cc") || responder !== of("responder");
  const outside = list.filter(a => a.outside);
  const save = (notify: boolean) => data.address(row, { to: split(to), cc: split(cc), responder: responder.trim(), notify });
  const state = (a: { claimed?: boolean; opened?: string }) => a.claimed ? "signed in" : a.opened ? `opened ${stamp(a.opened)}` : "not opened yet";
  return <Band title="Addressed to" className="register-addressed">
    {list.filter(a => a.role !== "raiser").length === 0 && <p className="register-muted">Nobody outside your organisation has been sent this item.</p>}
    {list.length > 0 && <ul className="register-addressees">{list.map(a => <li key={a.role + a.email}>
      <span className="register-chip">{a.role === "raiser" ? "Raised by" : a.role === "responder" ? "Responder" : a.role === "cc" ? "Cc" : "To"}</span> {a.email}
      {a.outside ? <span className="register-muted"> · {state(a)}</span> : <span className="register-muted"> · in your organisation</span>}</li>)}</ul>}
    <div className="register-reply-fields">
      <label className="register-field">To <input className="input" value={to} maxLength={2000} placeholder="Email addresses, separated by commas" aria-label="Addressed to" onChange={e => setTo(e.target.value)} /></label>
      <label className="register-field">Cc <input className="input" value={cc} maxLength={2000} placeholder="Copied in (optional)" aria-label="Copied to" onChange={e => setCc(e.target.value)} /></label>
      {out && <label className="register-field">Responder <input className="input" value={responder} maxLength={320} placeholder="The one address whose reply decides it" aria-label="Responder" onChange={e => setResponder(e.target.value)} /></label>}
    </div>
    <p><button type="button" className="btn btn-primary btn-small" disabled={data.busy || (!to.trim() && !cc.trim() && !responder.trim())} onClick={() => void save(true)}>{outside.length ? "Lodge again and notify" : "Lodge and notify"}</button>{" "}
      <button type="button" className="cell-link" disabled={data.busy || !changed} onClick={() => void save(false)}>Save without notifying</button></p>
    <p className="register-muted">Lodge sends each outside address one email with a link that opens this item to read. It carries no words from the item. Once lodged, the item's words are frozen: fix a mistake by withdrawing it and lodging another.</p>
  </Band>;
}
