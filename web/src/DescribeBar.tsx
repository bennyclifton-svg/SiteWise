// The Describe bar (owner, 6 December 2026; docs/decisions.md
// 2026-12-06-drafting-with-the-model): a line under the words the PM is
// writing, as a mail client's "Describe your message". The PM says what it
// should say; chat drafts it into the fields on screen, each figure marked
// to check with where it came from, and the PM edits and presses Send. The
// bar itself only asks chat, as if the PM typed it (askChat): no screen
// handler reaches the model. With the model off it shows, greyed, with the
// way to switch it on.

import { useEffect, useId, useRef, useState } from "react";
import { askChat, useChatState } from "./chatBrief";
import { IconDraft } from "./icons";
import "./draft.css";

export function DescribeBar({ prompt, placeholder = "Describe your message", label = "Describe what to draft", disabled = false, onDone }: {
  /** The words chat is sent, from the PM's description ("" when they gave none). */
  prompt: (description: string) => string;
  placeholder?: string;
  label?: string;
  /** The thing it drafts into cannot take a draft now (sent, saving). */
  disabled?: boolean;
  /** Called when chat's turn has ended. */
  onDone?: () => void;
}) {
  const state = useChatState();
  const [words, setWords] = useState("");
  const [drafting, setDrafting] = useState(false);
  const [done, setDone] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  // "Drafted" says what to do next, then steps aside.
  useEffect(() => {
    if (!done) return;
    const t = window.setTimeout(() => setDone(false), 9000);
    return () => window.clearTimeout(t);
  }, [done]);

  if (state === "off") {
    return <div className="describe-bar" data-state="off" role="group" aria-label={label}>
      <span className="describe-icon" aria-hidden="true"><IconDraft /></span>
      <span className="describe-off">Drafting needs the model, which is off for your organisation.</span>
      <a className="describe-link" href="/account" onClick={e => {
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
        e.preventDefault();
        window.dispatchEvent(new CustomEvent("sitewise:navigate", { detail: "/account" }));
      }}>Switch it on in Account</a>
    </div>;
  }

  const draft = () => {
    if (drafting || disabled) return;
    setDrafting(true); setDone(false);
    void askChat(prompt(words.trim()), { quiet: true }).finally(() => {
      setDrafting(false); setDone(true); setWords("");
      onDone?.();
    });
  };
  // A group, not a form: it sits inside Send's form and the reply's, and
  // Enter here must draft, never submit them.
  return <div className="describe-bar" data-state={drafting ? "drafting" : done ? "done" : "ready"} role="group" aria-label={label} aria-busy={drafting}>
    <span className="describe-icon" aria-hidden="true"><IconDraft /></span>
    <label className="sr-only" htmlFor={`${id}-words`}>{label}</label>
    {drafting
      ? <span className="describe-status" role="status">Drafting{words.trim() ? <> “<span className="describe-said">{words.trim()}</span>”</> : null}…</span>
      : <input id={`${id}-words`} ref={input} className="field-plain describe-input" value={words} maxLength={2000} autoComplete="off" disabled={disabled}
        placeholder={done ? "Drafted. Check what is marked in orange, then send." : placeholder}
        onChange={e => { setWords(e.target.value); setDone(false); }}
        onKeyDown={e => {
          if (e.key === "Enter") { e.preventDefault(); e.stopPropagation(); draft(); }
          if (e.key === "Escape" && words) { e.stopPropagation(); setWords(""); }
        }} />}
    <button type="button" className="describe-go" onClick={draft} disabled={drafting || disabled} title={words.trim() ? "Draft it (Enter)" : "Draft it from the project's records (Enter)"}>
      {drafting ? "Drafting…" : "Draft"}
    </button>
    {drafting && <span className="describe-line" aria-hidden="true" />}
  </div>;
}

/** Where a drafted value came from, as the screen shows it under the field. */
export function DraftedNote({ source, onConfirm }: { source?: string; onConfirm?: () => void }) {
  if (!source) return null;
  return <span className="drafted-note" title={`Drafted by SiteWise from: ${source}. Check it, then edit it or confirm it.`}>
    <span className="drafted-from">{source}</span>
    {onConfirm && <button type="button" className="drafted-ok" onClick={onConfirm} aria-label={`Confirm this drafted value (${source})`} title="It's right: confirm it">✓</button>}
  </span>;
}

/** The names of drafted fields as the sheet labels them. */
const DRAFT_WORDS: Record<string, string> = {
  title: "Subject", subject: "Subject", question: "Question", cause: "Cause", body: "Words", description: "Description", ref: "Their ref",
  raised_on: "Raised", received_on: "Date", delay_from: "Delay from", delay_to: "Delay to", days_claimed: "Days claimed", claimed: "Amount claimed",
  // A work run marks these on an item received (delivery.RunMarkFields).
  target_date: "Due", owner: "With",
};

/** "Delay from, Delay to and Days claimed". */
export function draftedWords(drafted: Record<string, string> | undefined | null): string {
  const names = Object.keys(drafted ?? {}).map(k => DRAFT_WORDS[k] ?? k);
  return names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

/** The card's line while anything on it is SiteWise's draft: how many, and Confirm all. */
export function DraftedStrip({ drafted, busy, onConfirmAll }: { drafted?: Record<string, string> | null; busy?: boolean; onConfirmAll: () => void }) {
  const n = Object.keys(drafted ?? {}).length;
  if (!n) return null;
  return <p className="drafted-strip" role="status">
    <IconDraft />
    <span>SiteWise drafted {n === 1 ? "one field" : `${n} fields`}, marked in orange: {draftedWords(drafted)}. Check each one, then edit it or confirm it.</span>
    <button type="button" className="cell-link" disabled={busy} onClick={onConfirmAll}>Confirm all</button>
  </p>;
}

/** Before a send while drafted values stand: one line, and confirm them in one click. */
export function DraftedSendCheck({ drafted, busy, act, onConfirm, onCancel }: {
  drafted?: Record<string, string> | null; busy?: boolean; act: string; onConfirm: () => void; onCancel: () => void;
}) {
  const n = Object.keys(drafted ?? {}).length;
  return <p className="drafted-check" role="alert">
    <span><span className="drafted-count">{n === 1 ? "1 drafted value" : `${n} drafted values`} still to check:</span> {draftedWords(drafted)}.</span>
    <button type="button" className="btn btn-small btn-primary" disabled={busy} onClick={onConfirm}>Confirm {n === 1 ? "it" : "them"} and {act}</button>
    <button type="button" className="cell-link" onClick={onCancel}>Check them first</button>
  </p>;
}
