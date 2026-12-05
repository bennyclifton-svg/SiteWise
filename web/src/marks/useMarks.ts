// One document's marks while its viewer is open. Every change shows at once
// and saves at once; changes to one mark go to the server in order, each
// under the version the one before it returned. A save that fails leaves
// the mark where it is, marked not saved, with a retry. Undo and redo cover
// this viewing only.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ApiError } from "../api";
import type { Shape } from "./geometry";
import { emptyHistory, forget, record, redo as redoStep, undo as undoStep, type Change, type Content, type History } from "./history";
import { contentOf, fromServer, isSent, marksApi, nextNumber, type Mark, type ServerMark } from "./record";

export interface MarksStore {
  marks: Mark[];
  /** Where the document came from, as Send comments… fills To ("" when unknown). */
  replyTo: string;
  status: "loading" | "ready" | "failed";
  canUndo: boolean;
  canRedo: boolean;
  /** The number a comment made now will most likely show. */
  nextNumber: number;
  create: (content: Content) => string;
  /** Saves new content; `before` is what undo goes back to when it is not the
   * mark as it shows (a drag shows its moves before it saves). */
  update: (key: string, content: Content, before?: Content) => void;
  /** Shows a shape without saving it, while it is dragged. */
  preview: (key: string, shape: Shape) => void;
  remove: (key: string) => void;
  /** Closes a sent comment, or reopens it. Not in undo: the tick undoes itself. */
  close: (key: string, closed: boolean) => void;
  retry: (key: string) => void;
  undo: () => void;
  redo: () => void;
  reload: () => void;
}

let made = 0;
const newKey = () => `new-${Date.now().toString(36)}-${(made++).toString(36)}`;

/** A refusal that means another tab or person changed the mark: the
 * server's copy stands and this change is not retried. */
const superseded = (e: unknown) => e instanceof ApiError && (e.status === 409 || e.status === 404);
const words = (e: unknown) => (e instanceof ApiError && e.status !== 0 && e.status < 500 ? e.message : "");

export function useMarks(projectId: string, documentId: string | null, tick: number, onNotice: (text: string) => void): MarksStore {
  const [marks, setMarksState] = useState<Mark[]>([]);
  const [status, setStatus] = useState<MarksStore["status"]>("loading");
  const [replyTo, setReplyTo] = useState("");
  const [history, setHistory] = useState<History>(emptyHistory);
  const marksRef = useRef<Mark[]>([]);
  const historyRef = useRef<History>(emptyHistory);
  const highest = useRef(0);
  // Saves waiting or running, per mark and in all.
  const chains = useRef(new Map<string, Promise<void>>());
  const pending = useRef(new Map<string, number>());
  const inFlight = useRef(0);
  const reloadAfter = useRef(false);
  // Each mark's id and version on the server, kept after it leaves the
  // screen so a delete behind a save uses the version that save returned.
  const server = useRef(new Map<string, { id: string; version: number }>());
  const retries = useRef(new Map<string, () => void>());
  const live = useRef(true);
  const noticeRef = useRef(onNotice);
  noticeRef.current = onNotice;

  const setMarks = useCallback((next: Mark[] | ((now: Mark[]) => Mark[])) => {
    marksRef.current = typeof next === "function" ? next(marksRef.current) : next;
    for (const m of marksRef.current) if (m.number && m.number > highest.current) highest.current = m.number;
    setMarksState(marksRef.current);
  }, []);
  const setHist = useCallback((h: History) => { historyRef.current = h; setHistory(h); }, []);
  const patch = useCallback((key: string, change: Partial<Mark>) => setMarks(now => now.map(m => m.key === key ? { ...m, ...change } : m)), [setMarks]);
  const get = (key: string) => marksRef.current.find(m => m.key === key);

  // The server's list, laid over what is on screen: a mark not yet saved,
  // or one whose save failed, keeps its local state.
  const merge = useCallback((list: ServerMark[]) => {
    const local = marksRef.current;
    const byId = new Map(local.filter(m => m.id).map(m => [m.id!, m]));
    const next: Mark[] = list.map(s => {
      const mine = byId.get(s.id);
      if (mine?.state === "failed") return mine;
      const key = mine?.key ?? s.id;
      server.current.set(key, { id: s.id, version: s.version });
      return fromServer(s, key);
    });
    const onServer = new Set(list.map(s => s.id));
    for (const m of local) if (!m.id) next.push(m);
    // A mark removed elsewhere leaves this tab's undo too.
    let h = historyRef.current;
    for (const m of local) if (m.id && !onServer.has(m.id) && m.state !== "failed") h = forget(h, m.key);
    if (h !== historyRef.current) setHist(h);
    setMarks(next);
  }, [setMarks, setHist]);

  const load = useCallback(async () => {
    if (!documentId) return;
    try {
      const read = await marksApi.list(projectId, documentId);
      if (live.current) setReplyTo(read.reply_to ?? "");
      // A save that started meanwhile reads again when it is done.
      if (!live.current || inFlight.current > 0) { reloadAfter.current = true; return; }
      merge(read.marks);
      setStatus("ready");
    } catch {
      if (live.current && marksRef.current.length === 0) setStatus("failed");
    }
  }, [projectId, documentId, merge]);

  const reload = useCallback(() => {
    if (inFlight.current > 0) { reloadAfter.current = true; return; }
    void load();
  }, [load]);

  useEffect(() => {
    live.current = true;
    void load();
    return () => { live.current = false; };
  }, [load]);
  // Another tab, chat or a send changed this document's marks.
  const seenTick = useRef(tick);
  useEffect(() => {
    if (tick === seenTick.current) return;
    seenTick.current = tick;
    reload();
  }, [tick, reload]);

  /** Runs a save after the ones before it on the same mark. A mark shows
   * saved once the last of its saves has gone through. */
  const enqueue = useCallback((key: string, task: () => Promise<void>, onFail: (e: unknown) => void) => {
    inFlight.current++;
    pending.current.set(key, (pending.current.get(key) ?? 0) + 1);
    const run = (chains.current.get(key) ?? Promise.resolve())
      .then(task)
      .then(() => {
        const m = get(key);
        if (live.current && m?.id && m.state === "saving" && pending.current.get(key) === 1) {
          patch(key, { state: "saved", failedDelete: false });
          retries.current.delete(key);
        }
      }, e => { if (live.current) onFail(e); })
      .finally(() => {
        inFlight.current--;
        const left = (pending.current.get(key) ?? 1) - 1;
        if (left > 0) pending.current.set(key, left); else pending.current.delete(key);
        if (chains.current.get(key) === run) chains.current.delete(key);
        if (inFlight.current === 0 && reloadAfter.current && live.current) { reloadAfter.current = false; void load(); }
      });
    chains.current.set(key, run);
  }, [load, patch]);

  const failed = useCallback((key: string, e: unknown, again: () => void, deleting = false) => {
    if (superseded(e)) {
      // Changed, sent or removed elsewhere: show the record as it is, and
      // leave this mark out of undo.
      setHist(forget(historyRef.current, key));
      retries.current.delete(key);
      if (get(key)?.state !== "saved") patch(key, { state: "saved" });
      noticeRef.current(words(e) || "That comment changed elsewhere. It now shows as it was saved.");
      reloadAfter.current = true;
      return;
    }
    retries.current.set(key, again);
    patch(key, { state: "failed", failedDelete: deleting });
    noticeRef.current("Not saved. Use Retry on the comment.");
  }, [patch, setHist]);

  // ---------- The three writes, none of which touches history ----------

  const sendCreate = useCallback((key: string, content: Content) => {
    if (!documentId) return;
    const shown: Mark = { ...content, key, id: undefined, version: 0, createdAt: new Date().toISOString(), state: "saving",
      number: content.body.trim() ? nextNumber(marksRef.current, highest.current) : null };
    server.current.delete(key);
    setMarks(list => list.some(m => m.key === key) ? list.map(m => m.key === key ? shown : m) : [...list, shown]);
    const task = async () => {
      const latest = get(key);
      if (!latest) return;
      const saved = await marksApi.create(projectId, documentId, contentOf(latest));
      server.current.set(key, { id: saved.id, version: saved.version });
      if (!get(key)) {
        // Removed while it was on its way: remove it from the server too.
        await marksApi.remove(projectId, documentId, saved.id, saved.version).catch(() => undefined);
        server.current.delete(key);
        return;
      }
      patch(key, { id: saved.id, version: saved.version, number: saved.number, createdAt: saved.created_at });
    };
    const attempt = () => { patch(key, { state: "saving" }); enqueue(key, task, e => failed(key, e, attempt)); };
    enqueue(key, task, e => failed(key, e, attempt));
  }, [documentId, projectId, enqueue, failed, patch, setMarks]);

  const sendUpdate = useCallback((key: string, content: Content) => {
    if (!documentId) return;
    // A mark whose create failed keeps its Retry, which sends this content too.
    if (get(key)?.state === "failed" && !server.current.has(key)) { patch(key, content); return; }
    patch(key, { ...content, state: "saving" });
    const task = async () => {
      const m = get(key);
      const at = server.current.get(key);
      // Not on the server yet: its create carries the newest content.
      if (!m || !at) return;
      const saved = isSent(m)
        ? await marksApi.flag(projectId, documentId, at.id, at.version, m.report)
        : await marksApi.edit(projectId, documentId, at.id, at.version, contentOf(m));
      server.current.set(key, { id: saved.id, version: saved.version });
      patch(key, { version: saved.version, number: saved.number });
    };
    const attempt = () => { patch(key, { state: "saving" }); enqueue(key, task, e => failed(key, e, attempt)); };
    enqueue(key, task, e => failed(key, e, attempt));
  }, [documentId, projectId, enqueue, failed, patch]);

  const sendDelete = useCallback((key: string) => {
    if (!documentId) return;
    const gone = get(key);
    if (!gone) return;
    setMarks(list => list.filter(m => m.key !== key));
    retries.current.delete(key);
    const task = async () => {
      // A mark whose create never reached the server has nothing to remove.
      const at = server.current.get(key);
      if (!at) return;
      await marksApi.remove(projectId, documentId, at.id, at.version);
      server.current.delete(key);
    };
    const putBack = (e: unknown) => {
      if (!superseded(e)) setMarks(list => list.some(m => m.key === key) ? list : [...list, { ...gone, state: "failed", failedDelete: true }]);
      failed(key, e, attempt, true);
    };
    const attempt = () => { setMarks(list => list.filter(m => m.key !== key)); enqueue(key, task, putBack); };
    enqueue(key, task, putBack);
  }, [documentId, projectId, enqueue, failed, setMarks]);

  const run = useCallback((change: Change) => {
    if (change.type === "create") sendCreate(change.key, change.content);
    else if (change.type === "delete") sendDelete(change.key);
    else sendUpdate(change.key, change.content);
  }, [sendCreate, sendDelete, sendUpdate]);

  // ---------- What the screen calls ----------

  const create = useCallback((content: Content) => {
    const key = newKey();
    sendCreate(key, content);
    setHist(record(historyRef.current, { type: "create", key, after: content }));
    return key;
  }, [sendCreate, setHist]);

  const update = useCallback((key: string, content: Content, before?: Content) => {
    const m = get(key);
    if (!m) return;
    const was = before ?? contentOf(m);
    sendUpdate(key, content);
    setHist(record(historyRef.current, { type: "update", key, before: was, after: content }));
  }, [sendUpdate, setHist]);

  const preview = useCallback((key: string, shape: Shape) => patch(key, { shape }), [patch]);

  const remove = useCallback((key: string) => {
    const m = get(key);
    if (!m || isSent(m)) return;
    sendDelete(key);
    setHist(record(historyRef.current, { type: "delete", key, before: contentOf(m) }));
  }, [sendDelete, setHist]);

  const close = useCallback((key: string, closed: boolean) => {
    const m = get(key);
    if (!documentId || !m || !isSent(m)) return;
    patch(key, { closedAt: closed ? new Date().toISOString() : undefined, state: "saving" });
    const task = async () => {
      const at = server.current.get(key);
      if (!at) return;
      const saved = await marksApi.close(projectId, documentId, at.id, at.version, closed);
      server.current.set(key, { id: saved.id, version: saved.version });
      patch(key, { version: saved.version, closedAt: saved.closed_at });
    };
    const attempt = () => { patch(key, { state: "saving" }); enqueue(key, task, e => failed(key, e, attempt)); };
    enqueue(key, task, e => failed(key, e, attempt));
  }, [documentId, projectId, enqueue, failed, patch]);

  const retry = useCallback((key: string) => { retries.current.get(key)?.(); }, []);

  // A step about a mark that has since been sent is dropped, not run.
  const step = useCallback((pick: (h: History) => [History, Change | null]) => {
    let [h, change] = pick(historyRef.current);
    while (change && change.type !== "create" && get(change.key) && isSent(get(change.key)!)) {
      h = forget(h, change.key);
      [h, change] = pick(h);
    }
    setHist(h);
    if (change) run(change);
  }, [run, setHist]);
  const undo = useCallback(() => step(undoStep), [step]);
  const redo = useCallback(() => step(redoStep), [step]);

  return useMemo(() => ({
    marks, replyTo, status, canUndo: history.done.length > 0, canRedo: history.undone.length > 0,
    nextNumber: nextNumber(marks, highest.current), create, update, preview, remove, close, retry, undo, redo, reload,
  }), [marks, replyTo, status, history, create, update, preview, remove, close, retry, undo, redo, reload]);
}
