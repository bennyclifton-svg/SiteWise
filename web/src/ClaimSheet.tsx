// The sheet of an EOT claim, a variation claim, a notice of delay, an
// instruction or a letter. Each is received from another party, or raised
// by the host and lodged with one (owner, 25 November 2026: a builder
// hosting the project lodges its EOT claims with the principal). The PM
// records the item; its fields save through POST /ops (delivery.edit) with
// Undo. A result or an answer is a formal response: it is written on the
// item's thread, frozen, and a later one supersedes it. Dates, lateness,
// totals and the approval limit are Go's; nothing here calls Jev or the
// model.

import { useEffect, useRef, useState, type ReactNode } from "react";
import { request } from "./api";
import { Band, CardLine, cardTitle, ItemCard, Particulars, SheetBody } from "./RegisterSheet";
import { longDate } from "./Delivery";
import { Addressed, Responses } from "./ItemThread";
import { centsText, centsWords, numberLabel, type ClaimDetails, type DeliveryRecord, type EOTResult, type VariationClaimDetails } from "./deliveryApi";
import type { RegisterData } from "./registerData";
import { KIND, resultWords } from "./registerKinds";
import { dialogOf } from "./chatView";
import { DescribeBar, DraftedNote, DraftedSendCheck, DraftedStrip } from "./DescribeBar";
import { IconDraft } from "./icons";
import { stamp } from "./ItemThread";
import type { SheetFill } from "./RegisterSheet";

interface Props {
  row: DeliveryRecord;
  data: RegisterData;
  projectId: string;
  onOpenMessage: (id: string) => void;
  onOpenDocument: (id: string) => void;
  /** What chat wrote into the reply box (dialog respond). */
  fill?: SheetFill;
  /** The item's history, folded, last in the main column. */
  history?: ReactNode;
}

const OUTCOMES: [EOTResult["outcome"], string][] = [["granted", "Granted"], ["granted_in_part", "Granted in part"], ["rejected", "Rejected"], ["more_information", "More information needed"]];

// Standard words for each result, to keep or type over.
const EOT_WORDING: Record<EOTResult["outcome"], string> = {
  granted: "The claim is granted for the days stated.",
  granted_in_part: "The claim is granted in part, for the days stated, for these reasons:",
  rejected: "The claim is rejected, for these reasons:",
  more_information: "Before the claim can be assessed, please provide:",
};

type Details = ClaimDetails & VariationClaimDetails;

/** Each result's standard wording from the type list, over the built-in words. */
function wordingOf<K extends string>(data: RegisterData, kind: string, fallback: Record<K, string>): Record<K, string> {
  const out = { ...fallback };
  for (const r of data.view?.types?.find(t => t.kind === kind)?.results ?? []) if (r.id in out && r.words) out[r.id as K] = r.words;
  return out;
}

export function ClaimDetail({ row, data, projectId, onOpenMessage, onOpenDocument, fill, history }: Props) {
  const d = row.details as Details;
  const save = (fields: Record<string, unknown>, label = "Saved.") =>
    data.run([{ op: "delivery.edit", fields: { item: row.id, ...fields } }], label, "sheet");
  const k = (name: string) => `${row.id}-${row.version}-${name}`;
  // What SiteWise drafted is orange with its source until the PM edits it
  // or confirms it (2026-12-06-drafting-with-the-model).
  const drafted = d.drafted ?? {};
  const confirm = (field: string | true) => save({ confirm_drafted: field === true ? true : [field] }, field === true ? "Confirmed what SiteWise drafted." : "Confirmed.");
  const marked = (field: string) => (drafted[field] ? "" : undefined);
  const note = (field: string) => drafted[field] ? <DraftedNote source={drafted[field]} onConfirm={() => void confirm(field)} /> : null;
  const day = (name: "received_on" | "delay_from" | "delay_to", label: string, after?: ReactNode) =>
    <label className="pf-row" data-drafted={marked(name)}><span className="pf-label">{label}</span><span className="pf-value">
      <input type="date" className="input register-date" key={k(name)} defaultValue={d[name] ?? ""} disabled={data.busy} aria-label={label}
        onBlur={e => { if (e.target.value !== (d[name] ?? "")) void save({ [name]: e.target.value || null }); }} />{after}{note(name)}</span></label>;
  const daysClaimed = <label className="pf-row" data-drafted={marked("days_claimed")}><span className="pf-label">Days claimed</span><span className="pf-value">
    <input type="number" min={0} max={3650} className="input register-days-input" key={k("days_claimed")} defaultValue={d.days_claimed ?? ""} placeholder="Number of days" disabled={data.busy} aria-label="Days claimed"
      onBlur={e => { const v = e.target.value === "" ? null : Number(e.target.value); if (v !== (d.days_claimed ?? null)) void save({ days_claimed: v }); }} />{note("days_claimed")}</span></label>;

  const kind = row.kind;
  // The guidance in each empty field is the type list's (data, not code).
  const guide = data.view?.types?.find(t => t.kind === kind)?.guidance ?? {};
  const items = data.view?.items ?? [];
  const notices = items.filter(r => r.kind === "delay_notice");
  const eots = items.filter(r => r.kind === "eot_claim");
  // Raised: the host lodged it, and the other party owes the response.
  const out = d.direction === "out";
  const who = out ? "they have" : "you have";
  const period = kind === "eot_claim"
    ? `${data.view?.eot_days ?? 28} days ${who} to respond${data.view?.eot_typical ? ", SiteWise's default; check your contract" : ", the project's period"}`
    : kind === "letter" ? `${data.view?.response_days ?? 5} working days ${who} to respond${data.view?.response_typical ? " (typical)" : ""}`
      : kind === "variation_claim" ? "SiteWise has no default period for a variation claim; set the due date from your contract"
        : "No response is owed; it is recorded";
  const dated = out ? (kind === "letter" ? "Sent" : kind === "instruction" ? "Issued" : "Lodged") : "Received";
  const owesDate = kind === "eot_claim" || kind === "letter";
  const dueLine = row.target_date ? `${out ? "Their response" : "Response"} due ${longDate(row.target_date)}` : owesDate ? `No due date: add the date it was ${dated.toLowerCase()}` : "";
  const message = kind === "letter" ? "Letter" : kind === "instruction" ? "Instruction" : kind === "delay_notice" ? "Notice" : "Claim";
  const words: { field: "body" | "cause" | "description"; hint: string } = kind === "letter" ? { field: "body", hint: out ? "What the letter says" : "What the letter says, in their words" }
    : kind === "instruction" ? { field: "body", hint: out ? "What is instructed" : "What is instructed, in their words" }
      : kind === "variation_claim" ? { field: "description", hint: out ? "What the variation is for" : "What the variation is for, in their words" }
        : { field: "cause", hint: out ? "What caused the delay" : "What caused the delay, in their words" };

  // Send carries an item we raised to the other party, as a numbered
  // transmittal through the one send path; the PM presses Send in the dialog.
  const label = numberLabel(row.kind, row.number);
  const openSend = () => dialogOf("send")?.open({ rfi: row.id, to: row.owner_text.includes("@") ? row.owner_text : "", subject: `${label} ${row.title}`.trim(), note: (d[words.field] as string | undefined) ?? "" });
  // Send counts what is still drafted and confirms it in one click; it warns, it does not block.
  const [checking, setChecking] = useState(false);
  const send = () => { if (Object.keys(drafted).length) setChecking(true); else openSend(); };
  const kindName = kind === "eot_claim" ? "EOT claim" : (KIND[kind]?.[0] ?? "item").toLowerCase();
  const draftPrompt = (said: string) => `Draft ${label || `this ${kindName}`} (the ${kindName} we are raising${row.owner_text ? ` with ${row.owner_text}` : ""})${said ? `: ${said}` : ", from the project's records."}`;
  const describe = kind === "eot_claim" ? "Describe the delay: what happened, when, and why it was beyond your control"
    : kind === "delay_notice" ? "Describe the delay and what caused it"
      : kind === "variation_claim" ? "Describe the variation, its cost and any time"
        : kind === "instruction" ? "Describe the instruction" : "Describe the letter";
  const mail = row.thread ?? [];
  // The EOT claims that carry this variation claim's time.
  const itsTime = kind === "variation_claim" ? eots.filter(e => (e.details as ClaimDetails).variation_item_id === row.id || e.id === d.eot_item_id) : [];
  const raiseTime = () => data.run([{ op: "delivery.add", fields: { kind: "eot_claim", title: row.title, received_on: d.received_on ?? null, ...(out ? { direction: "out" } : {}),
    ...(d.raised_by ? { raised_by: d.raised_by } : {}), ...(d.days_claimed != null ? { days_claimed: d.days_claimed } : {}), ...(row.owner_text ? { owner_text: row.owner_text } : {}),
    details: { variation_item_id: row.id } } }], `Raised the EOT claim for ${label}'s time.`, "sheet");

  // A line of the card that saves as it loses focus, as the side's fields do.
  const cardText = (name: "raised_by" | "ref", label: string, hint: string, max = 200) => {
    const value = (d[name] as string | undefined) ?? "";
    return <CardLine label={label}><input className="field-plain" key={k(name)} defaultValue={value} maxLength={max} placeholder={guide[name] ?? hint} disabled={data.busy} aria-label={label}
      onBlur={e => { if (e.target.value.trim() !== value) void save({ [name]: e.target.value.trim() }); }} /></CardLine>;
  };
  const sent = mail.some(m => m.direction === "out");

  return <SheetBody side={<Particulars>
      <label className="pf-row"><span className="pf-label">Direction</span><span className="pf-value">
        <select className="input" value={out ? "out" : "in"} disabled={data.busy} aria-label="Direction"
          onChange={e => void save({ direction: e.target.value }, e.target.value === "out" ? "Marked as raised by you." : "Marked as received.")}>
          <option value="in">Received from another party</option><option value="out">Raised by us</option>
        </select></span></label>
      {day("received_on", dated)}
      {(kind === "eot_claim" || kind === "delay_notice") && day("delay_from", "Delay from")}
      {kind === "eot_claim" && day("delay_to", "Delay to")}
      {kind === "variation_claim" && <label className="pf-row" data-drafted={marked("claimed")}><span className="pf-label">Amount claimed</span><span className="pf-value">
        <input className="input register-money-input" inputMode="decimal" key={k("claimed")} defaultValue={centsText(d.claimed_cents)} maxLength={20} placeholder="Dollars, ex GST" disabled={data.busy} aria-label="Amount claimed"
          onBlur={e => { const v = e.target.value.trim(); if (v !== centsText(d.claimed_cents)) void save({ claimed: v || null }); }} />{note("claimed")}</span></label>}
      {(kind === "eot_claim" || kind === "variation_claim") && daysClaimed}
      {kind === "variation_claim" && <label className="pf-row" data-drafted={marked("target_date")}><span className="pf-label">Due</span><span className="pf-value">
        <input type="date" className="input register-date" key={k("due")} defaultValue={row.target_date ?? ""} disabled={data.busy} aria-label="Response due"
          onBlur={e => { if (e.target.value !== (row.target_date ?? "")) void save({ target_date: e.target.value || null }); }} />{note("target_date")}</span></label>}
      {kind !== "variation_claim" && row.target_date && <div className="pf-row" data-drafted={marked("target_date")}><span className="pf-label">Due</span>
        <span className="pf-value" data-band={row.late_days ? "late" : undefined}>{row.target_date}{row.late_days ? ` · ${row.late_days} ${row.late_days === 1 ? "day" : "days"} late` : ""}{note("target_date")}</span></div>}
      {kind === "eot_claim" && <label className="pf-row"><span className="pf-label">Notice of delay</span><span className="pf-value">
        <select className="input" value={d.notice_id ?? ""} disabled={data.busy} aria-label="Notice of delay"
          onChange={e => void save({ details: { notice_id: e.target.value } }, e.target.value ? "Linked the notice." : "Unlinked the notice.")}>
          <option value="">{notices.length ? "None linked" : "No notice of delay is recorded"}</option>
          {notices.map(n => <option key={n.id} value={n.id}>{numberLabel(n.kind, n.number)} · {n.title}</option>)}
        </select></span></label>}
      {kind === "variation_claim" && <label className="pf-row"><span className="pf-label">Its time</span><span className="pf-value">
        <select className="input" value={d.eot_item_id ?? ""} disabled={data.busy} aria-label="EOT claim for its time"
          onChange={e => void save({ details: { eot_item_id: e.target.value } }, e.target.value ? "Linked the EOT claim." : "Unlinked the EOT claim.")}>
          <option value="">{eots.length ? "No EOT claim linked" : "No EOT claim is recorded"}</option>
          {eots.map(n => <option key={n.id} value={n.id}>{numberLabel(n.kind, n.number)} · {n.title}</option>)}
        </select></span></label>}
      {kind === "variation_claim" && <p className="register-muted register-side-note">
        {itsTime.length > 0 ? <>Its time is {itsTime.map(e => numberLabel(e.kind, e.number)).join(", ")}. </> : d.days_claimed ? <>Its {d.days_claimed} days are not yet an EOT claim. </> : null}
        {itsTime.length === 0 && <button type="button" className="cell-link" disabled={data.busy} onClick={() => void raiseTime()}>Raise the EOT claim for its time</button>}</p>}
    </Particulars>}>
    <ItemCard title={cardTitle(kind, out)}
      foot={<>
        {checking && <DraftedSendCheck drafted={drafted} busy={data.busy} act="open Send"
          onConfirm={() => void confirm(true).then(ok => { setChecking(false); if (ok) openSend(); })} onCancel={() => setChecking(false)} />}
        {out && <button type="button" className="btn btn-small" disabled={data.busy || !dialogOf("send")} title="Opens Send filled in; you press Send" onClick={send}>{sent ? "Send again…" : "Send…"}</button>}
        {!out && d.message_id && <button type="button" className="btn btn-small" onClick={() => onOpenMessage(d.message_id!)}>Open the message</button>}
        <p className="compose-note" role="status">{dueLine ? `${dueLine}. ` : ""}{drafted.target_date ? "SiteWise drafted this date from the sender's own; check it" : row.target_date && row.due_basis === "typed" ? "You typed this date." : period}.</p>
      </>}>
      <DraftedStrip drafted={drafted} busy={data.busy} onConfirmAll={() => void confirm(true)} />
      {out ? <CardLine label="To"><input className="field-plain" key={k("owner")} defaultValue={row.owner_text} maxLength={200} placeholder="Who it goes to: a firm or a person" disabled={data.busy} aria-label="To"
          onBlur={e => { if (e.target.value.trim() !== row.owner_text) void data.run([{ op: "delivery.edit", fields: { item: row.id, owner_text: e.target.value.trim() } }], "Saved.", "sheet"); }} /></CardLine>
        : cardText("raised_by", "From", "Who sent it: a firm or a person")}
      {cardText("ref", "Their ref", out ? "Their number for it, once they give one" : "Their own number, if any", 100)}
      {/* The subject is the item's number and its title: the title is the PM's to type, or SiteWise's to draft. */}
      <CardLine label="Subject" drafted={!!drafted.title}>{label && <span className="compose-prefix">{label}</span>}
        <input className="field-plain" key={k("title")} defaultValue={row.title} maxLength={200} disabled={data.busy} aria-label="Subject"
          onBlur={e => { const v = e.target.value.trim(); if (!v) e.target.value = row.title; else if (v !== row.title) void save({ title: v }, "Renamed."); }} />{note("title")}</CardLine>
      <textarea className="compose-body field-plain" aria-label={message} key={k(words.field)} defaultValue={d[words.field] ?? ""} maxLength={8000} rows={kind === "letter" ? 6 : 5} disabled={data.busy} placeholder={guide[words.field] ?? words.hint}
        data-drafted={marked(words.field)}
        onBlur={e => { if (e.target.value !== (d[words.field] ?? "")) void save({ [words.field]: e.target.value }); }} />
      {drafted[words.field] && <p className="compose-pad compose-drafted">{note(words.field)}</p>}
      {out && !sent && <DescribeBar prompt={draftPrompt} disabled={data.busy} placeholder={describe} label={`Describe what ${label || "it"} should say`} />}
      {mail.length > 0 && <ul className="compose-attach compose-mail" aria-label="Mail">
        {mail.map(m => <li key={m.id}>{m.direction === "out" ? `Sent${m.number ? ` as TR-${String(m.number).padStart(3, "0")}` : ""} to ${m.with}` : `Reply from ${m.with}`}, {stamp(m.at)}{" "}
          <button type="button" className="cell-link" onClick={() => onOpenMessage(m.id)}>Open</button></li>)}
      </ul>}
    </ItemCard>
    {kind === "letter" && <LetterAnswer row={row} data={data} out={out} />}
    {kind === "eot_claim" && <ResultForm key={`r-${JSON.stringify(d.result ?? null)}`} row={row} data={data} out={out} fill={fill} />}
    {kind === "variation_claim" && <VariationResultForm key={`r-${JSON.stringify(d.result ?? null)}`} row={row} data={data} out={out} projectId={projectId} fill={fill} />}
    <Addressed key={`a-${(row.addressees ?? []).map(x => x.role + x.email).join("|")}`} row={row} data={data} />
    <Responses row={row} data={data} onOpenDocument={onOpenDocument} fill={fill} />
    {history}
  </SheetBody>;
}

// LetterAnswer records the answer as a formal response; it makes the letter
// answered. On a letter the host sent, it is their reply, recorded as it
// came back.
function LetterAnswer({ row, data, out }: { row: DeliveryRecord; data: RegisterData; out: boolean }) {
  const d = row.details as ClaimDetails;
  const [text, setText] = useState("");
  const answered = row.status === "answered" || row.status === "closed";
  return <Band title={out ? "Their reply" : "Our answer"}>
    {d.answer && <blockquote className="register-quote">{d.answer}</blockquote>}
    <form className="register-answer-form" onSubmit={e => {
      e.preventDefault();
      void data.respond(row, { body: text, result: { outcome: "answered" } }, "Recorded the answer.").then(ok => { if (ok) setText(""); });
    }}>
      <textarea className="register-body" aria-label={out ? "Their reply" : "Our answer"} value={text} maxLength={8000} rows={3}
        placeholder={answered ? "A new answer replaces this one; the first stays in the thread" : ""} onChange={e => setText(e.target.value)} />
      <p><button className="btn btn-small" disabled={data.busy || !text.trim()}>{answered ? "Record a new answer" : "Record as answered"}</button></p>
    </form>
  </Band>;
}

// ResultForm records an EOT claim's result as a formal response. It asks
// for the outcome before it sends, so nobody decides a claim by accident;
// fewer days than claimed, or a rejection, needs reasons (Go checks both).
function ResultForm({ row, data, out, fill }: { row: DeliveryRecord; data: RegisterData; out: boolean; fill?: SheetFill }) {
  const d = row.details as ClaimDetails;
  const r = d.result;
  const WORDING = wordingOf(data, row.kind, EOT_WORDING);
  const [outcome, setOutcome] = useState<EOTResult["outcome"] | "">(r?.outcome ?? "");
  const [days, setDays] = useState(r?.days_granted != null ? String(r.days_granted) : "");
  const [reasons, setReasons] = useState(r?.reasons ?? "");
  const [editing, setEditing] = useState(!r);
  const proposed = useProposal(fill, out, p => {
    setOutcome(p.outcome as EOTResult["outcome"]); setDays(p.days_granted ?? ""); setReasons(p.reasons ?? ""); setEditing(true);
  });
  const needsDays = outcome === "granted" || outcome === "granted_in_part";
  const needsReasons = outcome === "rejected" || outcome === "granted_in_part";
  const n = days.trim() === "" ? null : Number(days);
  const why = !outcome ? "Choose the result."
    : needsDays && (n === null || !Number.isInteger(n) || n < 1) ? "Give the days granted."
      : outcome === "granted" && d.days_claimed != null && n !== null && n < d.days_claimed ? "Fewer days than claimed is granted in part."
        : outcome === "granted_in_part" && d.days_claimed != null && n !== null && n >= d.days_claimed ? "Granted in part is fewer days than claimed."
          : needsReasons && !reasons.trim() ? "Give the reasons." : "";

  if (r && !editing) {
    return <section className="report-section register-result">
      <div className="report-section-head section-band"><h3>{out ? "Their result" : "Result"}</h3></div>
      <p><span className="register-chip register-result-chip" data-outcome={r.outcome}>{resultWords(r, d.days_claimed)}</span>
        {r.assessed_on ? <span className="register-muted"> · {longDate(r.assessed_on)}</span> : null}</p>
      {r.reasons && <blockquote className="register-quote">{r.reasons}</blockquote>}
      <p><button type="button" className="cell-link" disabled={data.busy} onClick={() => setEditing(true)}>Change the result</button>
        <span className="register-muted"> A new result supersedes this one; both stay in the thread.</span></p>
    </section>;
  }
  return <form className="report-section register-result" data-drafted={proposed.source ? "" : undefined} onChange={proposed.clear} onSubmit={e => {
    e.preventDefault();
    if (why || !outcome) return;
    const result: Record<string, unknown> = { outcome, reasons: reasons.trim() };
    if (needsDays) result.days_granted = n;
    else if (outcome === "rejected") result.days_granted = 0;
    void data.respond(row, { body: reasons.trim(), result }, `Recorded the result: ${resultWords(result as unknown as EOTResult, d.days_claimed).toLowerCase()}.`);
  }}>
    <div className="report-section-head section-band"><h3>{out ? "Their result" : "Result"}</h3></div>
    {proposed.strip}
    {out && <p className="register-muted">Record what came back from them.</p>}
    <fieldset className="register-outcomes"><legend className="sr-only">Outcome</legend>
      {OUTCOMES.map(([id, label]) => <label key={id} className="register-toggle"><input type="radio" name={`outcome-${row.id}`} value={id} checked={outcome === id}
        onChange={() => { setOutcome(id); if (!reasons.trim() || Object.values(WORDING).includes(reasons)) setReasons(WORDING[id]); }} /> {label}</label>)}
    </fieldset>
    {needsDays && <label className="register-field">Days granted{d.days_claimed != null ? ` (of ${d.days_claimed} claimed)` : ""}
      <input type="number" min={1} max={3650} className="input register-days-input" value={days} onChange={e => setDays(e.target.value)} aria-label="Days granted" /></label>}
    {outcome && <label className="register-field">{needsReasons ? "Reasons" : "Words"}
      <textarea aria-label={needsReasons ? "Reasons" : "Words"} value={reasons} maxLength={8000} rows={3} onChange={e => setReasons(e.target.value)} /></label>}
    <p><button className="btn btn-primary btn-small" disabled={data.busy || !!why} title={why || undefined}>Record result</button>
      {r && <> <button type="button" className="cell-link" onClick={() => setEditing(false)}>Cancel</button></>}
      {why && outcome ? <span className="register-muted"> {why}</span> : null}</p>
  </form>;
}

type VariationOutcome = "approved" | "rejected" | "more_information";
const V_OUTCOMES: [VariationOutcome, string][] = [["approved", "Approved at an amount"], ["rejected", "Rejected"], ["more_information", "More information needed"]];
const V_DEFAULT_WORDING: Record<VariationOutcome, string> = {
  approved: "The variation is approved at the amount stated.",
  rejected: "The variation claim is rejected, for these reasons:",
  more_information: "Before the claim can be assessed, please provide:",
};

// VariationResultForm records a variation claim's result as a formal
// response. The amount is typed in dollars and Go turns it into cents and
// applies the project's approval limit: above it the result waits for the
// principal. The Cost Plan moves only through its own variation.
function VariationResultForm({ row, data, out, projectId, fill }: { row: DeliveryRecord; data: RegisterData; out: boolean; projectId: string; fill?: SheetFill }) {
  const d = row.details as VariationClaimDetails;
  const r = d.result;
  const [outcome, setOutcome] = useState<VariationOutcome | "">((r?.outcome as VariationOutcome) ?? "");
  const [amount, setAmount] = useState(centsText(r?.approved_cents));
  const [reasons, setReasons] = useState(r?.reasons ?? "");
  const [editing, setEditing] = useState(!r);
  const proposed = useProposal(fill, out, p => {
    setOutcome(p.outcome as VariationOutcome); setAmount(p.approved ?? ""); setReasons(p.reasons ?? ""); setEditing(true);
  });
  const V_WORDING = wordingOf(data, row.kind, V_DEFAULT_WORDING);
  const limit = data.view?.approval_limit_cents;
  const why = !outcome ? "Choose the result."
    : outcome === "approved" && !/^-?\$?[\d, ]+(\.\d{1,2})?$/.test(amount.trim()) ? "Give the amount approved, in dollars."
      : outcome === "rejected" && !reasons.trim() ? "Give the reasons." : "";

  const head = <div className="report-section-head section-band"><h3>{out ? "Their result" : "Result"}</h3></div>;
  if (r && !editing) {
    return <section className="report-section register-result">
      {head}
      <p><span className="register-chip register-result-chip" data-outcome={r.outcome}>
        {r.outcome === "approved" ? `Approved at ${centsWords(r.approved_cents)}${d.claimed_cents != null ? ` of ${centsWords(d.claimed_cents)} claimed` : ""}` : r.outcome === "rejected" ? "Rejected" : "More information asked for"}</span>
        {r.assessed_on ? <span className="register-muted"> · {longDate(r.assessed_on)}</span> : null}</p>
      {r.held && <div className="banner" role="status"><p>This is above the project's approval limit{limit != null ? ` of ${centsWords(limit)}` : ""}, so it waits for the principal's approval and does not stand yet.</p>
        <p><button type="button" className="btn btn-small" disabled={data.busy} onClick={() => void data.approve(row)}>Record the principal's approval</button></p></div>}
      {r.approved_by && <p className="register-muted">Principal's approval recorded by {r.approved_by}{r.approved_on ? `, ${longDate(r.approved_on)}` : ""}.</p>}
      {r.reasons && <blockquote className="register-quote">{r.reasons}</blockquote>}
      <CostPlanLink row={row} data={data} projectId={projectId} />
      <p><button type="button" className="cell-link" disabled={data.busy} onClick={() => setEditing(true)}>Change the result</button>
        <span className="register-muted"> A new result supersedes this one; both stay in the thread.</span></p>
    </section>;
  }
  return <form className="report-section register-result" data-drafted={proposed.source ? "" : undefined} onChange={proposed.clear} onSubmit={e => {
    e.preventDefault();
    if (why || !outcome) return;
    const label = outcome === "approved" ? "Recorded the result: approved." : outcome === "rejected" ? "Recorded the result: rejected." : "Asked for more information.";
    void data.respond(row, { body: reasons.trim(), result: { outcome, reasons: reasons.trim() }, ...(outcome === "approved" ? { approved: amount.trim() } : {}) }, label);
  }}>
    {head}
    {proposed.strip}
    {out && <p className="register-muted">Record what came back from them.</p>}
    <fieldset className="register-outcomes"><legend className="sr-only">Outcome</legend>
      {V_OUTCOMES.map(([id, label]) => <label key={id} className="register-toggle"><input type="radio" name={`outcome-${row.id}`} value={id} checked={outcome === id}
        onChange={() => { setOutcome(id); if (!reasons.trim() || Object.values(V_WORDING).includes(reasons)) setReasons(V_WORDING[id]); }} /> {label}</label>)}
    </fieldset>
    {outcome === "approved" && <label className="register-field">Amount approved{d.claimed_cents != null ? ` (of ${centsWords(d.claimed_cents)} claimed)` : ""}
      <input className="input register-money-input" inputMode="decimal" value={amount} maxLength={20} onChange={e => setAmount(e.target.value)} aria-label="Amount approved" />
      {limit != null && <span className="register-muted"> Above {centsWords(limit)} it waits for the principal.</span>}</label>}
    {outcome && <label className="register-field">{outcome === "approved" ? "Words" : "Reasons"}
      <textarea aria-label={outcome === "approved" ? "Words" : "Reasons"} value={reasons} maxLength={8000} rows={3} onChange={e => setReasons(e.target.value)} /></label>}
    <p><button className="btn btn-primary btn-small" disabled={data.busy || !!why} title={why || undefined}>Record result</button>
      {r && <> <button type="button" className="cell-link" onClick={() => setEditing(false)}>Cancel</button></>}
      {why && outcome ? <span className="register-muted"> {why}</span> : null}</p>
    {!r && <CostPlanLink row={row} data={data} projectId={projectId} />}
  </form>;
}

// useProposal takes a result chat proposed on a claim received into the
// form, orange with its source, until the PM changes any of it or records
// it. On an item the host raised there is never one: what the other party
// decided is the PM's to record (2026-12-06-drafting-with-the-model).
function useProposal(fill: SheetFill | undefined, out: boolean, take: (p: NonNullable<SheetFill["result"]>) => void) {
  const [source, setSource] = useState("");
  const taken = useRef(fill?.n);
  useEffect(() => {
    const p = fill?.result;
    if (!p || out || taken.current === fill?.n) return;
    taken.current = fill?.n;
    take(p);
    setSource(p.source || "Drafted by SiteWise");
    // take is the form's own setters: only a new fill counts.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fill, out]);
  const strip = source ? <p className="drafted-strip" role="status"><IconDraft />
    <span>SiteWise proposes this result{source !== "Drafted by SiteWise" ? <>, from <span className="drafted-from">{source}</span></> : null}. Nothing is recorded until you press Record result.</span>
    <button type="button" className="cell-link" onClick={() => setSource("")}>Dismiss</button></p> : null;
  return { source, strip, clear: () => setSource("") };
}

// CostPlanLink puts the claim on the Cost Plan as a variation on a
// package's live contract (the Cost Plan's own add), or says it is there.
function CostPlanLink({ row, data, projectId }: { row: DeliveryRecord; data: RegisterData; projectId: string }) {
  const d = row.details as VariationClaimDetails;
  const [packages, setPackages] = useState<{ id: string; title: string }[] | null>(null);
  const [pkg, setPkg] = useState(row.package_id ?? "");
  if (d.variation_id) return <p className="register-muted">On the Cost Plan's Variations tab. Its amounts and its decision are recorded there.</p>;
  if (row.status === "withdrawn") return null;
  if (packages === null) {
    return <p><button type="button" className="cell-link" disabled={data.busy} onClick={() => {
      void request<{ packages?: { id: string; title: string; retired_at?: string | null }[] } | { id: string; title: string; retired_at?: string | null }[]>("GET", `/projects/${projectId}/packages`)
        .then(v => setPackages((Array.isArray(v) ? v : v.packages ?? []).filter(p => !p.retired_at).map(p => ({ id: p.id, title: p.title }))))
        .catch(() => { setPackages([]); data.setError("The packages could not be read. Try again."); });
    }}>Add to the Cost Plan…</button><span className="register-muted"> It moves nothing there until you do.</span></p>;
  }
  return <p className="register-pair">
    <select className="input" value={pkg} disabled={data.busy} aria-label="Contract package" onChange={e => setPkg(e.target.value)}>
      <option value="">{packages.length ? "Choose the contract's package…" : "No packages on this project"}</option>
      {packages.map(p => <option key={p.id} value={p.id}>{p.title}</option>)}
    </select>
    <button type="button" className="btn btn-small" disabled={data.busy || !pkg} onClick={() => void data.toCostPlan(row, pkg)}>Add as a variation</button>
    <button type="button" className="cell-link" onClick={() => setPackages(null)}>Cancel</button>
  </p>;
}
