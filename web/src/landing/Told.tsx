// The landing page's opening picture: the project being told what to do.
// An instruction is typed into the chat strip, or said (the mic draws the
// app's pen ground line under the words as they are heard, and each word
// inks in as it settles); it lifts into the log, the steps SiteWise did are
// ticked, and anything that leaves the building waits on one card for the
// press. Then the next instruction. It drives itself on one clock that stops
// on hover, on focus, off screen and in a hidden tab; the dots step through.
// With reduced motion it is a still stack of three finished turns.
// The moving copy is hidden from screen readers; one sentence says what it shows.

import { useEffect, useMemo, useRef, useState } from "react";
import { GroundButton } from "../GroundButton";
import { PROJECT, SCENES, sameSnap, sceneIndex, snapAt, timeline, words, type Scene, type Snap } from "./toldScript";

// Still: an answer to council, an extension of time, and the brief.
const STILL_SCENES = ["council-noise", "eot", "brief"].map(sceneIndex);

function stillMotion() {
  return window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;
}

export function Told() {
  const still = useMemo(stillMotion, []);
  const lines = useMemo(() => SCENES.map(timeline), []);
  const [at, setAt] = useState(0);
  const [past, setPast] = useState<number | null>(null);
  // The first look opens as the first instruction is sent, so the panel is
  // never empty on arrival; typing is seen from the second one on.
  const [snap, setSnap] = useState<Snap>(() => snapAt(lines[0], lines[0].sent));
  const [held, setHeld] = useState({ hover: false, focus: false });
  const [shown, setShown] = useState(true);
  const root = useRef<HTMLDivElement>(null);
  const clock = useRef({ scene: 0, t: lines[0].sent });

  useEffect(() => {
    if (still || !root.current || !("IntersectionObserver" in window)) return;
    const seen = new IntersectionObserver(([e]) => setShown(e.isIntersecting), { threshold: 0.15 });
    seen.observe(root.current);
    return () => seen.disconnect();
  }, [still]);

  const running = !still && shown && !held.hover && !held.focus;
  useEffect(() => {
    if (!running) return;
    let frame = 0;
    let last = performance.now();
    const tick = (now: number) => {
      // A hidden tab gets no frames; a long gap is not played through.
      const k = clock.current;
      k.t += Math.min(now - last, 100);
      last = now;
      if (k.t >= lines[k.scene].end) {
        setPast(k.scene);
        k.scene = (k.scene + 1) % SCENES.length;
        k.t = 0;
        setAt(k.scene);
      }
      const next = snapAt(lines[k.scene], k.t);
      setSnap(s => (sameSnap(s, next) ? s : next));
      frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [running, lines]);

  // A dot shows its scene finished and waiting, and plays on from there.
  const choose = (i: number) => {
    clock.current = { scene: i, t: lines[i].ready };
    setPast(null);
    setAt(i);
    setSnap(snapAt(lines[i], lines[i].ready));
  };

  const ready = (i: number) => snapAt(lines[i], lines[i].ready);
  const scene = SCENES[at];

  return (
    <div
      className="told"
      ref={root}
      onMouseEnter={() => setHeld(h => ({ ...h, hover: true }))}
      onMouseLeave={() => setHeld(h => ({ ...h, hover: false }))}
      onFocus={() => setHeld(h => ({ ...h, focus: true }))}
      onBlur={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setHeld(h => ({ ...h, focus: false })); }}
    >
      <p className="sr-only">
        For example, you type “{SCENES[0].ask}” SiteWise shows you one card: start the tender with its RFP drafted,
        invite the three firms, set the closing date. You press Apply once. Anything that leaves the building, such
        as releasing a tender or sending a response, waits on a card for your press. You can also say it out loud.
        The examples follow one job, {PROJECT}, from its consultant tenders into construction.
      </p>
      <div className="told-pane" aria-hidden="true">
        <div className="told-head"><b>Chat</b><span>{PROJECT}</span>{!still && <span className="told-phase" key={scene.phase}>{scene.phase}</span>}</div>
        {still ? (
          <div className="told-log told-still">
            {STILL_SCENES.map(i => <Turn key={i} scene={SCENES[i]} snap={ready(i)} />)}
          </div>
        ) : (
          <>
            <div className="told-log">
              {SCENES.map((s, i) => <Turn key={i} scene={s} snap={ready(i)} reserve />)}
              {/* The last turn stays faintly, as the log keeps it, until the next is sent. */}
              {past !== null && !snap.sent && <Turn key={`past-${past}`} scene={SCENES[past]} snap={snapAt(lines[past], lines[past].end)} past />}
              <Turn key={at} scene={scene} snap={snap} out={snap.out} />
            </div>
            <Strip scene={scene} snap={snap} />
          </>
        )}
      </div>
      {!still && (
        <div className="told-dots">
          {SCENES.map((s, i) => (
            <button
              key={i}
              type="button"
              aria-label={`Example ${i + 1} of ${SCENES.length}, ${s.phase}: ${s.ask}`}
              aria-current={i === at || undefined}
              data-first={(i > 0 && SCENES[i - 1].phase !== s.phase) || undefined}
              onClick={() => choose(i)}
            ><i /></button>
          ))}
        </div>
      )}
    </div>
  );
}

/** One instruction and what was done with it. */
function Turn({ scene, snap, reserve, out, past }: { scene: Scene; snap: Snap; reserve?: boolean; out?: boolean; past?: boolean }) {
  const c = scene.card;
  return (
    <div className={reserve ? "told-turn told-reserve" : past ? "told-turn told-past" : "told-turn"} data-out={out || undefined}>
      {snap.sent && (
        <p className="told-bubble" data-said={scene.said || undefined}>
          {scene.said && <Mic />}
          <span>{scene.ask}</span>
        </p>
      )}
      {snap.steps > 0 && (
        <ul className="told-steps">
          {scene.steps.slice(0, snap.steps).map(st => (
            <li key={st.text} data-kind={st.kind ?? "tick"}>
              {(st.kind ?? "tick") === "tick" && <Tick />}
              {(st.kind === "point" || st.kind === "fact") && <span className="told-point" />}
              <span>{st.text}</span>
              {st.undo && <span className="told-undo">Undo</span>}
            </li>
          ))}
        </ul>
      )}
      {scene.answer && snap.answer && <p className="told-answer">{scene.answer}</p>}
      {scene.took && snap.answer && <p className="told-took"><Clock />{scene.took}</p>}
      {c && snap.card && (
        <div className="told-card" data-pressed={snap.pressed || undefined} data-done={snap.done || undefined}>
          <p className="told-card-head">{snap.done ? c.doneHead : c.head}</p>
          {c.lines.map(l => <p key={l} className="told-card-line">{l}</p>)}
          {c.plan && (
            <ol className="told-plan">
              {c.plan.map((l, i) => <li key={l}><span className="told-plan-no">{snap.done ? <Tick /> : i + 1}</span><span>{l}</span></li>)}
            </ol>
          )}
          {c.quote && <p className="told-quote">“{c.quote}”</p>}
          {c.then && <p className="told-card-line told-then">{c.then}</p>}
          <div className="told-actions">
            <span className="told-press" data-off={snap.done || undefined}>
              <GroundButton primary small tabIndex={-1}>{c.button}</GroundButton>
              {c.final && <span className="told-final">This cannot be undone.</span>}
            </span>
            <span className="told-sent" data-off={!snap.done || undefined}><Tick />{c.done}</span>
          </div>
        </div>
      )}
    </div>
  );
}

/** The chat strip: the instruction as it is typed or heard, then the spoken press. */
function Strip({ scene, snap }: { scene: Scene; snap: Snap }) {
  const confirming = !!scene.confirm && snap.confirm > 0 && !snap.done;
  const hearing = (scene.said && !snap.sent) || confirming;
  let body: React.ReactNode;
  let heard = 0;
  if (!snap.sent) {
    if (scene.said) {
      const ws = words(scene.ask);
      heard = snap.typed / ws.length;
      body = <Heard ws={ws} n={snap.typed} />;
    } else {
      body = (
        <span className="told-typing">{scene.ask.slice(0, snap.typed)}<span className="told-caret" /></span>
      );
    }
  } else if (confirming) {
    const ws = words(scene.confirm!);
    heard = snap.confirm / ws.length;
    body = <Heard ws={ws} n={snap.confirm} />;
  } else {
    body = <span className="told-placeholder">Tell it what to do</span>;
  }
  const typing = !scene.said && !snap.sent;
  return (
    <div className="told-strip" data-mode={hearing ? "hearing" : typing ? "typing" : "rest"}>
      {/* One line, as an input is: a long instruction scrolls off to the left. */}
      <div className="told-input">
        <span className="told-now">{body}</span>
        <span className="told-ground" style={{ clipPath: `inset(0 ${100 - Math.round(heard * 100)}% 0 0)` }} />
      </div>
      <span className="told-mic"><Mic /></span>
    </div>
  );
}

/** Words as they are heard: each one inks in as it settles. */
function Heard({ ws, n }: { ws: string[]; n: number }) {
  return (
    <span className="told-heard">
      {ws.slice(0, n).map((w, i) => <span key={i}>{i > 0 ? " " : ""}{w}</span>)}
    </span>
  );
}

function Tick() {
  return (
    <svg className="told-tick" viewBox="0 0 16 16" aria-hidden="true">
      <path d="m3.5 8.5 3 3 6-7" pathLength="1" />
    </svg>
  );
}

function Clock() {
  return (
    <svg className="told-clock" viewBox="0 0 16 16" aria-hidden="true">
      <circle cx="8" cy="9" r="5.2" />
      <path d="M8 6.2V9l1.8 1.2M6.5 1.8h3" />
    </svg>
  );
}

function Mic() {
  return (
    <svg className="told-mic-mark" viewBox="0 0 20 20" aria-hidden="true">
      <rect x="7" y="2.5" width="6" height="10" rx="3" />
      <path d="M4.5 9.5a5.5 5.5 0 0 0 11 0M10 15v2.5" />
    </svg>
  );
}
