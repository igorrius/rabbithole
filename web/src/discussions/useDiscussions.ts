import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Api } from "../api";
import { advice } from "../guide/answer";
import type { Discussion } from "../types";
import { fromOthers } from "./discussions";

export interface Discussions {
  /** Whether there is a merge request to ask about. */
  on: boolean;
  /** Without those that only repeat a comment of the reviewer. */
  list: Discussion[];
  /** Those that began with a comment of this review, by its ID. */
  ofComment: ReadonlyMap<number, Discussion>;
  /** Why they could not be read, or "". */
  problem: string;
  busy: boolean;
  refresh: () => Promise<void>;
  /** Asks the guide which ones are dealt with. */
  check: () => void;
  checking: boolean;
  /** Why the guide has no answer, or "". */
  checkProblem: string;
  /** Both change the merge request itself; they fail with the reason. */
  resolve: (d: Discussion, resolved: boolean) => Promise<void>;
  reply: (d: Discussion, body: string) => Promise<void>;
}

/** Coming back to the page asks again, but not more often than this. */
const OLD = 5 * 60_000;

/**
 * What people have written in the merge request. Nothing waits for it. onSettled: comments of
 * the review have followed their discussions.
 */
export function useDiscussions(api: Api, onSettled: () => void): Discussions {
  const [state, setState] = useState({ on: false, all: [] as Discussion[], problem: "" });
  const [busy, setBusy] = useState(false);
  const asked = useRef(0);
  const asking = useRef<Promise<void> | null>(null);
  const read = useCallback(async () => {
    asked.current = Date.now();
    setBusy(true);
    try {
      const r = await api.discussions();
      // After a failure the ones that are known stay.
      setState((s) => ({ on: !r.off, all: r.problem ? s.all : r.discussions, problem: r.problem ?? "" }));
      if (r.settled) onSettled();
    } catch (e) {
      setState((s) => ({ ...s, problem: String((e as Error).message ?? e) }));
    }
    setBusy(false);
  }, [api, onSettled]);
  /** An answer on its way may be older than what has just been changed, so it is asked again after it. */
  const refresh = useCallback((): Promise<void> => {
    const mine: Promise<void> = (asking.current ?? Promise.resolve()).then(read).finally(() => {
      if (asking.current === mine) asking.current = null;
    });
    asking.current = mine;
    return mine;
  }, [read]);
  useEffect(() => void refresh(), [refresh]);
  useEffect(() => {
    if (!state.on) return;
    const back = () => {
      if (document.visibilityState === "visible" && Date.now() - asked.current > OLD) void refresh();
    };
    window.addEventListener("focus", back);
    document.addEventListener("visibilitychange", back);
    return () => {
      window.removeEventListener("focus", back);
      document.removeEventListener("visibilitychange", back);
    };
  }, [state.on, refresh]);

  const [checking, setChecking] = useState(false);
  const [checkProblem, setCheckProblem] = useState("");
  const check = useCallback(async () => {
    setChecking(true);
    setCheckProblem("");
    try {
      const r = await api.checkDiscussions();
      if (r.problem) {
        const help = advice(r.problem, r.detail ?? "");
        setCheckProblem([help.text, help.command].filter(Boolean).join(" "));
      }
    } catch (e) {
      setCheckProblem(String((e as Error).message ?? e));
    }
    setChecking(false);
    await refresh();
  }, [api, refresh]);

  const resolve = useCallback(
    async (d: Discussion, resolved: boolean) => {
      await api.resolveDiscussion(d.id, resolved);
      await refresh();
    },
    [api, refresh],
  );
  const reply = useCallback(
    async (d: Discussion, body: string) => {
      await api.replyToDiscussion(d.id, body);
      await refresh();
    },
    [api, refresh],
  );

  const list = useMemo(() => fromOthers(state.all), [state.all]);
  const ofComment = useMemo(() => new Map(state.all.flatMap((d) => (d.comment ? [[d.comment, d] as const] : []))), [state.all]);
  return { on: state.on, problem: state.problem, list, ofComment, busy, refresh, check: useCallback(() => void check(), [check]), checking, checkProblem, resolve, reply };
}
