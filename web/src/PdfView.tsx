// A PDF's pages, drawn by PDF.js (pdfjs-dist, Mozilla, Apache-2.0) in
// SiteWise's own viewer: continuous scroll, pages drawn as they near the
// screen, fit to width on open, drawn sharp again after a zoom. The browser's
// own viewer cannot say where its page is or at what scale, so nothing could
// be drawn over it (docs/plans/2026-12-05-document-comments.md, section 5).
// This module is loaded with import() and is never in the main bundle.
//
// The page CSP is default-src 'self': the worker, the character maps, the
// standard fonts and the image decoders are all our own assets, WebAssembly
// is off (the plain-JavaScript decoders take its place), and fonts are loaded
// through the Font Loading API, which needs no data: URL or inline style.

// pdf_viewer.mjs reads globalThis.pdfjsLib as it loads, so the library is
// imported first; imports run in the order written.
import { AnnotationMode, GlobalWorkerOptions, PDFWorker, getDocument, version, type PDFDocumentLoadingTask, type PDFDocumentProxy } from "pdfjs-dist";
import { EventBus, LinkTarget, PDFLinkService, PDFViewer } from "pdfjs-dist/web/pdf_viewer.mjs";
import workerSrc from "pdfjs-dist/build/pdf.worker.min.mjs?url";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Pending } from "./Activity";
import { IconChevronDown, IconChevronUp, IconFitScreen, IconFitWidth, IconMinus, IconPlus } from "./icons";
import type { RegionDrawer } from "./marks/snip";
import "./pdf-view.css";

GlobalWorkerOptions.workerSrc = workerSrc;

// Copied beside the build by vite.config.ts (pdfjsAssets), under this version.
const assets = new URL(`${import.meta.env.BASE_URL}assets/pdfjs-${version}/`, location.origin).href;

// One worker for the visit: the next document opens without starting another.
let shared: PDFWorker | null = null;
function worker(): PDFWorker {
  if (!shared || shared.destroyed) shared = new PDFWorker();
  return shared;
}

/** A drawn page's size in PDF points at scale 1, after the page's own rotation:
 * PDF.js's viewport at scale 1, origin top left, y down. Marks are kept in these units. */
export interface PdfPageSize {
  page: number;
  width: number;
  height: number;
}

interface Props {
  /** The file, fetched whole (the route takes no Range). */
  url: string;
  /** A page to show; a new request number moves there again. */
  goTo: { page: number; request: number };
  /** PDF.js could not open or draw the file. */
  onFail: () => void;
  /** Drawn over each page, sized to it; given the page's size in points. Its
   * coordinates are points when it uses `viewBox="0 0 width height"`. */
  pageLayer?: (size: PdfPageSize) => ReactNode;
  /** The file's page count, once it is open. */
  onPages?: (count: number) => void;
  /** Given, once the file is open, a way to draw a region of a page afresh
   * at any scale (a snip); null when the file closes. */
  onRegionDrawer?: (draw: RegionDrawer | null) => void;
}

interface Layer extends PdfPageSize {
  el: HTMLDivElement;
}

// A document of several pages opens fit to its width; a single sheet opens
// with the whole page in view, and Fit returns to whichever it opened with.
const fitFor = (pages: number) => (pages === 1 ? "page-fit" : "page-width");

export default function PdfView({ url, goTo, onFail, pageLayer, onPages, onRegionDrawer }: Props) {
  const scroller = useRef<HTMLDivElement>(null);
  const pagesEl = useRef<HTMLDivElement>(null);
  const viewerRef = useRef<PDFViewer | null>(null);
  const goToRef = useRef(goTo);
  goToRef.current = goTo;
  const failRef = useRef(onFail);
  failRef.current = onFail;
  const pagesRef = useRef(onPages);
  pagesRef.current = onPages;
  const regionRef = useRef(onRegionDrawer);
  regionRef.current = onRegionDrawer;
  const [count, setCount] = useState(0);
  const [page, setPage] = useState(1);
  const [scale, setScale] = useState(1);
  const [drawn, setDrawn] = useState(false);
  const [layers, setLayers] = useState<Layer[]>([]);

  useEffect(() => {
    const container = scroller.current, inner = pagesEl.current;
    if (!container || !inner) return;
    let over = false, firstDrawn = false;
    const fail = () => { if (!over) { over = true; failRef.current(); } };
    const abort = new AbortController();
    const eventBus = new EventBus();
    const linkService = new PDFLinkService({ eventBus, externalLinkTarget: LinkTarget.BLANK, externalLinkRel: "noopener noreferrer nofollow" });
    let viewer: PDFViewer;
    try {
      viewer = new PDFViewer({
        container, viewer: inner, eventBus, linkService,
        // Markups in the file are drawn; its form fields are not live.
        annotationMode: AnnotationMode.ENABLE,
        enableAutoLinking: false,
      });
    } catch {
      fail();
      return;
    }
    linkService.setViewer(viewer);
    viewerRef.current = viewer;

    // The layer over each page goes back in whenever PDF.js redraws the page,
    // since a redraw clears the page's children other than its own layers. It
    // is put back as soon as it is taken out, so a mark never blinks and words
    // being typed keep their place; the layer is told, to keep their focus.
    const found = new Map<number, Layer>();
    const watching = new Map<number, MutationObserver>();
    const attach = (n: number) => {
      const view = viewer.getPageView(n - 1) as { div?: HTMLDivElement; pdfPage?: { getViewport: (p: { scale: number }) => { width: number; height: number } } } | undefined;
      if (!view?.div || !view.pdfPage) return;
      let layer = found.get(n);
      if (!layer) {
        const size = view.pdfPage.getViewport({ scale: 1 });
        const el = document.createElement("div");
        el.className = "document-pdf-layer";
        el.dataset.page = String(n);
        el.dataset.width = String(Math.round(size.width * 100) / 100);
        el.dataset.height = String(Math.round(size.height * 100) / 100);
        layer = { el, page: n, width: size.width, height: size.height };
        found.set(n, layer);
        setLayers([...found.values()]);
      }
      if (layer.el.parentNode !== view.div) {
        view.div.append(layer.el);
        layer.el.dispatchEvent(new Event("sitewise:layer-attached"));
      }
      if (!watching.has(n)) {
        const page = view.div;
        const watch = new MutationObserver(() => { if (layer.el.parentNode !== page) attach(n); });
        watch.observe(page, { childList: true });
        watching.set(n, watch);
      }
    };

    let fit = fitFor(0);
    eventBus.on("pagesinit", () => {
      fit = fitFor(viewer.pagesCount);
      viewer.currentScaleValue = fit;
      const asked = goToRef.current.page;
      if (asked > 1) viewer.currentPageNumber = Math.min(asked, viewer.pagesCount);
    });
    eventBus.on("pagechanging", (e: { pageNumber: number }) => setPage(e.pageNumber));
    eventBus.on("scalechanging", (e: { scale: number }) => setScale(e.scale));
    eventBus.on("pagerender", (e: { pageNumber: number }) => attach(e.pageNumber));
    eventBus.on("pagerendered", (e: { pageNumber: number; cssTransform: boolean; error: unknown }) => {
      attach(e.pageNumber);
      if (e.error) { if (!firstDrawn) fail(); return; }
      if (e.cssTransform) return;
      if (!firstDrawn) { firstDrawn = true; setDrawn(true); }
      // Read by the speed evidence (first page drawn, a zoom drawn sharp).
      performance.mark("sitewise:pdf-drawn", { detail: { page: e.pageNumber, scale: viewer.currentScale } });
    });

    // The fit holds as the pane is resized (filing or comments opened or closed).
    const refit = new ResizeObserver(() => { if (viewer.currentScaleValue === fit) viewer.currentScaleValue = fit; });
    refit.observe(container);

    let task: PDFDocumentLoadingTask | null = null;
    (async () => {
      const response = await fetch(url, { signal: abort.signal });
      if (!response.ok) throw new Error("file unavailable");
      const data = new Uint8Array(await response.arrayBuffer());
      if (over) return;
      task = getDocument({
        data,
        worker: worker(),
        cMapUrl: `${assets}cmaps/`,
        cMapPacked: true,
        standardFontDataUrl: `${assets}standard_fonts/`,
        wasmUrl: `${assets}wasm/`,
        useWasm: false,
        enableXfa: false,
        // No isEvalSupported here: this PDF.js (6.5) has dropped the option
        // and never evaluates code; the CSP forbids eval in any case.
      });
      // A password-protected file goes to the browser's own viewer, which asks.
      task.onPassword = () => fail();
      const pdf: PDFDocumentProxy = await task.promise;
      if (over) return;
      viewer.setDocument(pdf);
      linkService.setDocument(pdf);
      setCount(pdf.numPages);
      pagesRef.current?.(pdf.numPages);
      // A region drawn on its own canvas: page points (the viewport at scale
      // 1, as the marks are kept) taken to the canvas by `transform`, which
      // PDF.js applies before the viewport's. The canvas clips the rest.
      regionRef.current?.(async (n, out, transform) => {
        if (over) throw new Error("closed");
        const page = await pdf.getPage(n);
        await page.render({ canvas: out, viewport: page.getViewport({ scale: 1 }), transform, annotationMode: AnnotationMode.ENABLE }).promise;
      });
    })().catch(() => fail());

    return () => {
      over = true;
      regionRef.current?.(null);
      abort.abort();
      refit.disconnect();
      viewerRef.current = null;
      void task?.destroy();
      for (const watch of watching.values()) watch.disconnect();
      for (const layer of found.values()) layer.el.remove();
    };
  }, [url]);

  // A page asked for after the pages are in (a suggestion's page in Filing).
  useEffect(() => {
    const viewer = viewerRef.current;
    if (goTo.request > 0 && viewer?.pagesCount) viewer.currentPageNumber = Math.min(goTo.page, viewer.pagesCount);
  }, [goTo.request, goTo.page]);

  // The buttons and keys zoom about the middle of what is on screen.
  const zoom = useCallback((steps: number) => {
    const el = scroller.current;
    viewerRef.current?.updateScale({ steps, drawingDelay: 250, origin: el ? [el.clientWidth / 2, el.clientHeight / 2] : undefined });
  }, []);
  const fit = () => { if (viewerRef.current) viewerRef.current.currentScaleValue = fitFor(count); };
  const step = (by: number) => {
    const viewer = viewerRef.current;
    if (viewer) viewer.currentPageNumber = Math.max(1, Math.min(viewer.pagesCount, viewer.currentPageNumber + by));
  };

  // Ctrl+wheel (and a trackpad pinch, which arrives as one) zooms about the pointer.
  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      const viewer = viewerRef.current;
      if (!viewer?.pagesCount) return;
      const px = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaMode === 2 ? e.deltaY * 400 : e.deltaY;
      const box = el.getBoundingClientRect();
      viewer.updateScale({ scaleFactor: Math.exp(-Math.max(-120, Math.min(120, px)) / 300), origin: [e.clientX - box.left, e.clientY - box.top], drawingDelay: 250 });
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, []);

  // + and − zoom while the document is open and nothing is being typed.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return;
      if (!["+", "=", "-", "_", "−"].includes(e.key)) return;
      const target = e.target instanceof Element ? e.target : null;
      if (target?.closest('input, select, textarea, [contenteditable="true"], [role="dialog"], dialog')) return;
      e.preventDefault();
      zoom(e.key === "+" || e.key === "=" ? 1 : -1);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [zoom]);

  return <div className="document-pdf" data-single={count === 1 || undefined}>
    <div ref={scroller} className="document-pdf-scroll" tabIndex={0} aria-label="Pages">
      <div ref={pagesEl} className="pdfViewer" />
    </div>
    {!drawn && <p className="document-wait" role="status"><Pending delayed>Loading document…</Pending></p>}
    {drawn && count > 0 && <div className="document-pdf-pill" role="toolbar" aria-label="Page and zoom">
      {count > 1 && <>
        <button type="button" aria-label="Previous page" title="Previous page" disabled={page <= 1} onClick={() => step(-1)}><IconChevronUp /></button>
        <span className="document-pdf-at">{page} / {count}</span>
        <button type="button" aria-label="Next page" title="Next page" disabled={page >= count} onClick={() => step(1)}><IconChevronDown /></button>
        <span className="document-pdf-rule" aria-hidden="true" />
      </>}
      <button type="button" aria-label="Zoom out" title="Zoom out (−)" onClick={() => zoom(-1)}><IconMinus /></button>
      <span className="document-pdf-scale">{Math.round(scale * 100)}%</span>
      <button type="button" aria-label="Zoom in" title="Zoom in (+)" onClick={() => zoom(1)}><IconPlus /></button>
      {count === 1
        ? <button type="button" aria-label="Fit page" title="Fit page" onClick={fit}><IconFitScreen /></button>
        : <button type="button" aria-label="Fit to width" title="Fit to width" onClick={fit}><IconFitWidth /></button>}
    </div>}
    {pageLayer && layers.map(layer => createPortal(pageLayer({ page: layer.page, width: layer.width, height: layer.height }), layer.el, `layer-${layer.page}`))}
  </div>;
}
