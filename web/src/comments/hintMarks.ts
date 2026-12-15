import type { LineMeta } from "../diff/diffDoc";
import type { Hint } from "../types";
import { metaIndexFor } from "./anchor";

export interface HintMark {
  /** 0-based line of the document. */
  index: number;
  security: boolean;
}

/** The lines that have notes of the guide under them, from top to bottom; those not shown are left out. */
export function hintMarks(hints: Hint[], meta: LineMeta[]): HintMark[] {
  const at = new Map<number, boolean>();
  for (const h of hints) {
    const i = metaIndexFor(meta, "new", h.line);
    if (i >= 0) at.set(i, at.get(i) || h.kind === "security");
  }
  return [...at].map(([index, security]) => ({ index, security })).sort((a, b) => a.index - b.index);
}
