import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { apply, idle, type Answer } from "./answer";
import { answered, questionOf, restoreThreads, type Thread } from "./threads";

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
      api.setThread(t).catch(() => {}); // it stays until the page is closed
    },
    [api, keep],
  );

  const get = useCallback((id: string) => all.current.find((t) => t.id === id), []);

  /** Gets the next answer of a thread; changed is the thread with the question in it. */
  const ask = useCallback(
    async (changed: Thread, again = false) => {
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
        await api.ask({ ...questionOf(changed), again }, (e) => set(apply(a, e)), ctl.signal);
        if (a.state === "running") set({ ...a, state: "error", tool: null, problem: "failed", detail: "the answer was cut off" });
      } catch (e) {
        if (ctl.signal.aborted) return;
        set({ ...a, state: "error", tool: null, problem: "failed", detail: String((e as Error).message ?? e) });
      }
      if (running.current.get(id) !== ctl) return;
      running.current.delete(id);
      const now = get(id);
      if (a.state !== "done" || !now) return; // a problem stays on the screen
      save(answered(now, a.text, Date.now(), a.cost));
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
      if (t && partial) save(answered(t, partial + " …", Date.now()));
    },
    [get, save, setAnswer],
  );

  const remove = useCallback(
    (id: string) => {
      running.current.get(id)?.abort();
      running.current.delete(id);
      setAnswer(id, null);
      keep(all.current.filter((t) => t.id !== id));
      api.deleteThread(id).catch(() => {});
    },
    [api, keep, setAnswer],
  );

  return { threads, live, save, ask, stop, remove };
}
