import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import type { GuideQuestion } from "../types";
import { apply, failed, idle, type Answer } from "./answer";

/**
 * One answer at a time: a new question replaces the old one, whose late events
 * are ignored. The promise resolves with the final answer, or null if replaced.
 * An answer that is there stays until a new one is finished.
 */
export function useAnswer(api: Api) {
  const [answer, setAnswer] = useState<Answer>(idle);
  const current = useRef<AbortController | null>(null);
  /** The last finished answer, and the question that is asked now. */
  const before = useRef<Answer | null>(null);
  const last = useRef<GuideQuestion | null>(null);

  /** The guide may go on, and then its answer is there when it is asked for again. */
  const stop = useCallback(() => {
    current.current?.abort();
    current.current = null;
    setAnswer((a) => (a.state === "running" ? (before.current ?? idle) : a)); // half an answer would look like a whole one
  }, []);

  const ask = useCallback(
    async (q: GuideQuestion): Promise<Answer | null> => {
      current.current?.abort();
      const ctl = new AbortController();
      current.current = ctl;
      last.current = q;
      if (q.cachedOnly) before.current = null;
      let a: Answer = q.cachedOnly ? idle : { ...idle, state: "running", hints: before.current?.hints ?? [] };
      const set = (next: Answer) => {
        a = next.state === "error" ? failed(next, before.current) : next;
        if (current.current !== ctl) return;
        if (a.state === "done") before.current = a;
        setAnswer(a);
      };
      set(a);
      try {
        await api.ask(q, (e) => set(apply(a, e)), ctl.signal);
        if (a.state === "running") set(apply(a, { kind: "error", text: "the answer was cut off" }));
      } catch (e) {
        if (ctl.signal.aborted) return null;
        set(apply(a, { kind: "error", text: String((e as Error).message ?? e) }));
      }
      return current.current === ctl ? a : null;
    },
    [api],
  );
  /** Asks the last question again. */
  const retry = useCallback(() => void (last.current && ask(last.current)), [ask]);

  useEffect(() => () => current.current?.abort(), []);
  return { answer, ask, stop, retry };
}
