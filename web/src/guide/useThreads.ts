import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import type { GuideEvent } from "../types";
import { apply, idle, type Answer } from "./answer";
import { setUnsent } from "./unsent";
import { answered, pending, questionOf, restoreThreads, type Thread } from "./threads";

/** The conversations of the review, kept by the server, and the answers on their way. */
export function useThreads(api: Api) {
  const [threads, setThreads] = useState<Thread[]>([]);
  const [live, setLive] = useState<Record<string, Answer>>({});
  const all = useRef(threads);
  const running = useRef(new Map<string, AbortController>());

  const keep = useCallback((next: Thread[]) => {
    all.current = next;
    setThreads(next);
  }, []);
  /** One after the other: an answer that comes at once must not be saved before its question. */
  const saving = useRef<Promise<unknown>>(Promise.resolve());
  const inTurn = useCallback((save: () => Promise<unknown>) => {
    saving.current = saving.current.then(save).catch(() => {}); // it stays until the page is closed
  }, []);
  const setAnswer = useCallback((id: string, a: Answer | null) => setLive(({ [id]: _, ...rest }) => (a ? { ...rest, [id]: a } : rest)), []);

  useEffect(() => {
    api.threads().then(
      (saved) => {
        const mine = new Set(all.current.map((t) => t.id)); // started before the saved ones came
        keep([...restoreThreads(saved).filter((t) => !mine.has(t.id)), ...all.current]);
      },
      () => {}, // the guide works without them
    );
    const r = running.current;
    return () => r.forEach((c) => c.abort());
  }, [api, keep]);

  /** Adds or replaces a thread and saves it. */
  const save = useCallback(
    (t: Thread) => {
      const i = all.current.findIndex((x) => x.id === t.id);
      keep(i < 0 ? [...all.current, t] : all.current.map((x) => (x.id === t.id ? t : x)));
      inTurn(() => api.setThread(t));
    },
    [api, keep, inTurn],
  );

  const get = useCallback((id: string) => all.current.find((t) => t.id === id), []);

  /**
   * Gets the next answer of a thread; changed is the thread with the question in it. refreshed is
   * the commit an explanation is made anew for: it replaces the one that is there, once it is finished.
   */
  const ask = useCallback(
    async (changed: Thread, refreshed?: string) => {
      const { id } = changed;
      running.current.get(id)?.abort();
      const ctl = new AbortController();
      running.current.set(id, ctl);
      save(changed);
      let a: Answer = { ...idle, state: "running" };
      const set = (next: Answer) => {
        a = next;
        if (running.current.get(id) === ctl) setAnswer(id, next);
      };
      set(a);
      try {
        const on = (e: GuideEvent) => {
          const t = get(id);
          if (e.leftOut && t && running.current.get(id) === ctl) save({ ...t, leftOut: e.leftOut });
          set(apply(a, e));
        };
        await api.ask({ ...questionOf(refreshed ? { ...changed, messages: [] } : changed), again: !!refreshed }, on, ctl.signal);
        if (a.state === "running") set(apply(a, { kind: "error", text: "the answer was cut off" }));
      } catch (e) {
        if (ctl.signal.aborted) return;
        set(apply(a, { kind: "error", text: String((e as Error).message ?? e) }));
      }
      if (running.current.get(id) !== ctl) return;
      running.current.delete(id);
      const now = get(id);
      if (refreshed && a.state === "error") setAnswer(id, { ...a, text: "" }); // the old one is there
      if (a.state !== "done" || !now) return; // a problem stays on the screen
      save(answered(refreshed ? { ...now, head: refreshed, messages: [] } : now, a.text, Date.now(), a.cost));
      setAnswer(id, null);
    },
    [api, get, save, setAnswer],
  );

  const stop = useCallback(
    (id: string, partial: string) => {
      running.current.get(id)?.abort();
      running.current.delete(id);
      setAnswer(id, null);
      const t = get(id);
      if (t && pending(t) && partial.trim()) save(answered(t, partial.trimEnd() + " …", Date.now()));
    },
    [get, save, setAnswer],
  );

  const remove = useCallback(
    (id: string) => {
      running.current.get(id)?.abort();
      running.current.delete(id);
      setAnswer(id, null);
      keep(all.current.filter((t) => t.id !== id));
      setUnsent(id, "");
      inTurn(() => api.deleteThread(id));
    },
    [api, keep, inTurn, setAnswer],
  );

  return { threads, live, save, ask, stop, remove };
}
