import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import type { GuideQuestion } from "../types";
import { apply, idle, type Answer } from "./answer";

/**
 * One answer at a time: a new question replaces the old one, whose late events
 * are ignored. The promise resolves with the final answer, or null if replaced.
 */
export function useAnswer(api: Api) {
  const [answer, setAnswer] = useState<Answer>(idle);
  const current = useRef<AbortController | null>(null);

  const stop = useCallback(() => {
    current.current?.abort();
    current.current = null;
    setAnswer((a) => (a.state === "running" ? { ...a, state: a.text ? "done" : "idle", tool: null } : a));
  }, []);

  const ask = useCallback(
    async (q: GuideQuestion): Promise<Answer | null> => {
      current.current?.abort();
      const ctl = new AbortController();
      current.current = ctl;
      let a: Answer = q.cachedOnly ? idle : { ...idle, state: "running" };
      setAnswer(a);
      const set = (next: Answer) => {
        a = next;
        if (current.current === ctl) setAnswer(next);
      };
      try {
        await api.ask(q, (e) => set(apply(a, e)), ctl.signal);
        if (a.state === "running") set({ ...a, state: "error", problem: "failed", detail: "the answer was cut off" });
      } catch (e) {
        if (ctl.signal.aborted) return null;
        set({ ...a, state: "error", tool: null, problem: "failed", detail: String((e as Error).message ?? e) });
      }
      return current.current === ctl ? a : null;
    },
    [api],
  );

  useEffect(() => () => current.current?.abort(), []);
  return { answer, ask, stop };
}
