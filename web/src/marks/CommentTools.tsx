// The pen set: a slim strip at the page area's left edge in comment mode.
// Seven tools (the six that mark, and Snip, which copies a region and saves
// nothing), the two colours and Undo; nothing else.

import type { ReactNode } from "react";
import { IconBox, IconCloud, IconComment, IconFreehand, IconLine, IconSelect, IconSnip, IconUndo } from "../icons";
import type { Colour } from "./geometry";
import type { Tool } from "./MarkLayer";

export const TOOLS: { tool: Tool; name: string; key: string; icon: ReactNode }[] = [
  { tool: "select", name: "Select", key: "V", icon: <IconSelect /> },
  { tool: "comment", name: "Comment", key: "C", icon: <IconComment /> },
  { tool: "box", name: "Box", key: "B", icon: <IconBox /> },
  { tool: "cloud", name: "Cloud", key: "K", icon: <IconCloud /> },
  { tool: "line", name: "Line", key: "L", icon: <IconLine /> },
  { tool: "pen", name: "Pen", key: "P", icon: <IconFreehand /> },
  { tool: "snip", name: "Snip", key: "S", icon: <IconSnip /> },
];

/** The tool a one-key shortcut picks, if any. */
export const toolForKey = (key: string): Tool | undefined => TOOLS.find(t => t.key === key.toUpperCase())?.tool;

interface Props {
  tool: Tool;
  onTool: (tool: Tool) => void;
  colour: Colour;
  onColour: (colour: Colour) => void;
  canUndo: boolean;
  onUndo: () => void;
}

export function CommentTools({ tool, onTool, colour, onColour, canUndo, onUndo }: Props) {
  return <div className="comment-tools" role="toolbar" aria-label="Comment tools" aria-orientation="vertical">
    {TOOLS.map(t => <button key={t.tool} type="button" className="comment-tool" aria-label={t.name} title={`${t.name} (${t.key})`} aria-pressed={tool === t.tool} onClick={() => onTool(t.tool)}>{t.icon}</button>)}
    <span className="comment-tools-rule" aria-hidden="true" />
    {(["red", "blue"] as Colour[]).map(c => <button key={c} type="button" className="comment-colour" data-colour={c} aria-label={c === "red" ? "Red" : "Blue"} title={c === "red" ? "Red" : "Blue"} aria-pressed={colour === c} onClick={() => onColour(c)}><span aria-hidden="true" /></button>)}
    <span className="comment-tools-rule" aria-hidden="true" />
    <button type="button" className="comment-tool" aria-label="Undo" title="Undo (Ctrl+Z)" disabled={!canUndo} onClick={onUndo}><IconUndo /></button>
  </div>;
}
