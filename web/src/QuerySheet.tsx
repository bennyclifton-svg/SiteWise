// The sheet of a tender query (docs/plans/2026-11-26-tender-management.md,
// slice 4): a tenderer's question on a package out to tender. It is
// answered once, to every tenderer, in an addendum (the Tender sheet's Add
// addendum picks it); or, when the answer is commercially sensitive to the
// firm that asked, to that firm alone, marked private with a reason. The
// firm shown here is the project team's to see and is printed to no other
// firm. Every edit goes through POST /ops (delivery.edit) with Undo; the
// number, the due date and the status words are Go's; nothing here calls
// Jev or the model. A private answer leaves through Send, which the PM
// presses.

import { useEffect, useState } from "react";
import { request } from "./api";
import { dialogOf } from "./chatView";
import { ConfirmDialog } from "./ConfirmDialog";
import { longDate } from "./Delivery";
import { numberLabel, type DeliveryRecord, type QueryDetails } from "./deliveryApi";
import type { RegisterData } from "./registerData";
import { Band } from "./RegisterSheet";
import { clockWords } from "./tenderTime";

/** How the due date was reached, in words beside it. */
function dueWords(row: DeliveryRecord, data: RegisterData): string {
  if (!row.target_date) return "No due date";
  const days = data.view?.response_days ?? 5;
  switch (row.due_basis) {
    case "typed": return "You typed this date.";
    case "questions_close": return "The package's questions close, which is earlier than the response time, so the answer can still go in an addendum.";
    case "default": return `${days} working days after it was asked (typical).`;
    default: return `${days} working days after it was asked, the project's response time.`;
  }
}

export function QueryDetail({ row, data }: { row: DeliveryRecord; data: RegisterData }) {
  const d = row.details as QueryDetails;
  const label = numberLabel(row.kind, row.number);
  const [marking, setMarking] = useState(false);
  const [email, setEmail] = useState("");
  const save = (fields: Record<string, unknown>, done = "Saved.") =>
    data.run([{ op: "delivery.edit", fields: { item: row.id, ...fields } }], done, "sheet");
  // The firm's recorded address, for Send's To line.
  useEffect(() => {
    setEmail("");
    if (!d.firm_id) return;
    let stopped = false;
    request<{ firms?: { id: string; email: string }[] }>("GET", "/firms")
      .then(body => { if (!stopped) setEmail(body.firms?.find(f => f.id === d.firm_id)?.email ?? ""); })
      .catch(() => undefined);
    return () => { stopped = true; };
  }, [d.firm_id]);

  const open = row.status === "open";
  const inAddendum = !!d.answered_in;
  const fromLink = d.asked_via === "link";
  const asked = d.asked_at ? `${longDate(d.asked_on)}, ${clockWords(d.asked_at)}, on the firm's link` : d.asked_on ? `${longDate(d.asked_on)}, typed in` : "Typed in";
  // Send opens filled in, To that firm alone; the PM presses Send.
  const sendAnswer = () => {
    dialogOf("send")?.open({ to: email, subject: `${label} ${row.title}`.trim(), note: `Your question:\n${d.question ?? ""}\n\nOur answer:\n` });
  };

  return <>
    <p className="register-send-what" role="status">{row.status_words || "Open"}.{open && row.target_date ? ` Due ${longDate(row.target_date)}. ${dueWords(row, data)}` : ""}</p>
    <Band title="Particulars"><div className="pf-grid register-grid">
      <div className="pf-row"><span className="pf-label">Package</span><span className="pf-value">{row.package_title || "—"}</span></div>
      <div className="pf-row"><span className="pf-label">Asked by</span><span className="pf-value">{d.raised_by || "Not recorded"}
        <span className="register-muted"> · seen by the project team only; no other tenderer is told who asked</span></span></div>
      <div className="pf-row"><span className="pf-label">Asked</span><span className="pf-value">{asked}</span></div>
      <div className="pf-row"><span className="pf-label">Due</span><span className="pf-value">{row.target_date ? longDate(row.target_date) : "—"}
        {row.late_days ? <span className="register-chip" data-band="late"> {row.late_days} {row.late_days === 1 ? "working day" : "working days"} late</span> : null}
        {row.target_date && <span className="register-muted"> · {dueWords(row, data)}</span>}</span></div>
    </div></Band>
    <Band title="Question">
      {fromLink || inAddendum
        ? <><p className="register-council">{d.question}</p>
          {fromLink && <p className="register-muted">The firm's own words, as typed on its link. Reword them in the addendum's answer if they would identify the firm.</p>}</>
        : <textarea className="register-body" aria-label="Question" key={`${row.id}-${row.version}-question`} defaultValue={d.question ?? ""} maxLength={2000} rows={4} disabled={data.busy}
          onBlur={e => { const v = e.target.value.trim(); if (v && v !== (d.question ?? "")) void save({ question: v }); }} />}
    </Band>
    <Band title="Answer">
      {inAddendum ? <p>{row.status_words}. It went to every tenderer; an issued addendum is never changed.</p>
        : row.status === "withdrawn" ? <p className="register-muted">Withdrawn: no answer is owed. Reopen it from the three dots.</p>
        : d.private ? <>
          <p><span className="register-chip">{open ? "Private answer" : "Answered privately"}</span> <span className="register-muted">Reason:</span> {d.private_reason}</p>
          <p className="register-muted">It goes to {d.raised_by || "the firm that asked"} alone and is never put in an addendum.</p>
          {open && <p className="register-line-actions">
            <button type="button" className="btn btn-small" disabled={data.busy || !dialogOf("send")} title={email ? `Opens Send to ${email}; you press Send` : "Opens Send; add the firm's address under To"} onClick={sendAnswer}>Send the answer…</button>{" "}
            <button type="button" className="btn btn-small" disabled={data.busy} onClick={() => void save({ status: "answered" }, "Marked answered privately.")}>Mark answered</button>{" "}
            <button type="button" className="cell-link" disabled={data.busy} onClick={() => void save({ private: false }, "No longer private.")}>Not private</button></p>}
        </> : <>
          <p>Answer it once, to every tenderer: on the package's Tender sheet, <strong>Add addendum</strong> lists this query to pick. It reads Answered when that addendum is issued.</p>
          <p className="register-line-actions"><button type="button" className="cell-link" disabled={data.busy} onClick={() => setMarking(true)}>Answer this firm privately…</button>
            <span className="register-muted"> Only when the answer is commercially sensitive to the firm that asked.</span></p>
        </>}
    </Band>
    {marking && <PrivateDialog label={label} busy={data.busy} onCancel={() => setMarking(false)}
      onConfirm={reason => { setMarking(false); void save({ private: true, private_reason: reason }, "Marked private."); }} />}
  </>;
}

function PrivateDialog({ label, busy, onCancel, onConfirm }: { label: string; busy: boolean; onCancel: () => void; onConfirm: (reason: string) => void }) {
  const [reason, setReason] = useState("");
  return <ConfirmDialog tone="plain" title={`Answer ${label} privately?`}
    message="Answers normally go to every tenderer in an addendum. A private answer goes to the firm that asked alone, and only because it is commercially sensitive to that firm. Give the reason; it is kept on the register."
    confirmLabel="Mark private" busy={busy} busyLabel="Saving…" confirmDisabled={!reason.trim()} onCancel={onCancel} onConfirm={() => onConfirm(reason.trim())}>
    <label className="register-field">Reason<input className="input" value={reason} maxLength={300} autoFocus onChange={e => setReason(e.target.value)} aria-label="Reason" /></label>
  </ConfirmDialog>;
}
