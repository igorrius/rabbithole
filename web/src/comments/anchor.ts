import type { LineMeta } from "../diff/diffDoc";
import type { Side } from "../types";

export interface Anchor {
  side: Side;
  line: number;
  hunkId: string;
}

/** Where a comment on this diff line is anchored: deletions on the old side, everything else on the new side. */
export function anchorFor(m: LineMeta): Anchor | null {
  switch (m.kind) {
    case "del":
      return { side: "old", line: m.oldNo, hunkId: m.hunkId };
    case "add":
    case "ctx":
    case "grey":
      return { side: "new", line: m.newNo, hunkId: m.hunkId };
    default:
      return null;
  }
}

/** 0-based document line for a comment anchor, or -1 if that line is not shown in the diff. */
export function metaIndexFor(meta: LineMeta[], side: Side, line: number): number {
  return meta.findIndex((m) => {
    const a = anchorFor(m);
    return a !== null && a.side === side && a.line === line;
  });
}

/** 0-based document line of the change a line belongs to, else of the nearest one; -1 without changes. */
export function changeAt(meta: LineMeta[], index: number): number {
  for (let d = 0; d < meta.length; d++) {
    if (meta[index + d]?.hunkId) return index + d;
    if (meta[index - d]?.hunkId) return index - d;
  }
  return -1;
}
