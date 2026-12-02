import { useState } from "react";
import type { HeardWord } from "./useVoice";

// The voice controls of the chat strip (plan 2026-12-02, Slice 3): the mic,
// the heard words inking in over the input, the voice-replies switch and the
// one quiet line on first use. The logic is in useVoice.ts and voice.ts.

const REPLIES_KEY = "sitewise.chat.voiceReplies";
const NOTED_KEY = "sitewise.chat.voiceNoted";

/** Voice replies on or off, remembered in this browser. On unless switched off. */
export function useVoiceReplies(): [boolean, (on: boolean) => void] {
  const [on, setOn] = useState(() => {
    try { return localStorage.getItem(REPLIES_KEY) !== "off"; } catch { return true; }
  });
  return [on, (next: boolean) => {
    setOn(next);
    try { localStorage.setItem(REPLIES_KEY, next ? "on" : "off"); } catch { /* the setting lasts this visit */ }
  }];
}

/** True the first time this browser uses the mic; it is then marked as told. */
export function voiceFirstUse(): boolean {
  try {
    if (localStorage.getItem(NOTED_KEY)) return false;
    localStorage.setItem(NOTED_KEY, "1");
    return true;
  } catch {
    return false;
  }
}

/** One quiet line above the strip: who hears the audio (first use), or why the mic stopped. */
export function VoiceNote({ note }: { note: string }) {
  return (
    <p className="chat-voice-note" role={note ? "status" : undefined}>
      {note || "Your browser's own speech service hears what you say (in Chrome and Edge, the browser maker's). SiteWise receives only the words."}
    </p>
  );
}

/** Words as they are heard: each settles into ink once the browser is sure of it. */
export function HeardWords({ words }: { words: HeardWord[] }) {
  return (
    <span className="chat-heard" aria-hidden="true">
      <span className="chat-heard-run">
        {words.map((w, i) => <span key={i} className={w.final ? "chat-heard-word is-final" : "chat-heard-word"}>{w.text} </span>)}
      </span>
    </span>
  );
}

export function MicButton({ listening, disabled, onClick }: { listening: boolean; disabled: boolean; onClick: () => void }) {
  const label = listening ? "Stop listening" : "Talk to SiteWise";
  return (
    <button type="button" className="chat-mic" aria-pressed={listening} aria-label={label} title={listening ? "Stop listening (Esc)" : "Talk (or hold Space)"} disabled={disabled} onClick={onClick}>
      <svg viewBox="0 0 20 20" aria-hidden="true">
        <rect x="7" y="2.5" width="6" height="10" rx="3" />
        <path d="M4.5 9.5a5.5 5.5 0 0 0 11 0M10 15v2.5" />
      </svg>
    </button>
  );
}

/** Whether spoken turns are answered aloud. Typed turns never are. */
export function RepliesSwitch({ on, onChange }: { on: boolean; onChange: (on: boolean) => void }) {
  return (
    <button type="button" className="chat-replies" aria-pressed={on} title={on ? "Voice replies on: spoken messages are answered aloud" : "Voice replies off"}
      aria-label="Voice replies" onClick={() => onChange(!on)}>
      <svg viewBox="0 0 20 20" aria-hidden="true">
        <path d="M3.5 8v4h3l4 3.5v-11L6.5 8z" />
        {on ? <path d="M13.5 7.5a3.5 3.5 0 0 1 0 5M15.5 5.5a6.5 6.5 0 0 1 0 9" /> : <path d="M13.5 8l4 4M17.5 8l-4 4" />}
      </svg>
    </button>
  );
}
