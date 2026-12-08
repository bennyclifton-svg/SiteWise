import { runsChanged } from "./runsApi";
import { emptySelection, selectAll as selectDocumentRows, type Selection } from "./table/selection";
import { Activity, Pending } from "./Activity";
import { readLocationChoice, writeLocationChoice } from "./workbenchLocation";
// A chosen project: drop files anywhere on the page, watch each become a title
// block, correct any box. Live updates come from the durable event stream and
// never move focus.

import { lazy, Suspense, useCallback, useEffect, useMemo, useReducer, useRef, useState, type DragEvent, type ReactNode } from "react";
import {
  api,
  request,
  ApiError,
  EVENT_KINDS,
  upload,
  type Catalog,
  type Doc,
  type DocumentList,
  type ReadSetting,
  type StreamEvent,
} from "./api";
import { type RowModel } from "./DocumentRow";
import { CockpitFrame } from "./CockpitFrame";

// The chat strip is its own chunk, fetched after the workbench has rendered,
// so opening a project does not wait for it.
const Chat = lazy(() => import("./Chat"));
import { LeftNav, type WorkbenchView } from "./LeftNav";
import { ChatThreads } from "./ChatThreads";
import { Profile, type ProfileRunState } from "./Profile";
import { Register } from "./Register";
import { DocumentWorkspace, type DocumentOrigin } from "./DocumentWorkspace";
import { Procurement } from "./Procurement";
import { ShareHost } from "./ShareDialog";
import { type MailState } from "./MailIn";
import { SendHost } from "./SendDialog";
import { Costs } from "./Costs";
import { Program } from "./Program";
import { Correspondence, type CorrespondenceTab } from "./Correspondence";
import { RegisterSheet, rowLabel, type SheetFill } from "./RegisterSheet";
import { useRegisterData } from "./registerData";
import { ProjectReport } from "./ProjectReport";
import { useProjectReportDialog } from "./ProjectReportButton";
import { registerDialog, registerHost, tableOf, whenReady } from "./chatView";
import { newerAnnouncement, type RemoteProgram } from "./programApi";
import { activeTab, closeTab, openTab, pruneTabs, readTabs, relabelTab, replaceTab, showSection, showTab, stepTab, tabKey, writeTabs, type TabsState, type WorkTab } from "./workTabState";
import { WorkTabRow, WorkTabsContext, type ShowPlace, type WorkTabsApi } from "./WorkTabs";
import { shellKey, typingIn } from "./shellPrefs";
import type { CostTab } from "./Costs";
import { SpecificationSchedule as Specifications } from "./SpecificationSchedule";
import { ocrStage } from "./OCRStatus";

/** The revision a document supersedes, for the "From Rev A" fold in its
 * comments column: named by its revision, else its number. Only the one
 * immediately before; a chain further back is not followed. */
function earlierRevision(doc: Doc | undefined, docs: Record<string, Doc>): { id: string; label: string } | undefined {
  const prior = doc?.supersedes_id ? docs[doc.supersedes_id] : undefined;
  if (!prior) return undefined;
  const value = (field: string) => prior.fields.find(f => f.field === field)?.value || "";
  const rev = value("revision") || prior.revision || "";
  const label = rev ? (/^rev/i.test(rev) ? rev : `Rev ${rev}`) : value("number") || prior.number || prior.filename;
  return { id: prior.id, label };
}

const STALE_MS = 8000;
const UPLOAD_CONCURRENCY = 4;
const ACCEPT = ".pdf,.docx,.xlsx,.md,.markdown";

interface Upload {
  key: string;
  filename: string;
  progress: number;
  queued?: boolean;
  error?: string;
  docId?: string;
}

interface State {
  phase: "loading" | "ready" | "missing" | "error";
  error?: string;
  projectName: string;
  docs: Record<string, Doc>;
  /** Row keys, newest first. A key is a document id or an upload key. */
  order: string[];
  uploads: Record<string, Upload>;
  /** When each document's bytes finished uploading in this tab (performance clock). */
  sentAt: Record<string, number>;
  /** Wall-clock time each pending filing was started from this tab. */
  pendingSince: Record<string, number>;
  filedIn: Record<string, number>;
  duplicate: Record<string, boolean>;
  interrupted: Record<string, boolean>;
  landed: Record<string, boolean>;
  /** Events that arrived before their upload's response: a fast filing can
   *  beat the HTTP reply. Applied when the document joins the list. */
  early: Record<string, StreamEvent>;
  loadedAt: number;
}

type Action =
  | { type: "renamed"; name: string }
  | { type: "loaded"; list: DocumentList }
  | { type: "failed"; missing: boolean; error: string }
  | { type: "uploadStart"; items: { key: string; filename: string }[] }
  | { type: "uploadProgress"; key: string; progress: number }
  | { type: "uploadDone"; key: string; doc: Doc; created: boolean; at: number }
  | { type: "uploadFailed"; key: string; error: string }
  | { type: "dismiss"; key: string }
  | { type: "event"; ev: StreamEvent; at: number }
  | { type: "doc"; doc: Doc }
  | { type: "externalDoc"; doc: Doc }
  | { type: "retrying"; id: string }
  | { type: "unland"; id: string }
  | { type: "reading"; ids: string[]; setting: ReadSetting }
  | { type: "removed"; ids: string[] };

const initial: State = {
  phase: "loading",
  projectName: "",
  docs: {},
  order: [],
  uploads: {},
  sentAt: {},
  pendingSince: {},
  filedIn: {},
  duplicate: {},
  interrupted: {},
  landed: {},
  early: {},
  loadedAt: 0,
};

const MAX_EARLY = 200;

function without<T>(rec: Record<string, T>, key: string): Record<string, T> {
  const next = { ...rec };
  delete next[key];
  return next;
}

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "renamed": return { ...state, projectName: action.name };
    case "loaded": {
      const docs: Record<string, Doc> = {};
      for (const d of action.list.documents) docs[d.id] = d;
      return {
        ...state,
        phase: "ready",
        projectName: action.list.project.name,
        docs,
        order: action.list.documents.map((d) => d.id),
        loadedAt: Date.now(),
      };
    }
    case "failed":
      return { ...state, phase: action.missing ? "missing" : "error", error: action.error };
    case "uploadStart": {
      // A batch goes on top in the order it was chosen.
      const uploads = { ...state.uploads };
      for (const it of action.items) uploads[it.key] = { key: it.key, filename: it.filename, progress: 0, queued: true };
      return { ...state, uploads, order: [...action.items.map((it) => it.key), ...state.order] };
    }
    case "uploadProgress": {
      const up = state.uploads[action.key];
      if (!up) return state;
      return { ...state, uploads: { ...state.uploads, [action.key]: { ...up, progress: action.progress, queued: false } } };
    }
    case "uploadDone": {
      const { doc, key } = action;
      // An event may have landed before the upload response; keep the newer status.
      const known = state.docs[doc.id];
      const merged = known && known.status !== "pending" ? known : doc;
      const order = state.order.filter((k) => k !== doc.id).map((k) => (k === key ? doc.id : k));
      const next: State = {
        ...state,
        docs: { ...state.docs, [doc.id]: merged },
        order,
        uploads: without(state.uploads, key),
        sentAt: doc.status === "pending" ? { ...state.sentAt, [doc.id]: action.at } : state.sentAt,
        pendingSince: doc.status === "pending" ? { ...state.pendingSince, [doc.id]: Date.now() } : state.pendingSince,
        duplicate: action.created ? without(state.duplicate, doc.id) : { ...state.duplicate, [doc.id]: true },
        early: without(state.early, doc.id),
      };
      const early = state.early[doc.id];
      return early ? reducer(next, { type: "event", ev: early, at: action.at }) : next;
    }
    case "uploadFailed": {
      const up = state.uploads[action.key];
      if (!up) return state;
      return { ...state, uploads: { ...state.uploads, [action.key]: { ...up, error: action.error } } };
    }
    case "dismiss":
      return { ...state, uploads: without(state.uploads, action.key), order: state.order.filter((k) => k !== action.key) };
    case "event": {
      const { ev } = action;
      const id = ev.payload?.document_id ?? ev.document_id;
      if (!id) return state;
      const doc = state.docs[id];
      if (!doc) {
        // Not listed yet: keep the newest event for when its upload returns.
        // Events for other projects share the org stream, so the store is capped.
        if (!(id in state.early) && Object.keys(state.early).length >= MAX_EARLY) return state;
        return { ...state, early: { ...state.early, [id]: ev } };
      }
      if (ev.kind === "filing_failed") {
        return doc.status === "pending" ? { ...state, interrupted: { ...state.interrupted, [id]: true } } : state;
      }
      const p = ev.payload;
      const next: Doc = {
        ...doc,
        status: p.status ?? doc.status,
        reason: p.reason ?? doc.reason,
        fields: p.fields ?? doc.fields,
      };
      const landing = doc.status === "pending" && next.status !== "pending";
      const sent = state.sentAt[id];
      return {
        ...state,
        docs: { ...state.docs, [id]: next },
        interrupted: landing ? without(state.interrupted, id) : state.interrupted,
        landed: landing ? { ...state.landed, [id]: true } : state.landed,
        filedIn: landing && sent !== undefined ? { ...state.filedIn, [id]: action.at - sent } : state.filedIn,
      };
    }
    case "externalDoc": {
      if (state.docs[action.doc.id]) return state;
      const early = state.early[action.doc.id];
      const next = { ...state, docs: { ...state.docs, [action.doc.id]: action.doc },
        order: [action.doc.id, ...state.order], early: without(state.early, action.doc.id) };
      return early ? reducer(next, { type: "event", ev: early, at: performance.now() }) : next;
    }
    case "doc":
      return { ...state, docs: { ...state.docs, [action.doc.id]: action.doc } };
    case "retrying":
      return {
        ...state,
        interrupted: without(state.interrupted, action.id),
        sentAt: { ...state.sentAt, [action.id]: performance.now() },
        pendingSince: { ...state.pendingSince, [action.id]: Date.now() },
      };
    case "unland":
      return { ...state, landed: without(state.landed, action.id) };
    case "removed": {
      const gone = new Set(action.ids);
      const docs = { ...state.docs };
      for (const id of gone) delete docs[id];
      return { ...state, docs, order: state.order.filter((k) => !gone.has(k)) };
    }
    case "reading": {
      // The server applies a drawing set's setting to its sheets too.
      const ids = new Set(action.ids);
      const docs = { ...state.docs };
      for (const d of Object.values(state.docs)) {
        if (ids.has(d.id) || (d.source_id && ids.has(d.source_id))) docs[d.id] = { ...d, profile_read: action.setting };
      }
      return { ...state, docs };
    }
  }
}

interface Props {
  onRenamed: (id: string, name: string) => void;
  projectId: string;
  catalog: Catalog | null;
  projects: { id: string; name: string }[] | null;
  navigate: (path: string) => void;
  onSignedOut: () => void;
  onHome: () => void;
}

export function Project({ projectId, catalog, projects, navigate, onSignedOut, onHome, onRenamed }: Props) {
  const [state, dispatch] = useReducer(reducer, initial);
  const [cursor, setCursor] = useState<number | null>(null);
  const [live, setLive] = useState<"live" | "reconnecting" | "offline">("reconnecting");
  const [over, setOver] = useState(false);
  const [announcement, setAnnouncement] = useState("");
  const [flash, setFlash] = useState<string | null>(null);
  // The tab row (docs/plans/2026-12-06-workbench-tabs.md): the open work,
  // kept per project in this browser. The document, register item, payment
  // schedule or conversation showing is the active work tab.
  const [work, setWork] = useState<TabsState>(() => readTabs(projectId));
  useEffect(() => writeTabs(projectId, work), [projectId, work]);
  const activeWork = activeTab(work);
  const openDocument = activeWork?.kind === "doc" ? activeWork.id : null;
  // Where each open document came from when it was not the documents panel
  // (a message's attachment, a register sheet): the viewer's way back.
  const [origins, setOrigins] = useState<Record<string, DocumentOrigin>>({});
  const [now, setNow] = useState(() => Date.now());
  const [profileTick, setProfileTick] = useState(0);
  // The profile's update as the nav and tab title show it; views opened since it finished.
  const [profileRun, setProfileRun] = useState<ProfileRunState | null>(null);
  const [visitedSinceRun, setVisitedSinceRun] = useState<Partial<Record<WorkbenchView, boolean>>>({});
  const [profileFeedbackTarget, setProfileFeedbackTarget] = useState<HTMLDivElement | null>(null);
  // A link may name an old view: view=register opens Correspondence.
  const [linkedView] = useState(() => readLocationChoice<WorkbenchView>("view", ["profile", "costs", "procurement", "specifications", "program", "correspondence", "report", "register"], "profile"));
  const initialView: WorkbenchView = linkedView === "register" ? "correspondence" : linkedView;
  // The middle panel's view, and every view opened so far: each stays
  // mounted once opened, so its filters and selection survive a switch.
  const [view, setView] = useState<WorkbenchView>(initialView);
  const [opened, setOpened] = useState<ReadonlySet<WorkbenchView>>(() => new Set([initialView]));
  const [corrTab, setCorrTab] = useState<CorrespondenceTab>("register");
  const [costTab, setCostTab] = useState<CostTab>("plan");
  // The project's mail, from Correspondence's Messages read: its held count.
  const [mail, setMail] = useState<MailState>({ available: false, held: 0 });
  // The register row drilled in to, as a work tab, and where its breadcrumb
  // goes back to when not Correspondence. The project report Report shows
  // (chat may name it).
  const registerItem = activeWork?.kind === "item" ? activeWork.id : null;
  const registerBack = activeWork?.kind === "item" ? activeWork.back ?? "" : "";
  const [reportId, setReportId] = useState<string | null>(null);
  // The chat the left nav asked the panel to open ("" starts a new one; n
  // moves so the same pick twice still opens it), the one open, and a tick
  // the nav's list reads again on.
  const [chatPick, setChatPick] = useState<{ id: string; n: number } | null>(null);
  const [chatActive, setChatActive] = useState("");
  const [chatTick, setChatTick] = useState(0);
  // What chat wrote into one item's sheet; it goes once the PM moves off that item.
  const [sheetFill, setSheetFill] = useState<(SheetFill & { item: string }) | undefined>();
  const [repositoryOpenRequest, setRepositoryOpenRequest] = useState(0);
  const [documentSelection, setDocumentSelection] = useState<Selection>(emptySelection);
  const showReports = view === "procurement", showCosts = view === "costs", showSpecifications = view === "specifications", showProgram = view === "program";
  const showCorrespondence = view === "correspondence", showReport = view === "report";
  // A payment schedule draws from Costs and a conversation from Messages, so
  // their sections mount (hidden) while such a tab is open.
  const claimTabs = work.tabs.some(t => t.kind === "claim"), mailTabs = work.tabs.some(t => t.kind === "mail"), itemTabs = work.tabs.some(t => t.kind === "item");
  const specificationsOpened = opened.has("specifications"), costsOpened = opened.has("costs") || claimTabs, reportsOpened = opened.has("procurement"), programOpened = opened.has("program");
  const correspondenceOpened = opened.has("correspondence") || mailTabs;
  const [specificationTick, setSpecificationTick] = useState(0);
  const [invoiceTick, setInvoiceTick] = useState(0);
  // Moves on a mail event: the repository's Messages list reads again.
  const [mailTick, setMailTick] = useState(0);
  // Per document: how many times the server said its comments changed.
  const [marksTicks, setMarksTicks] = useState<Record<string, number>>({});
  // "Raise RFI from this document" on the document register: the request
  // the Register screen turns into a draft RFI.
  const [raiseRFI, setRaiseRFI] = useState<{ documentId: string; title: string; n: number } | null>(null);
  // Newest program version announced on the stream, with the
  // program it belongs to: a recreated program starts its versions again.
  const [programVersion, setProgramVersion] = useState<RemoteProgram>({ programId: "", version: 0 });
  // Bumped when the program's review or readings change (no new version).
  const [programTick, setProgramTick] = useState(0);
	const [reportTick, setReportTick] = useState(0);
	// An open report re-reads on invoice and Program events too (the project
	// report prints both); the screens behind it do not.
	const [readerTick, setReaderTick] = useState(0);
  const [notReadOnly, setNotReadOnly] = useState(false);
  const [address, setAddress] = useState("");
  const lastId = useRef(0);
  const fileInput = useRef<HTMLInputElement>(null);
  const queue = useRef<{ key: string; file: File }[]>([]);
  const active = useRef(0);
  const dragDepth = useRef(0);
  const docsRef = useRef(state.docs);
  docsRef.current = state.docs;

  // SSE is the fast path. A small list refresh recovers a lost completion
  // event without downloading images, restarting jobs or spending AI calls.
  useEffect(() => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      const before = docsRef.current;
      const waiting = Object.values(before).some(doc => doc.status === "filed" && /\.pdf$/i.test(doc.filename)
        && (!doc.visual_status || doc.visual_status === "queued" || doc.visual_status === "reading")
        && !doc.fields.some(f => f.field === "title" && (f.value || f.decided_by === "user")));
      if (waiting) {
        try {
          const list = await api.documents(projectId);
          if (!stopped) for (const doc of list.documents) {
            // Do not overwrite a correction or deletion that overtook this read.
            if (before[doc.id] && docsRef.current[doc.id] === before[doc.id]) dispatch({type: "doc", doc});
          }
        } catch { /* Retry transient failures on the next tick. */ }
      }
      if (!stopped) timer = setTimeout(poll, 3000);
    };
    timer = setTimeout(poll, 1000);
    return () => { stopped = true; clearTimeout(timer); };
  }, [projectId]);

  // Load the list, then stream from the cursor read before it.
  useEffect(() => {
    let cancelled = false;
    api
      .documents(projectId)
      .then((list) => {
        if (cancelled) return;
        lastId.current = list.cursor;
        dispatch({ type: "loaded", list });
        setCursor(list.cursor);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        if (e instanceof ApiError && e.status === 401) return onSignedOut();
        const missing = e instanceof ApiError && e.status === 404;
        dispatch({ type: "failed", missing, error: e instanceof Error ? e.message : "Couldn't load this project." });
      });
    return () => {
      cancelled = true;
    };
  }, [projectId, onSignedOut]);

  useEffect(() => {
    if (cursor === null) return;
    let es: EventSource | null = null;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let stopped = false;
    const open = () => {
      if (stopped) return;
      es = new EventSource(`/api/events?after=${lastId.current}`);
      es.onopen = () => setLive("live");
      es.onerror = () => {
        if (!es || es.readyState !== EventSource.CLOSED) {
          setLive("reconnecting");
          return;
        }
        setLive("offline");
        api.checkSession().then(
          () => {
            retry = setTimeout(open, 3000);
          },
          (e: unknown) => {
            if (e instanceof ApiError && e.status === 401) onSignedOut();
            else retry = setTimeout(open, 3000);
          },
        );
      };
      for (const kind of EVENT_KINDS) {
        es.addEventListener(kind, (msg) => {
          const ev = JSON.parse((msg as MessageEvent<string>).data) as StreamEvent;
          if (ev.id <= lastId.current) return;
          lastId.current = ev.id;
          if (ev.kind === "mail") {
            if (ev.payload?.project_id === projectId) setMailTick(n => n + 1);
            return;
          }
          if (ev.kind === "work") {
            // A work run was queued, moved or ended: the buttons and the chat
            // strip read the runs again, and the RFP reads what it wrote.
            if (ev.payload?.project_id === projectId) { runsChanged(projectId); setReportTick(n => n + 1); setChatTick(n => n + 1); }
            return;
          }
          if (ev.kind === "marks") {
            // A document's comments changed: its row's count, and its viewer if open.
            const documentId = ev.payload?.document_id;
            if (ev.payload?.project_id !== projectId || !documentId) return;
            setMarksTicks(t => ({ ...t, [documentId]: (t[documentId] ?? 0) + 1 }));
            api.document(documentId).then(d => { if (!stopped && d.project_id === projectId) dispatch({ type: "doc", doc: d }); }).catch(() => { /* A deletion can overtake it. */ });
            return;
          }
          if (ev.kind === "invoices") {
            // The project report prints claimed to date from the ledger.
            if (ev.payload?.project_id === projectId) { setInvoiceTick(n => n + 1); setReaderTick(n => n + 1); }
            return;
          }
          if (ev.kind === "program.review" || ev.kind === "program.readings") {
            const p = ev.payload as unknown as { project_id?: string } | undefined;
            if (p?.project_id === projectId) setProgramTick((n) => n + 1);
            return;
          }
          if (ev.kind === "program.changed") {
            const p = ev.payload as unknown as { project_id?: string; program_id?: string; version?: number } | undefined;
            if (p?.project_id === projectId && typeof p.version === "number") setProgramVersion((v) => newerAnnouncement(v, p.program_id ?? "", p.version as number));
            // The project report prints the Program's completion.
            if (p?.project_id === projectId) setReaderTick(n => n + 1);
            return;
          }
          if (ev.kind === "specification") {
            if (ev.payload?.project_id === projectId) setSpecificationTick(n => n + 1);
            return;
          }
		  if (ev.kind === "report" || ev.kind === "works" || ev.kind === "packages" || ev.kind === "delivery" || ev.kind === "costs" || ev.kind === "procurement") {
		    if (ev.payload?.project_id === projectId) setReportTick(n => n + 1);
		    return;
		  }
          if (ev.kind === "visual") {
            if (ev.document_id) api.document(ev.document_id).then(doc => {
              if (!stopped && doc.project_id === projectId) dispatch({type: "doc", doc});
            }).catch(() => { /* A deletion can overtake the reading. */ });
            return;
          }
          if (ev.kind === "sheets") {
            api.documents(projectId).then((list) => {
              if (!stopped) dispatch({ type: "loaded", list });
            }).catch(() => setAnnouncement("Could not refresh drawing sheets. Reload this project."));
            return;
          }
          if (ev.kind === "deleted") {
            // Another tab or person deleted it; this tab's own delete already removed it.
            if (ev.document_id) dispatch({ type: "removed", ids: [ev.document_id] });
            return;
          }
          if (ev.kind === "profile" || ev.kind === "job") {
            setProfileTick((t) => t + 1);
            if (ev.kind === "job") {
              api.documents(projectId).then((list) => {
                if (!stopped) dispatch({ type: "loaded", list });
              }).catch(() => setAnnouncement("Could not refresh document preparation status. Reload this project."));
            }
            return;
          }
          dispatch({ type: "event", ev, at: performance.now() });
          const documentId = ev.payload?.document_id ?? ev.document_id;
          const doc = docsRef.current[documentId ?? ""];
          if (!doc) {
            // Procurement and other tabs upload through the same repository.
            // Their events arrive without this component's upload response.
            if (documentId && (!ev.payload?.project_id || ev.payload.project_id === projectId)) api.document(documentId).then(d => {
              if (!stopped && d.project_id === projectId) dispatch({ type: "externalDoc", doc: d });
            }).catch(() => { /* A later deletion may already have removed it. */ });
            return;
          }
          if (ev.kind === "filing") setAnnouncement(`${doc.filename} filed.`);
          if (ev.kind === "not_filed") setAnnouncement(`${doc.filename} stored but not filed.`);
          if (ev.kind === "filing_failed") setAnnouncement(`Filing stopped for ${doc.filename}. Retry is available.`);
        });
      }
    };
    open();
    return () => {
      stopped = true;
      es?.close();
      clearTimeout(retry);
    };
  }, [cursor, onSignedOut]);

  // Clear the ink-in flag once its animation has played.
  useEffect(() => {
    const ids = Object.keys(state.landed);
    if (ids.length === 0) return;
    const t = setTimeout(() => ids.forEach((id) => dispatch({ type: "unland", id })), 900);
    return () => clearTimeout(t);
  }, [state.landed]);

  const anyPending = Object.values(state.docs).some((d) => d.status === "pending");

  // Poll every active OCR pass, including initial filing and Retry OCR, so
  // a missed completion event cannot strand a progress indicator.
  const recovering = Object.values(state.docs).filter(d => ocrStage(d)).map(d => d.id).sort().join(",");
  useEffect(() => {
    if (!recovering) return;
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    const refresh = async () => {
      await Promise.all(recovering.split(",").map(async id => {
        try { const doc = await api.document(id); if (live) dispatch({ type: "doc", doc }); }
        catch (e) { if (live && e instanceof ApiError && e.status === 401) onSignedOut(); }
      }));
      if (live) timer = setTimeout(refresh, 2000);
    };
    timer = setTimeout(refresh, 2000);
    return () => { live = false; clearTimeout(timer); };
  }, [recovering, onSignedOut]);
  useEffect(() => {
    if (!anyPending) return;
    const t = setInterval(() => setNow(Date.now()), 2000);
    return () => clearInterval(t);
  }, [anyPending]);

  const pump = useCallback(() => {
    while (active.current < UPLOAD_CONCURRENCY && queue.current.length > 0) {
      const { key, file } = queue.current.shift()!;
      active.current++;
      dispatch({ type: "uploadProgress", key, progress: 0 });
      const job = upload(projectId, file, (progress) => dispatch({ type: "uploadProgress", key, progress }));
      job.done
        .then(({ doc, created }) => {
          dispatch({ type: "uploadDone", key, doc, created, at: performance.now() });
          if (!created) setAnnouncement(`${file.name} is already in this project.`);
        })
        .catch((e: unknown) => {
          if (e instanceof ApiError && e.status === 401) onSignedOut();
          dispatch({ type: "uploadFailed", key, error: e instanceof Error ? e.message : "Upload failed." });
        })
        .finally(() => {
          active.current--;
          pump();
        });
    }
  }, [projectId, onSignedOut]);

  const addFiles = useCallback(
    (files: FileList | File[]) => {
      const list = Array.from(files);
      if (list.length === 0) return;
      const items = list.map((file) => ({ key: `upload-${crypto.randomUUID()}`, filename: file.name, file }));
      dispatch({ type: "uploadStart", items });
      for (const { key, file } of items) queue.current.push({ key, file });
      setAnnouncement(list.length === 1 ? `Uploading ${list[0].name}.` : `Uploading ${list.length} files.`);
      pump();
    },
    [pump],
  );

  // The page accepts a drop once a project is chosen. Only the repository highlights.
  function onDragEnter(e: DragEvent) {
    if (!e.dataTransfer.types.includes("Files")) return;
    e.preventDefault();
    dragDepth.current++;
    setOver(true);
  }
  function onDragOver(e: DragEvent) {
    if (!e.dataTransfer.types.includes("Files")) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
  }
  function onDragLeave() {
    dragDepth.current = Math.max(0, dragDepth.current - 1);
    if (dragDepth.current === 0) setOver(false);
  }
  function onDrop(e: DragEvent) {
    e.preventDefault();
    dragDepth.current = 0;
    setOver(false);
    addFiles(e.dataTransfer.files);
  }

  const correct = useCallback(
    async (docId: string, field: string, value: string) => {
      try {
        const doc = await api.correct(docId, field, value);
        dispatch({ type: "doc", doc });
        setAnnouncement(`Saved ${field}.`);
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) onSignedOut();
        throw e;
      }
    },
    [onSignedOut],
  );

  const retry = useCallback(
    (docId: string, missingOnly = false) => {
      dispatch({ type: "retrying", id: docId });
      return api.retry(docId, missingOnly).then(
        (doc) => { dispatch({ type: "doc", doc }); return true; },
        (e: unknown) => {
          if (e instanceof ApiError && e.status === 401) onSignedOut();
          setAnnouncement("Retry didn't start. Check your connection and try again.");
          return false;
        },
      );
    },
    [onSignedOut],
  );

  const split = useCallback(
    (docId: string) =>
      api.split(docId).then(
        (doc) => { dispatch({ type: "doc", doc }); setAnnouncement("Splitting into pages. Each page is listed as it is read."); return true; },
        (e: unknown) => {
          if (e instanceof ApiError && e.status === 401) onSignedOut();
          setAnnouncement(e instanceof ApiError && e.status === 409 ? "This document can't be split into pages." : "The split didn't start. Check your connection and try again.");
          return false;
        },
      ),
    [onSignedOut],
  );

  const setReading = useCallback(
    async (ids: string[], setting: ReadSetting) => {
      try {
        await api.setProfileReading(projectId, ids, setting);
        dispatch({ type: "reading", ids, setting });
        setProfileTick((t) => t + 1);
        const n = ids.length === 1 ? "1 document" : `${ids.length} documents`;
        setAnnouncement(setting === "read" ? `${n} will be read for the profile.` : setting === "skip" ? `${n} will not be read for the profile.` : `${n} reset to automatic.`);
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) onSignedOut();
        setAnnouncement("The reading setting wasn't saved. Check your connection and try again.");
      }
    },
    [projectId, onSignedOut],
  );

  const remove = useCallback(
    async (ids: string[]) => {
      try {
        const { deleted } = await api.deleteDocuments(projectId, ids);
        dispatch({ type: "removed", ids: deleted });
        setProfileTick((t) => t + 1);
        setAnnouncement(deleted.length === 1 ? "1 document deleted." : `${deleted.length} documents deleted.`);
        return true;
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) onSignedOut();
        setAnnouncement(e instanceof ApiError && e.status === 404 ? "Nothing was deleted: a document was already gone. The list has been refreshed." : "Nothing was deleted. Check your connection and try again.");
        if (e instanceof ApiError && e.status === 404) api.documents(projectId).then((list) => dispatch({ type: "loaded", list }), () => undefined);
        return false;
      }
    },
    [projectId, onSignedOut],
  );

  // A document with drawn comments not yet sent is never closed to make room.
  const keepTab = useCallback((t: WorkTab) => t.kind === "doc" && !!docsRef.current[t.id]?.unsent_comments, []);
  const docLabel = useCallback((id: string) => {
    const d = docsRef.current[id];
    if (!d) return "";
    const field = (name: string) => d.fields.find(f => f.field === name)?.value;
    return field("number") || d.number || field("title") || d.filename;
  }, []);
  /** Opens a document in its own tab, or shows its tab; an origin is the viewer's way back. */
  const openDoc = useCallback((id: string, origin?: DocumentOrigin) => {
    setOrigins(o => {
      if (origin) return { ...o, [id]: origin };
      if (!o[id]) return o;
      const next = { ...o };
      delete next[id];
      return next;
    });
    setWork(s => openTab(s, { kind: "doc", id, label: docLabel(id) || id, ...(origin && s.active ? { from: s.active } : {}) }, keepTab));
  }, [docLabel, keepTab]);
  const openWork = useCallback((tab: WorkTab) => setWork(s => openTab(s, tab, keepTab)), [keepTab]);

  const jump = useCallback((docId: string) => {
    openDoc(docId);
    const el = document.getElementById(`doc-${docId}`);
    if (!el) return;
    el.scrollIntoView({ block: "center", behavior: "smooth" });
    el.focus({ preventScroll: true });
    setFlash(docId);
    setTimeout(() => setFlash((f) => (f === docId ? null : f)), 1200);
  }, [openDoc]);

  const priorLabel = useCallback(
    (id: string) => {
      const d = state.docs[id];
      if (!d) return undefined;
      const number = d.fields.find((f) => f.field === "number")?.value || d.number;
      const rev = d.fields.find((f) => f.field === "revision")?.value || d.revision;
      return [number, rev].filter(Boolean).join(" · ") || d.filename;
    },
    [state.docs],
  );

  // Filed documents for the register's Read conditions and Link evidence,
  // statutory instruments first.
  const registerDocuments = useMemo(() => {
    // A document a later filing supersedes is marked, for the addendum's picker.
    const superseded = new Set(Object.values(state.docs).flatMap(d => d.supersedes_id ? [d.supersedes_id] : []));
    return Object.values(state.docs).filter(d => d.status === "filed").map(d => {
      const field = (name: string) => d.fields.find(f => f.field === name)?.value ?? "";
      // The date and discipline are the tender's Documents band's columns, as the RFP's transmittal prints them.
      const discipline = field("discipline");
      return { id: d.id, title: field("title") || d.filename, kind: field("kind"), number: field("number") || d.number || "", revision: field("revision") || d.revision || "", superseded: superseded.has(d.id),
        date: field("date"), discipline: catalog?.disciplines.find(o => o.id === discipline)?.label ?? discipline };
    }).sort((a, b) => Number(b.kind === "statutory_instrument") - Number(a.kind === "statutory_instrument") || a.title.localeCompare(b.title));
  }, [state.docs, catalog]);
  // Every stored document for the tender page, each with its filing state:
  // a tender may send a file SiteWise could not read, and lists a drawing
  // set's sheets in place of the set (tender assembly review I1).
  const tenderDocuments = useMemo(() => {
    const filed = new Map(registerDocuments.map(d => [d.id, d]));
    return Object.values(state.docs).map(d => {
      const known = filed.get(d.id);
      const title = d.fields.find(f => f.field === "title")?.value || d.filename;
      return { ...(known ?? { id: d.id, title, number: d.number || "", revision: d.revision || "" }), status: d.status, source_id: d.source_id, sheet_page: d.sheet_page };
    });
  }, [state.docs, registerDocuments]);
  const rows: RowModel[] = useMemo(
    () =>
      state.order.flatMap((key): RowModel[] => {
        const up = state.uploads[key];
        if (up) return [{ key, filename: up.filename, progress: up.progress, uploadQueued: up.queued, uploadError: up.error }];
        const doc = state.docs[key];
        if (!doc) return [];
        const since = state.pendingSince[key] ?? state.loadedAt;
        return [
          {
            key,
            filename: doc.filename,
            doc,
            duplicate: state.duplicate[key],
            interrupted: state.interrupted[key],
            stale: doc.status === "pending" && now - since > STALE_MS,
            filedInMs: state.filedIn[key],
            landed: state.landed[key],
            flash: flash === key,
          },
        ];
      }),
    [state, now, flash],
  );

  const viewingRow = rows.find(row => row.key === openDocument);
  // The origin holds while the open document is one of its own; opened any
  // other way (the panel, chat), the viewer is the documents panel's again.
  const origin = openDocument ? origins[openDocument] : undefined;
  const from = origin && openDocument && origin.ids.includes(openDocument) ? origin : null;
  // The documents panel reports the order it shows; the viewer steps through
  // it, or through the origin's own documents.
  const [documentOrder, setDocumentOrder] = useState<string[]>([]);
  const stepOrder = from ? from.ids.filter(id => state.docs[id]) : documentOrder;
  const openAt = viewingRow ? stepOrder.indexOf(viewingRow.key) : -1;
  const previousDocument = openAt > 0 ? stepOrder[openAt - 1] : undefined;
  const nextDocument = openAt >= 0 && openAt < stepOrder.length - 1 ? stepOrder[openAt + 1] : undefined;
  /** Opens a document in the viewer from somewhere other than the panel; false when it is not filed (yet). */
  const openFrom = (id: string, origin?: DocumentOrigin) => {
    if (!state.docs[id]) return false;
    openDoc(id, origin);
    return true;
  };
  /** The viewer's previous or next: another document in the same tab, its origin kept. */
  const stepDocument = (id: string) => {
    if (!openDocument) return;
    const was = openDocument;
    setOrigins(o => o[was]?.ids.includes(id) ? { ...o, [id]: o[was] } : o);
    setWork(s => replaceTab(s, tabKey({ kind: "doc", id: was }), { kind: "doc", id, label: docLabel(id) || id }));
  };

  // The right-hand panel is the documents only (owner, 25 November 2026).
  const showDocumentsPanel = useCallback(() => setRepositoryOpenRequest(n => n + 1), []);
  const showView = useCallback((asked: WorkbenchView) => {
    const next: WorkbenchView = asked === "register" ? "correspondence" : asked;
    setVisitedSinceRun((seen) => ({ ...seen, [next]: true }));
    writeLocationChoice("view", next);
    // The section tab changes and shows; the open work tabs stay.
    setWork(showSection);
    setOpened(o => o.has(next) ? o : new Set(o).add(next));
    setView(next);
  }, []);
  // Correspondence on one of its tabs; the register's list or its messages.
  const showRegisterPanel = useCallback(() => { showView("correspondence"); setCorrTab("register"); }, [showView]);
  const showMessagesPanel = useCallback(() => { showView("correspondence"); setCorrTab("messages"); }, [showView]);

  // The profile's update on the nav (docs/design/2026-11-10-run-time-feedback.md):
  // a ring on Project Profile while it reads and you are elsewhere (no count of
  // its changes: the profile marks them itself, and a count wrapped the nav
  // label onto two lines; owner, 25 Nov 2026); and on the views it affects,
  // their own counts until opened.
  const runNext = profileRun?.next ?? null;
  useEffect(() => setVisitedSinceRun({}), [runNext]);
  const navMarks: Partial<Record<WorkbenchView, ReactNode>> = {};
  const count = (n: number, words: string) => <><span className="nav-count" title={`${n} ${words}`} aria-hidden="true">{n}</span><span className="sr-only">{n} {words}</span></>;
  if (profileRun && view !== "profile") {
    if (profileRun.reading) navMarks.profile = <span title="Reading documents for the profile"><Activity /><span className="sr-only">Reading documents for the profile</span></span>;
  }
  if (runNext) {
    const mark = (v: WorkbenchView, n: number, words: string) => {
      if (n > 0 && view !== v && !visitedSinceRun[v]) navMarks[v] = count(n, words);
    };
    mark("procurement", runNext.procurement + runNext.drafts, "proposed since the profile update");
    mark("costs", runNext.costs, "cost lines proposed since the profile update");
    mark("program", runNext.program, "program changes waiting for review");
    // A payment schedule due or past due marks the Cost Plan from any
    // screen until it is served; visiting does not clear it.
    const overdue = runNext.schedules_overdue ?? 0, due = runNext.schedules_due ?? 0;
    if (overdue + due > 0 && view !== "costs") navMarks.costs = <span className="nav-count" data-alert={overdue ? "overdue" : "due"} title={overdue ? `${overdue} payment ${overdue === 1 ? "schedule" : "schedules"} past due` : `${due} payment ${due === 1 ? "schedule" : "schedules"} due soon or to check`}>{overdue + due}<span className="sr-only"> payment schedules {overdue ? "past due" : "due soon or to check"}</span></span>;
  }
  // While the profile reads, the tab says so, for a user working in another tab.
  const reading = !!profileRun?.reading, readDocs = profileRun?.read ?? 0, runDocs = profileRun?.total ?? 0;
  useEffect(() => {
    if (!reading || !state.projectName) return;
    const before = document.title;
    document.title = `Reading ${runDocs > 0 ? `${Math.min(readDocs + 1, runDocs)} of ${runDocs}` : "documents"} · ${state.projectName}`;
    return () => { document.title = before; };
  }, [reading, readDocs, runDocs, state.projectName]);
  const documentLabel = useCallback((id: string) => docsRef.current[id]?.number || docsRef.current[id]?.filename || "", []);

  // A mail event reads it again too: a reply joins its RFI's history.
  const register = useRegisterData(projectId, reportTick + mailTick, showCorrespondence || itemTabs, onSignedOut);
  // Read through a ref, so the callbacks chat registers do not change on every read.
  const registerRef = useRef(register);
  registerRef.current = register;
  const itemLabel = useCallback((id: string) => { const row = registerRef.current.rowOf(id); return row ? rowLabel(row) : ""; }, []);
  // A row drills in from Correspondence, so its breadcrumb goes back there.
  const openRegisterItem = useCallback((id: string) => {
    showView("correspondence"); setCorrTab("register");
    openWork({ kind: "item", id, label: itemLabel(id) || "Register row", back: "" });
  }, [showView, openWork, itemLabel]);
  // Chat names the project report: Report shows it.
  useProjectReportDialog(id => { showView("report"); setReportId(id); });
  // Chat's Send for an RFI opens its sheet with To, Cc and Subject filled in.
  useEffect(() => registerDialog("rfi-sheet", { open: f => {
    if (!f.rfi) return;
    const item = f.rfi;
    setSheetFill(prev => ({ n: (prev?.n ?? 0) + 1, item, to: f.to, cc: f.cc, subject: f.subject, warning: f.warning }));
    openRegisterItem(f.rfi);
  } }), [openRegisterItem]);
  // Chat's respond opens the item's sheet with the reply written in; the PM presses Record reply.
  useEffect(() => registerDialog("respond", { open: f => {
    if (!f.item) return;
    // Go marks the words drafted with their sources, and on a claim received
    // may add a proposed result for the result form (2026-12-06-drafting-with-the-model).
    // The fill belongs to its item: moving off that item's tab drops it.
    const item = f.item;
    const result = f.outcome ? { outcome: f.outcome, days_granted: f.days_granted, approved: f.approved, reasons: f.reasons, source: f.result_drafted ?? "" } : undefined;
    setSheetFill(prev => ({ n: (prev?.n ?? 0) + 1, item, reply: f.body ?? "", replyDrafted: f.drafted, result }));
    openRegisterItem(f.item);
  } }), [openRegisterItem]);
  useEffect(() => registerHost("register", showRegisterPanel), [showRegisterPanel]);
  useEffect(() => registerHost("documents", showDocumentsPanel), [showDocumentsPanel]);
  useEffect(() => registerHost("messages", showMessagesPanel), [showMessagesPanel]);
  // A sheet's breadcrumb closes its tab and goes back where it came from:
  // Correspondence's register, or the Tender sheet a query was opened from.
  const closeSheet = useCallback((id: string, back: string) => {
    setSheetFill(undefined);
    setWork(s => closeTab(s, tabKey({ kind: "item", id }), null));
    if (back) showView("procurement"); else { showView("correspondence"); setCorrTab("register"); }
  }, [showView]);
  // A tender query drills in from its package's Tender sheet, which stays
  // as it was underneath, so its breadcrumb goes back there.
  const reloadRegister = register.reload;
  const openTenderQuery = useCallback((id: string, from: string) => { openWork({ kind: "item", id, label: itemLabel(id) || "Tender query", back: from }); reloadRegister(); }, [reloadRegister, openWork, itemLabel]);
  // A message of an RFI's thread opens under its row in Correspondence's Messages.
  const openMessage = useCallback(async (id: string) => {
    showMessagesPanel();
    const messages = await whenReady(() => tableOf("messages"));
    messages?.open?.(id);
  }, [showMessagesPanel]);
  // The Tender page's Project band edits the project's own name, as the title does.
  const renameProject = useCallback(async (name: string) => { await request("PATCH", `/projects/${projectId}`, { name }); dispatch({ type: "renamed", name }); onRenamed(projectId, name); }, [projectId, onRenamed]);
  const projectFacts = useMemo(() => ({ name: state.projectName, rename: renameProject, onAddress: setAddress }), [state.projectName, renameProject]);
  const transmittal = { selectedIds: documentSelection.ids, onSelectDocuments: (ids: readonly string[]) => setDocumentSelection(selectDocumentRows(ids)),
    onShowDocuments: (ids: readonly string[]) => { setNotReadOnly(false); showDocumentsPanel(); setDocumentSelection(selectDocumentRows(ids.filter(id => state.docs[id]))); } };
  const covered = !!activeWork;
  useEffect(() => { if (sheetFill && sheetFill.item !== registerItem) setSheetFill(undefined); }, [sheetFill, registerItem]);

  // A section or a work page asks to close a tab and, with `then`, to land somewhere.
  const closeWork = useCallback((key: string, then?: ShowPlace) => {
    setWork(s => closeTab(s, key, then ? null : undefined));
    if (then === "messages") showMessagesPanel(); else if (then) showView(then);
  }, [showMessagesPanel, showView]);
  const [workHost, setWorkHost] = useState<HTMLDivElement | null>(null);
  const relabelWork = useCallback((key: string, label: string) => setWork(s => relabelTab(s, key, label)), []);
  const replaceWork = useCallback((key: string, tab: WorkTab) => setWork(s => replaceTab(s, key, tab)), []);
  const workApi = useMemo<WorkTabsApi>(() => ({ active: activeWork, host: workHost, open: openWork, replace: replaceWork, close: closeWork, relabel: relabelWork }), [activeWork, workHost, openWork, replaceWork, closeWork, relabelWork]);
  // Tabs whose record is gone close: a deleted document at once, a register
  // item once the register has been read after a reload.
  useEffect(() => {
    if (state.phase !== "ready") return;
    setWork(s => pruneTabs(s, t => t.kind === "doc" && !state.docs[t.id] && !state.uploads[t.id]));
  }, [state.phase, state.docs, state.uploads]);
  const itemsChecked = useRef(false);
  useEffect(() => {
    if (!register.view || itemsChecked.current) return;
    itemsChecked.current = true;
    setWork(s => pruneTabs(s, t => t.kind === "item" && !register.rowOf(t.id)));
  }, [register]);
  // Each tab keeps the words its record last gave it, for after a reload.
  useEffect(() => {
    for (const t of work.tabs) {
      const label = t.kind === "doc" ? docLabel(t.id) : t.kind === "item" ? itemLabel(t.id) : "";
      if (label && label !== t.label) setWork(s => relabelTab(s, tabKey(t), label));
    }
  }, [work.tabs, state.docs, register.view, docLabel, itemLabel]);
  // Alt+W closes the tab showing; Alt+[ and Alt+] move along the row.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const which = shellKey(e);
      if (!which || which === "nav" || which === "documents" || e.defaultPrevented || typingIn(e.target)) return;
      e.preventDefault();
      if (which === "close") setWork(s => s.active ? closeTab(s, s.active) : s);
      else setWork(s => stepTab(s, which === "previous" ? -1 : 1));
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  const tabRow = (
    <WorkTabRow view={view} sub={view === "costs" ? (costTab === "invoices" ? "Claims / Invoices" : costTab === "variations" ? "Variations" : undefined) : view === "correspondence" ? (corrTab === "messages" ? "Messages" : "Register") : undefined}
      tabs={work.tabs} active={work.active}
      labelOf={t => (t.kind === "doc" ? docLabel(t.id) : t.kind === "item" ? itemLabel(t.id) : "") || t.label || "Untitled"}
      dotOf={t => { const n = t.kind === "doc" ? state.docs[t.id]?.unsent_comments ?? 0 : 0; return n ? `${n} ${n === 1 ? "comment" : "comments"} not sent` : undefined; }}
      onSection={() => setWork(showSection)} onShow={key => setWork(s => showTab(s, key))} onClose={key => setWork(s => closeTab(s, key))} />
  );

  const nav = (
    <LeftNav projects={projects} currentId={projectId} navigate={navigate} view={view} onView={showView} marks={navMarks}
      chats={<ChatThreads projectId={projectId} active={chatActive} tick={chatTick} onPick={id => setChatPick(p => ({ id, n: (p?.n ?? 0) + 1 }))} />} />
  );
  const documentsList = (
    <Register
      onRaiseRFI={(documentId, title) => { setRaiseRFI(r => ({ documentId, title, n: (r?.n ?? 0) + 1 })); showRegisterPanel(); }}
      rows={rows}
      selection={documentSelection}
      onSelectionChange={setDocumentSelection}
      catalog={catalog}
      live={live}
      onCorrect={correct}
      onAddFiles={() => fileInput.current?.click()}
      onSetReading={setReading}
      notReadOnly={notReadOnly}
      onClearFilter={() => setNotReadOnly(false)}
      onDelete={remove}
      onSplit={split}
      fileOver={over}
      openKey={openDocument}
      onOpen={key => { if (key) openDoc(key); else setWork(showSection); }}
      onOrder={setDocumentOrder}
    />
  );
  // The right-hand panel: the documents only (owner, 25 November 2026).
  const repository = <div className="mail-repository">{documentsList}</div>;

  if (state.phase === "loading") {
    return (
      <CockpitFrame nav={nav} title="Opening project…" subtitle="Site address TBC" repository={<p className="reg-empty"><Pending delayed>Opening documents…</Pending></p>}>
        <p className="drop-sub"><Pending delayed>Opening project…</Pending></p>
      </CockpitFrame>
    );
  }
  if (state.phase === "missing") {
    return (
      <CockpitFrame nav={nav} title="Project" subtitle="This project isn't available." repository={repository}>
        <div className="empty">
          <strong>This project isn't available.</strong>
          It may belong to another organisation, or the link is wrong.
          <p style={{ marginTop: 14 }}>
            <button type="button" className="btn" onClick={onHome}>
              Back to projects
            </button>
          </p>
        </div>
      </CockpitFrame>
    );
  }
  if (state.phase === "error") {
    return (
      <CockpitFrame nav={nav} title={state.projectName || "Project"} subtitle={address || "Site address TBC"} repository={repository}>
        <div className="banner" role="alert">
          {state.error}
          <button type="button" className="btn btn-small" onClick={() => location.reload()}>
            Try again
          </button>
        </div>
      </CockpitFrame>
    );
  }

  // Chat sees the tab showing: a payment schedule is the Cost Plan's, a
  // conversation Correspondence's; a document or register item is sent by id.
  const chatView: WorkbenchView = activeWork?.kind === "claim" ? "costs" : activeWork?.kind === "mail" ? "correspondence" : view;
  return (
    <WorkTabsContext.Provider value={workApi}>
    <CockpitFrame
      nav={nav}
      tabs={tabRow}
      actionSurface={viewingRow ? "document" : registerItem ? "register" : chatView === "register" ? "correspondence" : chatView}
      onRename={renameProject}
      title={state.projectName}
      subtitle={address || "Site address TBC"}
      repository={repository}
      repositoryOpenRequest={repositoryOpenRequest}
      wideWorkspace={!viewingRow && view !== "profile"}
      profileFeedbackRef={setProfileFeedbackTarget}
      showProfileFeedback={!covered && view === "profile"}
      chat={<Suspense fallback={null}><Chat projectId={projectId} pick={chatPick} onConversation={id => { setChatActive(id); setChatTick(t => t + 1); }} view={chatView} openDocument={viewingRow?.doc?.id ?? null} openRegister={!viewingRow ? registerItem : null} onShow={showView} onShowRegister={showRegisterPanel} onShowDocuments={() => { setNotReadOnly(false); showDocumentsPanel(); }} onShowMessages={showMessagesPanel} onOpenDocument={id => { if (state.docs[id]) openDoc(id); }} /></Suspense>}
      onDragEnter={onDragEnter}
      onDragOverCapture={e => { if ((e.target as HTMLElement).closest("[data-proposal-drop]")) { dragDepth.current = 0; setOver(false); } }}
      onDropCapture={() => { dragDepth.current = 0; setOver(false); }}
      onDragEndCapture={() => { dragDepth.current = 0; setOver(false); }}
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
    >
      <section className="profile-col" aria-label="Project profile" hidden={covered || view !== "profile"}>
        <Profile projectId={projectId} tick={profileTick} workTick={reportTick} onJump={jump} onSignedOut={onSignedOut} onShowNotRead={() => setNotReadOnly(true)} onIdentity={setAddress} feedbackTarget={profileFeedbackTarget}
          documentLabel={documentLabel} onRunState={setProfileRun} onOpenView={showView} />
      </section>
      {costsOpened && <div className="project-reports" hidden={covered || !showCosts}><Costs projectId={projectId} tick={profileTick + reportTick} invoiceTick={invoiceTick + mailTick} onSignedOut={onSignedOut} onTab={setCostTab} /></div>}
      {specificationsOpened && <div className="project-reports" hidden={covered || !showSpecifications}><Specifications projectId={projectId} tick={specificationTick+profileTick+reportTick} documents={Object.values(state.docs)} onSignedOut={onSignedOut} onOpenProfile={()=>showView("profile")} /></div>}
      {programOpened && <div className="project-reports" hidden={covered || !showProgram}><Program projectId={projectId} remoteVersion={programVersion} remoteTick={programTick} onProfileChanged={() => setProfileTick((t) => t + 1)} active={showProgram && !covered} onSignedOut={onSignedOut} /></div>}
      {reportsOpened && <div className="project-reports" hidden={covered || !showReports}><Procurement transmittal={transmittal} documents={tenderDocuments} project={projectFacts} projectId={projectId} tick={profileTick + reportTick} onSignedOut={onSignedOut} onOpenCostPlan={() => showView("costs")} onOpenProfile={() => showView("profile")} onOpenDocument={id => { if (!state.docs[id]) return false; openDoc(id); return true; }} onOpenQuery={openTenderQuery} /></div>}
      {correspondenceOpened && <div className="project-reports" hidden={covered || !showCorrespondence}><Correspondence tab={corrTab} onTab={setCorrTab} shown={showCorrespondence && !covered}
        data={register} projectId={projectId} mailTick={mailTick} mail={mail} onMail={setMail} raise={raiseRFI} onOpenRow={openRegisterItem} onShowView={showView} documents={registerDocuments}
        onOpenDocument={openFrom} /></div>}
      {opened.has("report") && <div className="project-reports" hidden={covered || !showReport}><ProjectReport projectId={projectId} reportId={reportId} onReport={setReportId} tick={reportTick + readerTick} onSignedOut={onSignedOut} /></div>}
      {/* The work tab showing: a register item or a document drawn here; a
          payment schedule or a conversation drawn into the host by its section. */}
      <div className="project-reports work-host" ref={setWorkHost} hidden={!activeWork || activeWork.kind === "doc" || activeWork.kind === "item"} />
      {registerItem && <div className="project-reports"><RegisterSheet key={registerItem} data={register} id={registerItem} projectId={projectId} backTo={registerBack || "Correspondence"} onClose={() => closeSheet(registerItem, registerBack)}
        onOpenDocument={id => { const row = register.rowOf(registerItem), item = registerItem, back = registerBack; openFrom(id, { trail: back || "Correspondence", here: row ? rowLabel(row) : "Register row", ids: [id], onTrail: () => closeSheet(item, back) }); }}
        documents={registerDocuments} transmittal={transmittal} onOpenMessage={id => void openMessage(id)}
        onSent={() => setMailTick(n => n + 1)} fill={sheetFill?.item === registerItem ? sheetFill : undefined} /></div>}
      {viewingRow && <DocumentWorkspace key={viewingRow.key} row={viewingRow} catalog={catalog} priorLabel={priorLabel} onCorrect={correct} onRetry={retry} onSplit={split} onJump={jump} onDismiss={key => dispatch({ type: "dismiss", key })} marksTick={marksTicks[viewingRow.doc?.id ?? ""] ?? 0} onOpenMessage={id => void openMessage(id)}
        earlier={earlierRevision(viewingRow.doc, state.docs)} earlierTick={marksTicks[viewingRow.doc?.supersedes_id ?? ""] ?? 0} onOpenDocument={id => { if (state.docs[id]) openDoc(id); }} from={from ?? undefined} onClose={() => {
        // Its tab closes: back to the sheet or conversation it came from, else the tab to its left.
        const key = tabKey({ kind: "doc", id: viewingRow.key });
        setWork(s => closeTab(s, key, s.tabs.find(t => tabKey(t) === key)?.from));
        // Back where it was opened: the message or the row it came from, else its line in the panel.
        const back = from?.returnTo ? document.getElementById(from.returnTo) : null;
        if (back) requestAnimationFrame(() => back.scrollIntoView({ block: "nearest" }));
        else document.querySelector<HTMLElement>(`#doc-${viewingRow.doc?.id} .reg-line`)?.focus({ preventScroll: true });
      }}
        onPrevious={previousDocument ? () => stepDocument(previousDocument) : undefined}
        onNext={nextDocument ? () => stepDocument(nextDocument) : undefined} />}
      <ShareHost projectId={projectId} />
      <SendHost projectId={projectId} projectName={state.projectName || "Project"} onSent={() => setMailTick(n => n + 1)}
        documentOf={id => { const d = state.docs[id]; return d ? { id, name: d.fields.find(f => f.field === "title")?.value || d.filename, comments: d.unsent_comments } : undefined; }} />
      <input
        ref={fileInput}
        type="file"
        multiple
        accept={ACCEPT}
        hidden
        data-testid="file-input"
        onChange={(e) => {
          if (e.target.files) addFiles(e.target.files);
          e.target.value = "";
        }}
      />
      <p className="sr-only" aria-live="polite">
        {announcement}
      </p>
    </CockpitFrame>
    </WorkTabsContext.Provider>
  );
}
