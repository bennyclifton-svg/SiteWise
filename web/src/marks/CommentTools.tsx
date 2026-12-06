// The pen set: a slim strip at the page area's left edge in comment mode.
// Seven tools (the six that mark, and Snip, which copies a region and saves
// nothing), the two colours and Undo. While a comment is being made, typed
// or is chosen, one more button opens its text size and width beside the
// strip: three of each, no handles.

import { useEffect, useRef, useState, type ReactNode } from "react";
import { IconBox, IconCloud, IconComment, IconLine, IconPolygon, IconSelect, IconSnip, IconTextSize, IconUndo } from "../icons";
import type { Colour, TextStep, WrapStep } from "./geometry";
import type { Tool } from "./MarkLayer";

export const TOOLS: { tool: Tool; name: string; key: string; icon: ReactNode }[] = [
  { tool: "select", name: "Select", key: "V", icon: <IconSelect /> },
  { tool: "comment", name: "Comment", key: "C", icon: <IconComment /> },
  { tool: "box", name: "Box", key: "B", icon: <IconBox /> },
  { tool: "cloud", name: "Cloud", key: "K", icon: <IconCloud /> },
  { tool: "line", name: "Line", key: "L", icon: <IconLine /> },
  { tool: "polygon", name: "Polygon", key: "P", icon: <IconPolygon /> },
  { tool: "snip", name: "Snip", key: "S", icon: <IconSnip /> },
];

const TEXT_STEPS: { step: TextStep; name: string }[] = [
  { step: "small", name: "Small text" },
  { step: "normal", name: "Normal text" },
  { step: "large", name: "Large text" },
];
const WRAP_STEPS: { step: WrapStep; name: string }[] = [
  { step: "narrow", name: "Narrow" },
  { step: "normal", name: "Normal width" },
  { step: "wide", name: "Wide" },
];

/** The tool a one-key shortcut picks, if any. */
export const toolForKey = (key: string): Tool | undefined => TOOLS.find(t => t.key === key.toUpperCase())?.tool;

/** A comment's text size and width as the strip shows them, and their setters. */
export interface CommentStyle {
  text: TextStep;
  wrap: WrapStep;
  onText: (step: TextStep) => void;
  onWrap: (step: WrapStep) => void;
}

interface Props {
  tool: Tool;
  onTool: (tool: Tool) => void;
  colour: Colour;
  onColour: (colour: Colour) => void;
  canUndo: boolean;
  onUndo: () => void;
  /** Offered while a comment is being made, typed or is chosen. */
  style?: CommentStyle;
}

export function CommentTools({ tool, onTool, colour, onColour, canUndo, onUndo, style }: Props) {
  return <div className="comment-tools" role="toolbar" aria-label="Comment tools" aria-orientation="vertical">
    {TOOLS.map(t => <button key={t.tool} type="button" className="comment-tool" aria-label={t.name} title={`${t.name} (${t.key})`} aria-pressed={tool === t.tool} onClick={() => onTool(t.tool)}>{t.icon}</button>)}
    <span className="comment-tools-rule" aria-hidden="true" />
    {(["red", "blue"] as Colour[]).map(c => <button key={c} type="button" className="comment-colour" data-colour={c} aria-label={c === "red" ? "Red" : "Blue"} title={c === "red" ? "Red" : "Blue"} aria-pressed={colour === c} onClick={() => onColour(c)}><span aria-hidden="true" /></button>)}
    <span className="comment-tools-rule" aria-hidden="true" />
    <button type="button" className="comment-tool" aria-label="Undo" title="Undo (Ctrl+Z)" disabled={!canUndo} onClick={onUndo}><IconUndo /></button>
    {/* Last, so the tools above never move when it shows. */}
    {style && <StyleButton style={style} />}
  </div>;
}

/** One button; its flyout beside the strip holds the two rows of steps. It
 * stays open while the PM picks a comment on the page, so a set of comments
 * can be made slender one after another; any other press, Escape or the
 * button again closes it. */
function StyleButton({ style }: { style: CommentStyle }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => {
      const t = e.target as Element | null;
      if (!t || root.current?.contains(t) || t.closest(".marks-layer")) return;
      setOpen(false);
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [open]);
  return <div className="comment-style" ref={root}>
    <span className="comment-tools-rule" aria-hidden="true" />
    <button ref={button} type="button" className="comment-tool" aria-label="Text size and width" title="Text size and width" aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}><IconTextSize /></button>
    {open && <div className="comment-style-panel" role="dialog" aria-label="Text size and width"
      onKeyDown={e => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); setOpen(false); button.current?.focus(); } }}>
      <div className="comment-style-row" role="group" aria-label="Text size">
        <span className="comment-style-label" aria-hidden="true">Text</span>
        {TEXT_STEPS.map(s => <button key={s.step} type="button" className="comment-step" data-text={s.step} aria-label={s.name} title={s.name} aria-pressed={style.text === s.step} onClick={() => style.onText(s.step)}><span aria-hidden="true">A</span></button>)}
      </div>
      <div className="comment-style-row" role="group" aria-label="Comment width">
        <span className="comment-style-label" aria-hidden="true">Width</span>
        {WRAP_STEPS.map(s => <button key={s.step} type="button" className="comment-step" data-wrap={s.step} aria-label={s.name} title={s.name} aria-pressed={style.wrap === s.step} onClick={() => style.onWrap(s.step)}><span aria-hidden="true" /></button>)}
      </div>
    </div>}
  </div>;
}
