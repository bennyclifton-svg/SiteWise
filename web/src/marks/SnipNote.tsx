// The one quiet note a snip leaves at its region for a few seconds: that it
// was copied (or could not be), and Add to report. It stays while the
// pointer or the focus is on it, and while the image is being added.

import { useEffect, useRef, useState } from "react";
import type { PageSize, Rect } from "./geometry";

export interface Snip {
  id: number;
  page: number;
  /** The region dragged, in page points. */
  region: Rect;
  size: PageSize;
  /** copying until the browser answers; failed when it refused. */
  copied: "copying" | "copied" | "failed";
  /** The image, being made; null when the page could not be snipped. */
  png: Promise<Blob> | null;
}

const SHOWN_MS = 6000;
const AFTER_ADD_MS = 3000;

export function SnipNote({ snip, onAdd, onDone }: { snip: Snip; onAdd: () => Promise<void>; onDone: () => void }) {
  const [added, setAdded] = useState<"no" | "adding" | "added">("no");
  const [error, setError] = useState("");
  const [held, setHeld] = useState(false);
  const done = useRef(onDone);
  done.current = onDone;
  useEffect(() => {
    if (held || added === "adding") return;
    const t = setTimeout(() => done.current(), added === "added" ? AFTER_ADD_MS : SHOWN_MS);
    return () => clearTimeout(t);
  }, [held, added]);

  const add = () => {
    setAdded("adding");
    setError("");
    onAdd().then(() => setAdded("added"), e => { setAdded("no"); setError(e instanceof Error && e.message ? e.message : "The image could not be added."); });
  };

  // At the region's foot, on its left; at the right of the page it keeps to
  // the region's right edge, near the page's foot it sits above.
  const [x, y, w, h] = snip.region;
  const { page_w, page_h } = snip.size;
  const right = x > page_w * 0.6;
  const above = y + h > page_h * 0.9;
  const style = {
    ...(right ? { right: `${(100 * (page_w - x - w)) / page_w}%` } : { left: `${(100 * x) / page_w}%` }),
    top: `${(100 * (above ? y : y + h)) / page_h}%`,
  };
  const words = !snip.png ? "Could not snip this page."
    : added === "added" ? "Added to the report, under 06 Design management."
    : error ? error
    : snip.copied === "failed" ? "Could not copy; use Add to report"
    : snip.copied === "copied" ? "Copied"
    : "Copying…";
  return <div className="snip-note" role="status" data-above={above || undefined} style={style}
    onPointerDown={e => e.stopPropagation()}
    onPointerEnter={() => setHeld(true)} onPointerLeave={() => setHeld(false)}
    onFocus={() => setHeld(true)} onBlur={() => setHeld(false)}>
    <span>{words}</span>
    {snip.png && added !== "added" && <button type="button" className="cell-link" disabled={added === "adding"} onClick={add}>{added === "adding" ? "Adding…" : "Add to report"}</button>}
  </div>;
}
