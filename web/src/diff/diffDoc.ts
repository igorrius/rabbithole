import type { FileDiff } from "../types";

export interface LineMeta {
  /** "grey" is unchanged code outside the hunks, "gap" separates non-adjacent grey runs. */
  kind: "hunk" | "ctx" | "add" | "del" | "grey" | "gap";
  oldNo: number;
  newNo: number;
  hunkId: string;
  noEol?: boolean;
}

export interface DiffDoc {
  text: string;
  lineMeta: LineMeta[];
  /** 0-based document line index of each hunk separator, or of the first changed line where there are none. */
  hunkStarts: number[];
  /** The file as it is now, from its first line to the last: nothing deleted, no separators. */
  whole?: true;
}

/** Flattens a file diff into one unified document; hunk headers become separator lines. */
export function diffDoc(fd: FileDiff): DiffDoc {
  const lines: string[] = [];
  const lineMeta: LineMeta[] = [];
  const hunkStarts: number[] = [];
  for (const h of fd.hunks) {
    hunkStarts.push(lines.length);
    lines.push(h.header);
    lineMeta.push({ kind: "hunk", oldNo: 0, newNo: 0, hunkId: h.id });
    for (const l of h.lines) {
      lines.push(l.text);
      lineMeta.push({ kind: l.kind, oldNo: l.oldNo, newNo: l.newNo, hunkId: h.id, ...(l.noEol ? { noEol: true } : {}) });
    }
  }
  return { text: lines.join("\n"), lineMeta, hunkStarts };
}
