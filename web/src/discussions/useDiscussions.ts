import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import type { Discussion } from "../types";
import { fromOthers } from "./discussions";

export interface Discussions {
  /** Whether there is a merge request to ask about. */
  on: boolean;
  list: Discussion[];
  /** Why they could not be read, or "". */
  problem: string;
  busy: boolean;
  refresh: () => void;
}

/** Coming back to the page asks again, but not more often than this. */
const OLD = 5 * 60_000;

/** What people have written in the merge request. Nothing waits for it. */
export function useDiscussions(api: Api): Discussions {
  const [state, setState] = useState({ on: false, list: [] as Discussion[], problem: "" });
  const [busy, setBusy] = useState(false);
  const asked = useRef(0);
  const asking = useRef(false);
  const refresh = useCallback(async () => {
    if (asking.current) return;
    asking.current = true;
    asked.current = Date.now();
    setBusy(true);
    try {
      const r = await api.discussions();
      // After a failure the ones that are known stay.
      setState((s) => ({ on: !r.off, list: r.problem ? s.list : fromOthers(r.discussions), problem: r.problem ?? "" }));
    } catch (e) {
      setState((s) => ({ ...s, problem: String((e as Error).message ?? e) }));
    }
    asking.current = false;
    setBusy(false);
  }, [api]);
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
  return { ...state, busy, refresh };
}
