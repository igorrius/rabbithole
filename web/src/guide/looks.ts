import type { Hint } from "../types";
import { cannotAnswer, type Answer } from "./answer";

/** Notes that say which look has found them. */
export const labelled = (hints: Hint[], look: string): Hint[] => hints.map((h) => ({ ...h, look }));

/** What a row says about its look; left: notes not dealt with yet. */
export function lookState(a: Answer, left: number): string {
  switch (a.state) {
    case "idle":
      return "";
    case "running":
      return "looking…";
    case "error":
      // What is missing is said once, at the top of the panel.
      return cannotAnswer(a.problem) ? "" : "no answer";
    case "done":
      if (left > 0) return left === 1 ? "1 note" : `${left} notes`;
      return a.hints.length > 0 ? "dealt with" : "nothing found";
  }
}

/** Every note once: the same one may come from several looks. */
export const distinct = (hints: Hint[]): Hint[] => hints.filter((h, i) => hints.findIndex((x) => x.id === h.id) === i);
