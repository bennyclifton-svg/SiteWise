// The chat strip on the Projects page (plan 2026-12-02, Slice 4). Go answers
// it with no model (POST /chat): "brief me" across every project, "open
// Petersham", and an instruction that names its project first, which opens
// that project and is sent to its own chat as if typed there. It keeps only
// the last answer; nothing here is stored.

import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import { ApiError, request } from "./api";
import { handOffTo } from "./chatBrief";
import { mayReopen, readBack } from "./voice";
import { useVoice, type HeardHow } from "./useVoice";
import { HeardWords, MicButton, RepliesSwitch, VoiceNote, useVoiceReplies, voiceFirstUse } from "./ChatVoice";
import "./chat.css";

interface HomeLine { text: string; project?: string }
interface HomeReply { answer: { text: string; lines?: HomeLine[]; say?: string; question?: boolean }; open?: string; hand_off?: string }
interface Shown { text: string; reply?: HomeReply; error?: string }

export default function ProjectsChat({ onOpen, onSignedOut }: { onOpen: (id: string) => void; onSignedOut: () => void }) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [shown, setShown] = useState<Shown | null>(null);
  const [replies, setReplies] = useVoiceReplies();
  const [firstUse, setFirstUse] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const dictated = useRef(false);
  const reopened = useRef(0);
  const holding = useRef(false);
  const voice = useVoice({
    onWords: words => { dictated.current = true; setText(words); },
    onDone: (words, how: HeardHow) => {
      holding.current = false;
      if (words) reopened.current = 0;
      if (how === "send") { void submit(words, true); return; }
      if (!words) return;
      dictated.current = true;
      setText(words);
      if (how === "hold") voice.setNote(`Heard “${words}”. Press Send if that's right.`);
      input.current?.focus();
    },
  });
  const listen = (mode: "tap" | "hold" = "tap") => {
    voice.hush();
    reopened.current = 0;
    if (voiceFirstUse()) setFirstUse(true);
    voice.start(mode);
  };

  async function submit(said: string, spoken: boolean) {
    const typed = said.trim();
    if (!typed || busy) return;
    dictated.current = false;
    voice.setNote("");
    setFirstUse(false);
    setText("");
    setBusy(true);
    setShown({ text: typed });
    let reply: HomeReply;
    try {
      reply = await request<HomeReply>("POST", "/chat", { text: typed, ...(spoken ? { spoken: true } : {}) });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) { onSignedOut(); return; }
      setShown({ text: typed, error: "Chat can't be reached right now." });
      return;
    } finally {
      setBusy(false);
    }
    setShown({ text: typed, reply });
    if (reply.open) {
      // The rest of the PM's words go to the project's own chat, as typed there.
      if (reply.hand_off) handOffTo(reply.open, reply.hand_off, spoken);
      onOpen(reply.open);
      return;
    }
    if (spoken && replies && voice.canSpeak) {
      const { text: words, asks } = readBack({ answer: reply.answer, cards: [] });
      if (!words) return;
      const reopen = voice.supported && mayReopen(asks, reopened.current);
      voice.speak(words, reopen ? () => { reopened.current++; voice.start("reopen"); } : undefined);
    }
  }

  // Esc stops hearing and speaking at once, leaving the words.
  const { listening, speaking, hush, stop } = voice;
  useEffect(() => {
    if (!listening && !speaking) return;
    const esc = (e: globalThis.KeyboardEvent) => { if (e.key === "Escape") { e.preventDefault(); hush(); stop("keep"); } };
    window.addEventListener("keydown", esc, true);
    return () => window.removeEventListener("keydown", esc, true);
  }, [listening, speaking, hush, stop]);

  // Space held in an empty strip is push-to-talk, sent on release.
  function onKey(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key !== " " || !voice.supported) return;
    if (holding.current) { e.preventDefault(); return; }
    if (e.repeat || text !== "" || busy || voice.listening) return;
    e.preventDefault();
    holding.current = true;
    listen("hold");
  }
  function onKeyUp(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === " " && holding.current) { e.preventDefault(); voice.stop("send"); }
  }

  function send(e: FormEvent) {
    e.preventDefault();
    void submit(text, dictated.current);
  }

  const answer = shown?.reply?.answer;
  return (
    <section className="chat projects-chat" aria-label="Chat">
      {shown && (
        <div className="chat-log" role="log" aria-live="polite">
          <article className="chat-turn">
            <p className="chat-typed">{shown.text}</p>
            {busy && <p className="chat-doing">Looking across your projects…</p>}
            {answer?.lines?.length ? <>
              {answer.question && <p className="chat-answer">{answer.text.split("\n")[0]}</p>}
              <ul className="chat-brief">
                {answer.lines.map((l, i) => <li key={i}>{l.project ? <button type="button" className="chat-quote" onClick={() => onOpen(l.project!)}>{l.text}</button> : l.text}</li>)}
              </ul>
            </> : answer?.text && <p className="chat-answer">{answer.text}</p>}
            {shown.error && <p className="chat-note" role="alert">{shown.error}</p>}
          </article>
        </div>
      )}
      {(firstUse || voice.note) && <VoiceNote note={voice.note} />}
      <form className="chat-strip" onSubmit={send} data-hearing={voice.listening ? "" : undefined} data-sound={voice.sound ? "" : undefined}>
        <label className="sr-only" htmlFor="projects-chat-input">Ask what needs you, or open a project by name</label>
        <div className="chat-field">
          <input id="projects-chat-input" ref={input} value={text} autoComplete="off" maxLength={4000}
            className={voice.listening && voice.words.length ? "chat-input-hearing" : undefined}
            onChange={e => { voice.hush(); if (voice.listening) voice.stop("keep"); if (!e.target.value) dictated.current = false; setText(e.target.value); }}
            onKeyDown={onKey} onKeyUp={onKeyUp}
            placeholder={voice.listening ? "Listening…" : "Say brief me, or open a project by name"} />
          {voice.listening && <HeardWords words={voice.words} />}
          {voice.supported && <span className="chat-ground" aria-hidden="true" />}
        </div>
        {voice.supported && voice.canSpeak && <RepliesSwitch on={replies} onChange={on => { if (!on) voice.hush(); setReplies(on); }} />}
        <button type="submit" className="btn btn-small chat-send" disabled={busy || !text.trim()}>{busy ? "Working…" : "Send"}</button>
        {voice.supported && (
          <MicButton listening={!!voice.listening} disabled={busy && !voice.listening}
            onClick={() => { if (voice.listening) voice.stop("keep"); else listen(); }} />
        )}
      </form>
    </section>
  );
}
