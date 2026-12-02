import { useCallback, useEffect, useRef, useState } from "react";
import { heardAction, REOPEN_MS, tidyHeard } from "./voice";

// The browser's hearing and speaking for the chat strip (plan 2026-12-02,
// Slice 3). Recognition is the browser's own (SpeechRecognition, prefixed
// webkit in Chrome, Edge and Safari); speech is speechSynthesis. No audio
// goes to SiteWise: only the words the browser gives back are sent, as an
// ordinary chat message. Nothing is heard while something is being said,
// so the app can never take its own "say send it" as the PM's.

/** The parts of the Web Speech API used here; not every TypeScript lib has them. */
interface Alternative { transcript: string; confidence: number }
interface Result { isFinal: boolean; length: number; [i: number]: Alternative }
interface ResultEvent { resultIndex: number; results: { length: number; [i: number]: Result } }
interface Recognition {
  lang: string; continuous: boolean; interimResults: boolean; maxAlternatives: number;
  onresult: ((e: ResultEvent) => void) | null;
  onerror: ((e: { error: string }) => void) | null;
  onend: (() => void) | null;
  onsoundstart: (() => void) | null;
  onsoundend: (() => void) | null;
  start(): void; stop(): void; abort(): void;
}
type RecognitionCtor = new () => Recognition;

function recogniser(): RecognitionCtor | null {
  if (typeof window === "undefined") return null;
  const w = window as unknown as { SpeechRecognition?: RecognitionCtor; webkitSpeechRecognition?: RecognitionCtor };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
}

const synth = () => (typeof window !== "undefined" && "speechSynthesis" in window ? window.speechSynthesis : null);

/** An Australian voice when the browser has one; otherwise the browser's own for en-AU. */
function australianVoice(): SpeechSynthesisVoice | null {
  const voices = synth()?.getVoices() ?? [];
  return voices.find(v => v.lang === "en-AU" && v.localService) ?? voices.find(v => v.lang.replace("_", "-") === "en-AU") ?? null;
}

/** How listening started: a tap (sends after a pause), Space held (sends on release), or the reopened mic after a read-back. */
export type ListenMode = "tap" | "hold" | "reopen";
/** What the hearing comes to: sent, held in the input for the PM (a press heard unsure), or kept unsent (the PM stopped it). */
export type HeardHow = "send" | "hold" | "keep";
export interface HeardWord { text: string; final: boolean }

const NOTES: Record<string, string> = {
  "not-allowed": "The microphone is blocked for this site. Allow it from the address bar to talk to SiteWise.",
  "service-not-allowed": "This browser's speech service is switched off. Type instead.",
  "audio-capture": "No microphone was found. Type instead.",
  network: "The browser's speech service can't be reached. Type instead.",
  "language-not-supported": "This browser can't hear Australian English. Type instead.",
};

export function useVoice({ onWords, onDone }: {
  /** The words as heard so far, tidied, for the input. */
  onWords: (text: string) => void;
  /** The hearing is over. */
  onDone: (text: string, how: HeardHow) => void;
}) {
  const [supported] = useState(() => recogniser() !== null);
  const [canSpeak] = useState(() => synth() !== null);
  const [listening, setListening] = useState<ListenMode | null>(null);
  const [sound, setSound] = useState(false);
  const [words, setWords] = useState<HeardWord[]>([]);
  const [speaking, setSpeaking] = useState(false);
  const [note, setNote] = useState("");
  const rec = useRef<Recognition | null>(null);
  const ending = useRef<"keep" | "send" | null>(null);
  const failed = useRef(false);
  const heard = useRef({ final: "", interim: "", confidence: undefined as number | undefined });
  const speakingNow = useRef(false);
  const spoken = useRef(0); // bumps on every speak and hush, so a cancelled read-back never calls on
  const reopenTimer = useRef<number | undefined>(undefined);
  const handlers = useRef({ onWords, onDone });
  handlers.current = { onWords, onDone };

  const clearReopen = () => { window.clearTimeout(reopenTimer.current); reopenTimer.current = undefined; };

  /** Stops what is being said, at once. */
  const hush = useCallback(() => {
    spoken.current++;
    if (speakingNow.current) synth()?.cancel();
    speakingNow.current = false;
    setSpeaking(false);
  }, []);

  /** Stops listening. keep: the words stay in the input unsent; send: they are sent (Space released). */
  const stop = useCallback((how: "keep" | "send") => {
    clearReopen();
    if (!rec.current) return;
    ending.current = how;
    rec.current.stop();
  }, []);

  const start = useCallback((mode: ListenMode) => {
    const Ctor = recogniser();
    if (!Ctor || rec.current || speakingNow.current) return;
    setNote("");
    failed.current = false;
    ending.current = null;
    heard.current = { final: "", interim: "", confidence: undefined };
    const r = new Ctor();
    r.lang = "en-AU";
    r.continuous = mode === "hold";
    r.interimResults = true;
    r.maxAlternatives = 1;
    r.onresult = e => {
      // Never take what was heard while SiteWise was speaking.
      if (speakingNow.current) return;
      let final = "", interim = "";
      let confidence: number | undefined;
      const ws: HeardWord[] = [];
      for (let i = 0; i < e.results.length; i++) {
        const res = e.results[i], alt = res[0];
        if (!alt) continue;
        if (res.isFinal) {
          final += alt.transcript;
          confidence = confidence === undefined ? alt.confidence : Math.min(confidence, alt.confidence);
        } else interim += alt.transcript;
        for (const w of tidyHeard(alt.transcript).trim().split(/\s+/).filter(Boolean)) ws.push({ text: w, final: res.isFinal });
      }
      heard.current = { final, interim, confidence };
      if (ws.length) clearReopen();
      setWords(ws);
      handlers.current.onWords(tidyHeard(`${final}${interim}`.trim()));
    };
    r.onsoundstart = () => setSound(true);
    r.onsoundend = () => setSound(false);
    r.onerror = e => {
      if (e.error === "aborted") return;
      failed.current = true;
      if (e.error === "no-speech") { if (mode !== "reopen") setNote("Didn't hear anything. Tap the mic and try again."); return; }
      setNote(NOTES[e.error] ?? "The browser stopped listening. Tap the mic to try again, or type.");
    };
    r.onend = () => {
      clearReopen();
      rec.current = null;
      setListening(null);
      setSound(false);
      setWords([]);
      const { final, interim, confidence } = heard.current;
      const text = tidyHeard(`${final}${interim}`.trim());
      const how = ending.current;
      ending.current = null;
      if (how === "keep") { handlers.current.onDone(text, "keep"); return; }
      if (!text) {
        if (!failed.current && mode !== "reopen") setNote("Didn't catch that. Tap the mic and try again.");
        if (mode !== "reopen") handlers.current.onDone("", "keep");
        return;
      }
      // Words that never settled (Space released mid-word) are sent as a typed
      // message would be; a bare press heard unsure waits for the PM.
      const action = heardAction(text, final ? confidence : undefined);
      handlers.current.onDone(text, action === "hold" ? "hold" : "send");
    };
    rec.current = r;
    try {
      r.start();
    } catch {
      rec.current = null;
      setNote("The browser couldn't start listening. Try again, or type.");
      return;
    }
    setListening(mode);
    setWords([]);
    if (mode === "reopen") {
      // The reopened mic waits a few seconds for the PM to start, then closes quietly.
      reopenTimer.current = window.setTimeout(() => {
        if (!heard.current.final && !heard.current.interim && rec.current) { ending.current = "keep"; rec.current.abort(); }
      }, REOPEN_MS);
    }
  }, []);

  /** Says text aloud, then calls after when it was heard to the end (not hushed). */
  const speak = useCallback((text: string, after?: () => void) => {
    const s = synth();
    if (!s || !text.trim()) { after?.(); return; }
    // Never listen while speaking.
    if (rec.current) { ending.current = "keep"; rec.current.abort(); }
    s.cancel();
    const mine = ++spoken.current;
    const u = new SpeechSynthesisUtterance(text);
    u.lang = "en-AU";
    const voice = australianVoice();
    if (voice) u.voice = voice;
    u.rate = 1.05;
    const done = (finished: boolean) => {
      if (mine !== spoken.current) return;
      speakingNow.current = false;
      setSpeaking(false);
      // A short gap, so the tail of the voice is not heard as the PM's.
      if (finished && after) window.setTimeout(() => { if (mine === spoken.current) after(); }, 300);
    };
    u.onend = () => done(true);
    u.onerror = () => done(false);
    speakingNow.current = true;
    setSpeaking(true);
    s.speak(u);
  }, []);

  useEffect(() => () => {
    clearReopen();
    rec.current?.abort();
    rec.current = null;
    if (speakingNow.current) synth()?.cancel();
  }, []);

  return { supported, canSpeak, listening, sound, words, speaking, note, setNote, start, stop, speak, hush };
}
