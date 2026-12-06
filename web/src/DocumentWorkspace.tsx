import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { Pending } from "./Activity";
import type { Catalog, Doc } from "./api";
import { IconAsk, IconCheck, IconChevronLeft, IconChevronRight, IconClose, IconComment, IconDownload, IconEyeOff, IconOpen, IconPrint, IconRetry, IconTag } from "./icons";
import { BackButton, MoreMenu, type MenuItem } from "./PageActions";
import { PanelHead } from "./PanelHead";
import { FIELDS, FieldCell, HeadState, notFiledReason, stateOf, type RowModel } from "./DocumentRow";
import { OCRStatus } from "./OCRStatus";
import { VisualIdentityReview } from "./VisualIdentityReview";
import { dialogOf } from "./chatView";
import { askChat, useChatOn } from "./chatBrief";
import { readDocumentSends, shortDay, transmittalNumber, type DocumentSends } from "./mailApi";
import { CommentTools, toolForKey, type CommentStyle } from "./marks/CommentTools";
import { CommentsColumn, type Earlier } from "./marks/CommentsColumn";
import {
  TEXT_SCALES, WRAPS, commentBlock, keepOnPage, planSnip, restyleComment, roundPt, scaleOf, scaledSize, sharpenSnip, textStep, wrapLines, wrapOf, wrapStep,
  type Colour, type CommentShape, type Rect, type TextStep, type WrapStep,
} from "./marks/geometry";
import { MarkLayer, draftAt, type Draft, type Marking, type Tool } from "./marks/MarkLayer";
import { contentOf, hasWords, measureText, sentComments, type Mark } from "./marks/record";
import { addSnipToReport, composeSnip, copyImage, pageCanvas, pngOf, sharpSnip, type RegionDrawer } from "./marks/snip";
import { SnipNote, type Snip } from "./marks/SnipNote";
import { useMarks } from "./marks/useMarks";
import "./document-workspace.css";
import "./marks/marks.css";

interface Props {
  row: RowModel;
  catalog: Catalog | null;
  priorLabel: (id: string) => string | undefined;
  onCorrect: (id: string, field: string, value: string) => Promise<void>;
  onRetry: (id: string, missingOnly?: boolean) => Promise<boolean>;
  /** Splits a drawing set the automatic split stopped on. */
  onSplit: (id: string) => Promise<boolean>;
  onJump: (id: string) => void;
  onDismiss: (key: string) => void;
  onClose: () => void;
  /** The documents panel's previous and next document, in its order; absent at either end. */
  onPrevious?: () => void;
  onNext?: () => void;
  /** Opens a sent message in Correspondence › Messages. */
  onOpenMessage?: (id: string) => void;
  /** Counts the server's word that this document's marks changed. */
  marksTick?: number;
  /** The revision this document supersedes: its sent comments are listed
   * in the comments column, each with a tick to close it. */
  earlier?: { id: string; label: string };
  earlierTick?: number;
  /** Opens another document of the project in this viewer. */
  onOpenDocument?: (id: string) => void;
  /** Opened from somewhere other than the documents panel: its breadcrumb
   * back, and the documents the arrows step through there. */
  from?: DocumentOrigin;
}

/** Where a document was opened from, when it was not the documents panel:
 * a message's attachments, a register sheet's documents. Close goes back
 * there; the arrows step through its documents, not the whole panel. */
export interface DocumentOrigin {
  /** The breadcrumb's first word: "Messages", "Correspondence". */
  trail: string;
  /** What was open there: the conversation's subject, the row's number. */
  here: string;
  /** The documents opened there, in its order. */
  ids: string[];
  /** What each one is called, for the arrows: "attachment". */
  noun?: string;
  /** The element brought back into view on return. */
  returnTo?: string;
  /** The breadcrumb's first word, pressed: back past what was open, to its list. */
  onTrail: () => void;
}

// Filing sits beside the page once the pane can hold both: a readable page
// (about 520px) and the filing column. Narrower, it takes the page's place.
const BESIDE_MIN = 860;
const FILING_KEY = "sitewise.document.filing.v1";

function readFilingClosed(): boolean {
  try { return localStorage.getItem(FILING_KEY) === "closed"; } catch { return false; }
}

function storeFilingClosed(closed: boolean) {
  try { localStorage.setItem(FILING_KEY, closed ? "closed" : "open"); } catch { /* A private window can refuse storage; the choice still holds for this visit. */ }
}

// A new comment's text size and width, as the PM last picked them.
const STYLE_KEY = "sitewise.comment.style.v1";
type StyleChoice = { text: TextStep; wrap: WrapStep };

function readStyle(): StyleChoice {
  const fallback: StyleChoice = { text: "normal", wrap: "normal" };
  try {
    const saved = JSON.parse(localStorage.getItem(STYLE_KEY) ?? "null") as Partial<StyleChoice> | null;
    return {
      text: saved?.text && saved.text in TEXT_SCALES ? saved.text : fallback.text,
      wrap: saved?.wrap && saved.wrap in WRAPS ? saved.wrap : fallback.wrap,
    };
  } catch { return fallback; }
}

function storeStyle(style: StyleChoice) {
  try { localStorage.setItem(STYLE_KEY, JSON.stringify(style)); } catch { /* A private window can refuse storage; the choice still holds for this visit. */ }
}

// The page drawer (PDF.js) is its own chunk, fetched on the first PDF opened.
type PdfDrawer = typeof import("./PdfView").default;
let pdfView: Promise<PdfDrawer> | null = null;
function loadPdfView(): Promise<PdfDrawer> {
  pdfView ??= import("./PdfView").then(m => m.default);
  // A failed fetch is tried again by the next document, not remembered.
  pdfView.catch(() => { pdfView = null; });
  return pdfView;
}

// What the PM chose stays chosen for the visit: the tool, the colour and
// Hide comments. Comment mode carries to the next document when the arrows
// step there, so a set is reviewed without pressing Comment on each sheet.
const chosen = { tool: "comment" as Tool, colour: "red" as Colour, hidden: false, stepping: false, openMark: null as { doc: string; mark: string } | null };

/** A comment the next viewer opens at: a line of "From Rev A" opens the
 * earlier revision in comment mode with that comment chosen. Taken once. */
function takeOpenMark(doc: string | undefined): string | null {
  const at = chosen.openMark;
  if (!at || !doc || at.doc !== doc) return null;
  chosen.openMark = null;
  chosen.hidden = false;
  return at.mark;
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** A stored ISO date in words; anything else exactly as it was filed. */
function longDate(value: string): string {
  const m = value.match(/^(\d{4})-(\d{2})-(\d{2})/);
  const month = m ? MONTHS[Number(m[2]) - 1] : undefined;
  return m && month ? `${Number(m[3])} ${month} ${m[1]}` : value;
}

/** The filed revision as words ("Rev A"), or "" when none is filed. */
function revisionWords(doc: Doc): string {
  const revision = doc.fields.find(f => f.field === "revision")?.value || doc.revision || "";
  return revision && (/^rev/i.test(revision) ? revision : `Rev ${revision}`);
}

/** The identity beside the title: only what is filed, so a blank stays out.
 * The number leads the title itself. */
function identity(doc: Doc, catalog: Catalog | null, titled: boolean): string[] {
  const value = (field: string) => doc.fields.find(f => f.field === field)?.value ?? "";
  const revision = value("revision");
  const discipline = value("discipline");
  return [
    revision && (/^rev/i.test(revision) ? revision : `Rev ${revision}`),
    value("date") && longDate(value("date")),
    discipline && (catalog?.disciplines.find(o => o.id === discipline)?.label ?? discipline),
    titled ? doc.filename : "",
  ].filter(Boolean);
}

export function DocumentWorkspace({ row, catalog, priorLabel, onCorrect, onRetry, onSplit, onJump, onDismiss, onClose, onPrevious, onNext, onOpenMessage, marksTick = 0, earlier, earlierTick = 0, onOpenDocument, from }: Props) {
  const doc = row.doc;
  const pdf = !!doc && /\.pdf$/i.test(doc.filename);
  const markdown = !!doc && /\.(md|markdown)$/i.test(doc.filename);
  const preview = pdf || markdown;
  const filed = doc?.status === "filed";
  const title = doc?.fields.find(f => f.field === "title")?.value ?? "";
  const number = doc ? doc.fields.find(f => f.field === "number")?.value || doc.number || "" : "";
  const toCheck = filed ? FIELDS.filter(spec => ["check", "unchecked"].includes(stateOf(doc.fields.find(f => f.field === spec.field)))).length : 0;

  const root = useRef<HTMLElement>(null);
  const frame = useRef<HTMLIFrameElement>(null);
  const filingId = useId();
  // Measured before the first paint, so the filing column never jumps in.
  const [roomy, setRoomy] = useState(false);
  useLayoutEffect(() => {
    const el = root.current;
    if (!el) return;
    const measure = () => setRoomy(el.getBoundingClientRect().width >= BESIDE_MIN);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const layout = !preview ? "alone" : roomy ? "beside" : "over";
  // Beside the page it stays as the user last left it; over the page it starts
  // closed for each document, so opening one always shows the document.
  const [besideClosed, setBesideClosed] = useState(readFilingClosed);
  const [overOpen, setOverOpen] = useState(false);

  // Comments (docs/plans/2026-12-05-document-comments.md, section 7): on a
  // PDF SiteWise draws, not on a sealed tender or in the fallback frame.
  const commentsId = useId();
  const [drawer, setDrawer] = useState<PdfDrawer | null>(null);
  const [framed, setFramed] = useState(false);
  const markable = pdf && !framed && !!doc && !doc.sealed;
  const [openAt] = useState(() => takeOpenMark(doc?.id));
  const [commenting, setCommenting] = useState(() => { const carry = chosen.stepping || !!openAt; chosen.stepping = false; return carry; });
  const commentMode = markable && commenting;
  const [tool, setToolState] = useState<Tool>(chosen.tool);
  const [colour, setColourState] = useState<Colour>(chosen.colour);
  const [hidden, setHiddenState] = useState(chosen.hidden);
  const [style, setStyleState] = useState(readStyle);
  const chatOn = useChatOn();
  const [selected, setSelected] = useState<string | null>(openAt);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [pages, setPages] = useState(0);
  const [notice, setNotice] = useState("");
  const [snip, setSnip] = useState<Snip | null>(null);
  // PdfView's way to draw a region afresh, once the file is open.
  const regionDrawer = useRef<RegionDrawer | null>(null);
  const pending = useRef<(() => void) | null>(null);
  const store = useMarks(doc?.project_id ?? "", pdf && doc && !doc.sealed ? doc.id : null, marksTick, setNotice);
  // The revision this one supersedes: only its sent comments are shown here,
  // and only their tick writes; nothing is copied onto this page.
  // Read when comment mode opens, not with every document.
  const earlierStore = useMarks(doc?.project_id ?? "", commentMode && earlier ? earlier.id : null, earlierTick, setNotice);

  const filing = layout === "alone" || (!commentMode && (layout === "beside" ? !besideClosed : overOpen));
  const leaveComments = () => { pending.current?.(); setDraft(null); setSelected(null); setCommenting(false); setSnip(null); };
  const enterComments = (key?: string) => { setCommenting(true); setHiddenState(false); chosen.hidden = false; setOverOpen(false); setSelected(key ?? null); };
  // Opening one column closes the other.
  const toggleFiling = () => {
    if (commentMode) {
      leaveComments();
      if (layout === "beside") { storeFilingClosed(false); setBesideClosed(false); } else setOverOpen(true);
      return;
    }
    if (layout === "beside") { storeFilingClosed(!besideClosed); setBesideClosed(!besideClosed); }
    else setOverOpen(open => !open);
  };
  const toggleComments = () => { if (commentMode) leaveComments(); else enterComments(); };
  const setTool = (t: Tool) => { chosen.tool = t; setToolState(t); };
  const setHidden = (h: boolean) => { chosen.hidden = h; setHiddenState(h); if (h) leaveComments(); };
  const markOf = (key: string | null) => store.marks.find(m => m.key === key);
  // A colour picked with a comment open or a mark chosen applies to it too.
  const setColour = (c: Colour) => {
    chosen.colour = c;
    setColourState(c);
    if (draft) { setDraft({ ...draft, colour: c }); return; }
    const m = markOf(selected);
    if (m && !m.sentMessage && m.colour !== c) store.update(m.key, { ...contentOf(m), colour: c });
  };

  // A comment's words set where they sit: broken into lines as the page
  // shows them, its block kept on the page.
  const commitDraft = (d: Draft) => {
    setDraft(null);
    const words = d.text.trim();
    if (!words) return;
    const lines = wrapLines(words, d.size, measureText, d.wrap * d.size);
    const block = commentBlock([0, 0], lines, d.size, measureText);
    const shape: CommentShape = { tip: d.tip && roundPt(d.tip), at: draftAt(d, block.w, block.h), lines, size: d.size, width: d.width, wrap: d.wrap, scale: d.scale, page_w: d.page_w, page_h: d.page_h };
    const was = d.key ? markOf(d.key) : undefined;
    if (was) { if (was.body !== words || JSON.stringify(was.shape) !== JSON.stringify(shape)) store.update(was.key, { ...contentOf(was), body: words, shape }); }
    else if (!d.key) store.create({ kind: "comment", page: d.page, shape, body: words, colour: d.colour, report: false });
  };
  const commitRef = useRef(commitDraft);
  commitRef.current = commitDraft;
  // Words changed in the column: a comment on the page breaks its lines again.
  const reword = (m: Mark, words: string) => {
    if (m.page === null || !("at" in m.shape)) { store.update(m.key, { ...contentOf(m), body: words }); return; }
    const c = m.shape as CommentShape;
    const lines = wrapLines(words, c.size, measureText, wrapOf(c) * c.size);
    const block = commentBlock(c.at, lines, c.size, measureText);
    store.update(m.key, { ...contentOf(m), body: words, shape: { ...c, lines, at: roundPt(keepOnPage(c.at, block.w, block.h, c)) } });
  };

  // A comment's text size and width: the one being typed, else the chosen
  // comment, else what the next comment takes. A pick applies to the comment
  // open or chosen (with Undo, as any edit) and is kept for new ones.
  const placedComment = (m: Mark | undefined) => m && m.kind === "comment" && m.page !== null && "at" in m.shape && !m.sentMessage && m.state !== "failed" ? m : undefined;
  const chosenComment = placedComment(markOf(selected));
  const styled = draft ?? (chosenComment && (chosenComment.shape as CommentShape));
  const restyle = (change: { wrap?: number; scale?: number }, next: StyleChoice) => {
    setStyleState(next);
    storeStyle(next);
    if (draft) {
      const scale = change.scale ?? draft.scale;
      setDraft({ ...draft, wrap: change.wrap ?? draft.wrap, scale, size: scaledSize(draft.size / draft.scale, scale) });
      return;
    }
    if (!chosenComment) return;
    const shape = restyleComment(chosenComment.shape as CommentShape, chosenComment.body, change, measureText);
    if (JSON.stringify(shape) !== JSON.stringify(chosenComment.shape)) store.update(chosenComment.key, { ...contentOf(chosenComment), shape });
  };
  const commentStyle: CommentStyle | undefined = commentMode && (tool === "comment" || styled) ? {
    text: styled ? textStep(scaleOf(styled)) : style.text,
    wrap: styled ? wrapStep(wrapOf(styled)) : style.wrap,
    onText: text => restyle({ scale: TEXT_SCALES[text] }, { ...style, text }),
    onWrap: wrap => restyle({ wrap: WRAPS[wrap] }, { ...style, wrap }),
  } : undefined;

  // The column's line goes to its mark on the page.
  const goToMark = (key: string) => {
    const m = markOf(key);
    setSelected(key);
    if (!m || m.page === null) return;
    const find = () => root.current?.querySelector<SVGGraphicsElement>(`.marks-layer [data-mark-key="${CSS.escape(key)}"]`);
    const shown = (el: Element) => {
      const r = el.getBoundingClientRect(), view = root.current?.querySelector(".document-pdf-scroll")?.getBoundingClientRect();
      return !!view && r.top >= view.top && r.bottom <= view.bottom && r.left >= view.left && r.right <= view.right;
    };
    const el = find();
    if (el) { if (!shown(el)) el.scrollIntoView({ block: "center", inline: "center" }); return; }
    setAt(now => ({ page: m.page!, request: now.request + 1 }));
    let tries = 0;
    const look = () => { const found = find(); if (found) found.scrollIntoView({ block: "center", inline: "center" }); else if (tries++ < 120) requestAnimationFrame(look); };
    requestAnimationFrame(look);
  };
  // Send comments… opens Send with the comments ticked, commented sheets
  // only, and To the document's sender (or its firm) when SiteWise knows it.
  const sendComments = () => { if (doc) dialogOf("send")?.open({ documents: doc.id, comments: "marked", ...(store.replyTo ? { to: store.replyTo, to_suggested: "yes" } : {}) }); };

  // Opened from the next revision's "From Rev A": go to that comment once
  // the marks and the pages are in.
  const opening = useRef(openAt);
  useEffect(() => {
    const id = opening.current;
    if (!id || store.status !== "ready" || pages === 0) return;
    opening.current = null;
    const m = store.marks.find(x => x.id === id);
    if (m) goToMark(m.key);
  }, [store.status, store.marks, pages]);

  // A line of "From Rev A" opens the earlier revision at its comment.
  const earlierColumn: Earlier | undefined = earlier && {
    label: earlier.label,
    marks: sentComments(earlierStore.marks),
    onClose: (m, closed) => earlierStore.close(m.key, closed),
    onRetry: m => earlierStore.retry(m.key),
    onOpen: m => {
      if (!onOpenDocument || !m.id) return;
      chosen.openMark = { doc: earlier.id, mark: m.id };
      onOpenDocument(earlier.id);
    },
  };

  // Snip: the region as drawn, with its marks, onto the clipboard, and a
  // quiet note at the region for a few seconds with Add to report.
  const takeSnip = (page: number, region: Rect) => {
    const canvas = root.current ? pageCanvas(root.current, page) : null;
    const layer = root.current?.querySelector<HTMLElement>(`.document-pdf-layer[data-page="${page}"]`);
    const size = layer ? { page_w: Number(layer.dataset.width), page_h: Number(layer.dataset.height) } : null;
    const plan = canvas && size ? planSnip(region, size, canvas) : null;
    if (!canvas || !size || !plan) { setSnip({ id: Date.now(), page, region, size: size ?? { page_w: 1, page_h: 1 }, copied: "failed", png: null }); return; }
    let png: Promise<Blob>;
    try {
      const marks = store.marks.filter(m => m.page === page);
      // The screen's pixels, taken now; drawn afresh at a readable size when
      // they are too few, and kept for when that drawing fails.
      const screen = composeSnip(canvas, plan, marks);
      const sharp = sharpenSnip(plan);
      const draw = regionDrawer.current;
      png = (sharp !== plan && draw ? sharpSnip(draw, page, sharp, marks, screen) : Promise.resolve(screen)).then(pngOf);
    } catch {
      setSnip({ id: Date.now(), page, region, size, copied: "failed", png: null });
      return;
    }
    const id = Date.now();
    setSnip({ id, page, region, size, copied: "copying", png });
    // Written in the press's own turn, so the browser takes it as the PM's act.
    void copyImage(png).then(ok => setSnip(s => (s?.id === id ? { ...s, copied: ok ? "copied" : "failed" } : s)));
  };
  // The report row names the document as the notes table does: number,
  // revision and title; the image's caption adds the page.
  const revision = doc ? revisionWords(doc) : "";
  const snipDocument = [number, revision, title || row.filename].filter(Boolean).join(" ");
  const snipCaption = (page: number) => [number || title || row.filename, revision, pages > 1 ? `p. ${page}` : ""].filter(Boolean).join(", ");
  const addSnip = (s: Snip) => s.png ? s.png.then(png => addSnipToReport(doc!.project_id, png, snipDocument, snipCaption(s.page))) : Promise.reject(new Error("no image"));

  const marking: Marking = {
    store, on: commentMode, hidden, tool, colour, selected, draft,
    wrap: WRAPS[style.wrap], scale: TEXT_SCALES[style.text],
    select: setSelected,
    openOn: key => enterComments(key),
    setDraft,
    commitDraft: useCallback((d: Draft) => commitRef.current(d), []),
    setPending: useCallback((cancel: (() => void) | null) => { pending.current = cancel; }, []),
    snip: takeSnip,
    snipped: snip && { page: snip.page, region: snip.region },
  };
  const commentCount = store.status === "ready" ? store.marks.filter(hasWords).length : doc?.unsent_comments ?? 0;

  // A suggestion's page. PDF.js moves there; the fallback frame only takes a
  // page when it loads, so each request loads the frame again at that page.
  const [at, setAt] = useState({ page: 1, request: 0 });
  const showPage = (page: number) => { setAt(now => ({ page, request: now.request + 1 })); setOverOpen(false); };

  // SiteWise draws the pages; the browser's own viewer is the silent fallback
  // when PDF.js cannot open the file (or its code cannot be loaded).
  useEffect(() => {
    if (!pdf) return;
    let live = true;
    loadPdfView().then(view => { if (live) setDrawer(() => view); }, () => { if (live) setFramed(true); });
    return () => { live = false; };
  }, [pdf]);

  // Escape cancels a drawing in progress, then leaves comment mode, then
  // closes the document. It is taken before the register sees it, so the
  // selection there is left as it was; an open editor or menu keeps its own
  // Escape. Alt+Up and Alt+Down step through the documents panel.
  const modeRef = useRef(commentMode);
  modeRef.current = commentMode;
  const leaveRef = useRef(leaveComments);
  leaveRef.current = leaveComments;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented) return;
      const target = e.target instanceof Element ? e.target : null;
      if (e.key === "Escape") {
        if (target?.closest('input, select, textarea, [contenteditable="true"], [role="menu"], [role="listbox"], [role="dialog"], dialog, [aria-haspopup][aria-expanded="true"]')) return;
        e.preventDefault();
        e.stopPropagation();
        if (pending.current) { pending.current(); pending.current = null; return; }
        if (modeRef.current) { leaveRef.current(); return; }
        onClose();
        return;
      }
      if (e.altKey && !e.ctrlKey && !e.metaKey && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
        if (target?.closest('input, select, textarea, [contenteditable="true"], [role="dialog"], dialog')) return;
        const go = e.key === "ArrowUp" ? onPrevious : onNext;
        if (!go) return;
        e.preventDefault();
        e.stopPropagation();
        chosen.stepping = modeRef.current;
        go();
      }
    };
    document.addEventListener("keydown", onKey, true);
    return () => document.removeEventListener("keydown", onKey, true);
  }, [onClose, onPrevious, onNext]);

  // In comment mode: the tools' one-key shortcuts, Delete for the chosen
  // mark, and Ctrl+Z and Ctrl+Shift+Z. Keys typed into a field stay there.
  useEffect(() => {
    if (!commentMode) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented) return;
      const target = e.target instanceof Element ? e.target : null;
      if (target?.closest('input, select, textarea, [contenteditable="true"], [role="menu"], [role="dialog"], dialog')) return;
      if (target && target !== document.body && !root.current?.contains(target)) return;
      const mod = e.ctrlKey || e.metaKey;
      if (mod && !e.altKey && (e.key === "z" || e.key === "Z" || e.key === "y")) {
        e.preventDefault();
        if (e.key === "y" || e.shiftKey) store.redo(); else store.undo();
        return;
      }
      if (mod || e.altKey) return;
      if ((e.key === "Delete" || e.key === "Backspace") && selected) {
        e.preventDefault();
        store.remove(selected);
        setSelected(null);
        return;
      }
      const picked = e.key.length === 1 ? toolForKey(e.key) : undefined;
      if (picked) { e.preventDefault(); setTool(picked); }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [commentMode, selected, store]);

  // Stacked on a narrow screen the working view sits above the register, so
  // bring the document that was just opened into view.
  useEffect(() => {
    if (!window.matchMedia("(min-width: 1101px)").matches) root.current?.scrollIntoView({ block: "start" });
  }, []);

  const viewURL = doc ? `/api/documents/${doc.id}/file?view=1` : "";
  // The browser prints the PDF itself from a same-origin frame: the fallback
  // frame when it is showing, else a hidden one made on first use and kept.
  const printFrame = useRef<HTMLIFrameElement | null>(null);
  const print = () => {
    const printFrom = (view: Window | null | undefined) => {
      try {
        if (!view) throw new Error("no frame");
        view.focus();
        view.print();
      } catch {
        window.open(viewURL, "_blank", "noopener");
      }
    };
    if (frame.current) return printFrom(frame.current.contentWindow);
    if (printFrame.current) return printFrom(printFrame.current.contentWindow);
    const hidden = document.createElement("iframe");
    hidden.className = "document-print-frame";
    hidden.title = "Print";
    hidden.tabIndex = -1;
    hidden.setAttribute("aria-hidden", "true");
    hidden.addEventListener("load", () => printFrom(hidden.contentWindow), { once: true });
    hidden.src = viewURL;
    printFrame.current = hidden;
    root.current?.append(hidden);
  };
  const more: MenuItem[] = [
    // Filing opens its pane, as the header's button did; the count to check
    // shows on the item and as a dot on the three dots.
    ...(preview ? [{ label: "Filing", icon: <IconTag />, checked: filing, closes: true, onSelect: toggleFiling,
      note: toCheck > 0 ? <span className="document-tocheck"><IconCheck />{toCheck} to check</span> : undefined }] : []),
    // Chat's own words in the strip, selected, for the PM to send or change; only with the model on.
    ...(filed && doc && !doc.sealed && chatOn ? [{ label: "Ask SiteWise…", icon: <IconAsk />, onSelect: () => void askChat("Summarise this document.", { fill: true }) }] : []),
    ...(doc ? [{ label: "Download original", icon: <IconDownload />, href: `/api/documents/${doc.id}/file`, download: true }] : []),
    ...(pdf ? [{ label: "Open in new tab", icon: <IconOpen />, href: viewURL, newTab: true },
      { label: "Print", icon: <IconPrint />, onSelect: print }] : []),
    ...(markable && store.marks.length > 0 ? [{ label: "Hide comments", icon: <IconEyeOff />, checked: hidden, onSelect: () => setHidden(!hidden) }] : []),
  ];
  const named = title || row.filename;
  const noun = from?.noun ?? "document";
  const Drawer = drawer;

  return <section ref={root} className="document-workspace" id="document-workspace" aria-label="Document viewer" data-filename={row.filename} data-layout={layout} data-filing={filing || undefined} data-comments={commentMode || undefined}>
    {/* One row: close, what the document is, then Comment and the three
        dots (Filing is in them). */}
    <PanelHead
      className="document-head"
      crumbs={from ? <BackButton before={[{ label: from.trail, onClick: () => { onClose(); from.onTrail(); } }]} to={from.here} onClick={onClose}
        title={`Back to ${from.here} (Esc)`} here={named} /> : undefined}
      lead={<button type="button" className="document-close" aria-label="Close" title="Close (Esc)" onClick={onClose}><IconClose /></button>}
      title={<span title={number ? `${number} ${named}` : named}>{number && <span className="document-number">{number}</span>}{named}</span>}
      more={<>
        {markable && <button type="button" className="page-download document-comment-toggle" aria-pressed={commentMode} aria-controls={commentMode ? commentsId : undefined} title={commentMode ? "Leave comment mode (Esc)" : "Comment on this document"} onClick={toggleComments}>
          <IconComment /><span>Comment</span>
          {commentCount > 0 && <span className="document-comment-count">{commentCount}<span className="sr-only"> comments</span></span>}
        </button>}
        {more.length > 0 && <MoreMenu label="Document actions" items={more} alert={preview && toCheck > 0 ? `${toCheck} to check` : undefined} />}
      </>}
    >
      {doc && <span className="document-meta">{identity(doc, catalog, !!title).map((part, i) => <span key={i}>{part}</span>)}</span>}
    </PanelHead>
    <div className="document-body">
      {preview && <div className="document-page">
        {!pdf ? <MarkdownPage key={doc.id} doc={doc} />
          : framed ? <PdfPage key={`${doc.id}:${at.request}`} doc={doc} page={at.page} frame={frame} />
          : Drawer ? <Drawer key={doc.id} url={`/api/documents/${doc.id}/file`} goTo={at} onFail={() => setFramed(true)} onPages={setPages} onRegionDrawer={draw => { regionDrawer.current = draw; }}
            pageLayer={markable ? size => <>
              <MarkLayer page={size.page} width={size.width} height={size.height} marks={store.marks.filter(m => m.page === size.page)} ctl={marking} />
              {commentMode && snip?.page === size.page && <SnipNote key={snip.id} snip={snip} onAdd={() => addSnip(snip)} onDone={() => setSnip(s => (s?.id === snip.id ? null : s))} />}
            </> : undefined} />
          : <p className="document-wait" role="status"><Pending delayed>Loading document…</Pending></p>}
        {commentMode && Drawer && <CommentTools tool={tool} onTool={setTool} colour={colour} onColour={setColour} canUndo={store.canUndo} onUndo={store.undo} style={commentStyle} />}
        {onPrevious && <button type="button" className="document-step" data-step="previous" aria-label={`Previous ${noun}`} title={`Previous ${noun} (Alt+↑)`} onClick={() => { chosen.stepping = commentMode; onPrevious(); }}><IconChevronLeft /></button>}
        {onNext && <button type="button" className="document-step" data-step="next" aria-label={`Next ${noun}`} title={`Next ${noun} (Alt+↓)`} onClick={() => { chosen.stepping = commentMode; onNext(); }}><IconChevronRight /></button>}
      </div>}
      {commentMode && <CommentsColumn id={commentsId} store={store} paged={pages > 1} colour={colour} selected={selected} onGo={goToMark} onWords={reword} onSend={sendComments} onOpenMessage={onOpenMessage} earlier={earlierColumn} />}
      <p className="sr-only" role="status" aria-live="polite">{notice}</p>
      {filing && <aside className="document-filing" id={filingId} aria-label="Filing details">
        <div className="section-band">
          {/* Its own close, so the PM need not go back to the three dots. With
              no preview, filing is the whole view and has nothing to close to. */}
          <span className="document-filing-title">
            {layout !== "alone" && <button type="button" className="document-filing-close" aria-label="Close filing" title="Close filing" aria-controls={filingId} onClick={toggleFiling}><IconClose /></button>}
            <h3>Filing</h3>
          </span>
          <span className="document-filing-state"><HeadState row={row} onRetry={onRetry} onDismiss={onDismiss} /></span></div>
        {!doc && <p className="tb-note" role="status">The document will be available when its upload completes.</p>}
        {doc && !preview && <p className="tb-note">There is no preview for this file type yet. Download the original to open it.</p>}
        {doc && <OCRStatus doc={doc} onReprocess={onRetry} />}
        {doc?.status === "filed" && <SentLine projectId={doc.project_id} documentId={doc.id} />}
        {doc?.source_id && (
          <p className="tb-note">
            Sheet {doc.sheet_page} of {doc.sheet_total} ·{" "}
            <button type="button" className="cell-link" onClick={() => onJump(doc.source_id!)}>
              {doc.source_filename}
            </button>
          </p>
        )}
        {doc?.expansion && (
          <p className="tb-note">
            {doc.expansion.status === "complete"
              ? `${doc.expansion.page_count} sheets listed separately. Original drawing set retained.`
              : doc.expansion.status === "pending"
                ? `Checking ${doc.expansion.page_count} pages for separate drawing sheets…`
                : doc.expansion.reason}
            {doc.expansion.status === "review" && (
              <button type="button" className="btn btn-small" onClick={() => onRetry(doc.id)}>
                Retry sheet processing
              </button>
            )}
            {doc.expansion.can_split && (
              <button type="button" className="btn btn-small" onClick={() => onSplit(doc.id)}>
                Split into pages
              </button>
            )}
          </p>
        )}
        {doc?.status === "not_filed" && (
          <p className="tb-note">
            <strong>Kept, not filed.</strong> {notFiledReason(doc)}
          </p>
        )}
        {filed && (
          <div className="reg-grid">
            {FIELDS.map((spec, i) => (
              <FieldCell
                key={spec.field}
                index={i}
                spec={spec}
                doc={doc}
                catalog={catalog}
                priorLabel={priorLabel}
                onCorrect={onCorrect}
                onJump={onJump}
              />
            ))}
          </div>
        )}
        {filed && pdf && <VisualIdentityReview doc={doc} onCorrect={onCorrect} onShowPage={showPage} />}
      </aside>}
    </div>
  </section>;
}

/** The whole PDF in the browser's own viewer, without the browser's toolbar. */
function PdfPage({ doc, page, frame }: { doc: Doc; page: number; frame: RefObject<HTMLIFrameElement | null> }) {
  const [loaded, setLoaded] = useState(false);
  const open = `${page > 1 ? `page=${page}&` : ""}toolbar=0&navpanes=0&view=FitH`;
  return <div className="document-frame">
    {!loaded && <p className="document-wait" role="status"><Pending delayed>Loading document…</Pending></p>}
    <iframe ref={frame} title={`Document: ${doc.filename}`} src={`/api/documents/${doc.id}/file?view=1#${open}`} onLoad={() => setLoaded(true)} />
  </div>;
}

/** Markdown as literal text, never as HTML. */
function MarkdownPage({ doc }: { doc: Doc }) {
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState(false);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    fetch(`/api/documents/${doc.id}/file`, { signal: controller.signal })
      .then(async response => {
        if (!response.ok) throw new Error("File unavailable");
        const value = await response.text();
        if (!controller.signal.aborted) setText(value);
      })
      .catch(() => { if (!controller.signal.aborted) setError(true); });
    return () => controller.abort();
  }, [doc.id, attempt]);
  if (error) return <div className="document-wait" role="alert">
    <p>Could not load this document. Retry, or download the original.</p>
    <button type="button" className="btn btn-small" onClick={() => { setError(false); setAttempt(n => n + 1); }}><IconRetry />Retry</button>
  </div>;
  if (text === null) return <p className="document-wait" role="status"><Pending delayed>Loading document…</Pending></p>;
  return <pre className="document-text" tabIndex={0}>{text}</pre>;
}

/**
 * Who was sent this document, and who holds an older revision. "Sent", never "has": it is what SiteWise
 * sent. Nothing shows for a document never sent.
 */
function SentLine({ projectId, documentId }: { projectId: string; documentId: string }) {
  const [sends, setSends] = useState<DocumentSends | null>(null);
  useEffect(() => { readDocumentSends(projectId, documentId).then(setSends).catch(() => setSends(null)); }, [projectId, documentId]);
  if (!sends) return null;
  const mine = sends.sends.filter(s => s.this && s.send_status !== "failed");
  const holders = sends.holding_older;
  if (!mine.length && !holders.length) return null;
  const revs = [...new Set(holders.map(h => h.revision).filter(Boolean))];
  return <div className="doc-sent">
    {mine.map(s => <p key={s.message_id} className="tb-note">Sent: {transmittalNumber(s.number)} to {s.to.split(",")[0]}{s.to.includes(",") ? " and others" : ""}, {shortDay(s.sent_at)}</p>)}
    {holders.length > 0 && <p className="tb-note">
      {holders.length} {holders.length === 1 ? "address was" : "addresses were"} sent revision {revs.join(", ") || "an older one"} ·{" "}
      <button type="button" className="cell-link" onClick={() => dialogOf("send")?.open({ documents: documentId, to: holders.map(h => h.firm ? `${h.firm} <${h.address}>` : h.address).join(", ") })}>Send…</button>
    </p>}
  </div>;
}
