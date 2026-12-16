import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { advice, cannotAnswer } from "../guide/answer";
import type { Answerer, Comment } from "../types";
import { unchecked } from "./checks";

export interface CommentsCheck {
  busy: boolean;
  /** Who compares, while busy. */
  by: Answerer | null;
  /** Why there is no answer, or "". */
  problem: string;
  run: () => void;
}

/**
 * After new commits the guide compares the open comments with the code, once for
 * every commit. It only proposes; the reviewer settles.
 */
export function useCheck(api: Api, comments: Comment[], head: string | undefined, ready: boolean, onComments: (c: Comment[]) => void): CommentsCheck {
  const [busy, setBusy] = useState(false);
  const [by, setBy] = useState<Answerer | null>(null);
  const [problem, setProblem] = useState("");
  const check = useCallback(
    async (asked: boolean) => {
      setBusy(true);
      setProblem("");
      setBy(null);
      api.who("overview").then(setBy, () => {}); // the thorough model checks
      try {
        const r = await api.checkComments();
        onComments(r.comments);
        // Who has no guide is not told so without asking.
        if (r.problem && (asked || !cannotAnswer(r.problem))) {
          const help = advice(r.problem, r.detail ?? "");
          setProblem([help.text, help.command].filter(Boolean).join(" "));
        }
      } catch (e) {
        setProblem(advice("failed", String((e as Error).message ?? e)).text);
      }
      setBusy(false);
    },
    [api, onComments],
  );
  const begun = useRef(false);
  const needed = ready && !!head && unchecked(comments, head).length > 0;
  useEffect(() => {
    if (!needed || begun.current) return;
    begun.current = true; // a failure is tried again by hand
    void check(false);
  }, [needed, check]);
  return { busy, by, problem, run: useCallback(() => void check(true), [check]) };
}
