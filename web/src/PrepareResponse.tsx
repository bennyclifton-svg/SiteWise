// "Prepare a response" (docs/plans/2026-12-08-work-runs.md, section 8): on
// a message received and on a register item received. The click only
// queues a work run; SiteWise reads the project in the background,
// registers what was asked, drafts the answers in orange and leaves one
// card to press in the run's own chat thread. Nothing is sent from here,
// and no screen handler reaches the model. With the model off it shows,
// greyed, with the way to switch it on, as the Describe bar does.

import { useState } from "react";
import { ApiError } from "./api";
import { useChatState } from "./chatBrief";
import { IconDraft } from "./icons";
import { latestRun, openRunThread, refusalWords, runLive, runsApi, useRuns, type RunSubject, type WorkRun } from "./runsApi";
import "./draft.css";

/** What a finished run left, in a few words for the link beside the button. */
function left(run: WorkRun): string {
  const n = run.waiting ?? 0;
  if (n > 0) return n === 1 ? "See what SiteWise prepared: 1 card waits for you" : `See what SiteWise prepared: ${n} cards wait for you`;
  return "See what SiteWise prepared";
}

export function PrepareResponse({ projectId, subject }: { projectId: string; subject: RunSubject }) {
  const model = useChatState();
  const { runs } = useRuns(projectId);
  const [asking, setAsking] = useState(false);
  const [note, setNote] = useState("");
  const run = latestRun(runs, "respond", subject);
  const live = !!run && runLive(run);

  if (model === "off") {
    return <div className="prepare-response" data-state="off" role="group" aria-label="Prepare a response">
      <button type="button" className="btn btn-small" disabled><IconDraft /> Prepare a response</button>
      <span className="describe-off">Needs the model, which is off for your organisation.</span>
      <a className="describe-link" href="/account" onClick={e => {
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
        e.preventDefault();
        window.dispatchEvent(new CustomEvent("sitewise:navigate", { detail: "/account" }));
      }}>Switch it on in Account</a>
    </div>;
  }

  const ask = async () => {
    if (asking || live) return;
    setAsking(true); setNote("");
    try {
      const out = await runsApi.respond(projectId, subject);
      if (!out.started && out.note) setNote(out.note);
    } catch (e) {
      // The server's own words when it gave any (the model is off, work
      // runs are not set up, the message is held).
      setNote(refusalWords(e) || (e instanceof ApiError && e.status === 404 ? "This is no longer in the project." : "Could not start. Try again."));
    } finally { setAsking(false); }
  };
  // What the last run came to, once it has ended: a link to its thread when
  // it is this member's, else its own note.
  const ended = run && !live ? run : undefined;
  return <div className="prepare-response" data-state={live ? "working" : "ready"} role="group" aria-label="Prepare a response" aria-busy={live || asking}>
    <button type="button" className="btn btn-small" disabled={asking || live} onClick={() => void ask()}
      title="SiteWise reads this and the project, registers what it asks, and drafts the answers for you to check. Nothing is sent.">
      <IconDraft /> {live ? "Preparing…" : ended ? "Prepare again" : "Prepare a response"}
    </button>
    {live && <span className="describe-status" role="status">SiteWise is reading the project. You can keep working.</span>}
    {ended?.status === "done" && ended.mine && ended.conversation_id
      && <button type="button" className="cell-link" onClick={() => openRunThread(ended.conversation_id!)}>{left(ended)}</button>}
    {ended && !(ended.status === "done" && ended.mine) && ended.note && !note && <span className="describe-off" role="status">{ended.note}</span>}
    {note && <span className="describe-off" role="alert">{note}</span>}
  </div>;
}
