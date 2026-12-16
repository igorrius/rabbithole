import type { FileDiff } from "../types";
import type { DiffDoc, LineMeta } from "./diffDoc";

export interface LineRange {
  from: number;
  to: number;
}

export function splitLines(text: string): string[] {
  const lines = text.split("\n").map((l) => (l.endsWith("\r") ? l.slice(0, -1) : l));
  if (lines[lines.length - 1] === "") lines.pop();
  return lines;
}

/**
 * The diff plus unchanged ("grey") lines of the given new-side ranges, in file
 * order. Runs that are not adjacent are separated by a "gap" line. Without a
 * diff the whole file is shown.
 */
export function expandDoc(fd: FileDiff | null, newText: string, ranges: LineRange[]): DiffDoc {
  const file = splitLines(newText);
  const wanted = new Set<number>();
  for (const r of fd ? ranges : [{ from: 1, to: file.length }])
    for (let n = Math.max(r.from, 1); n <= Math.min(r.to, file.length); n++) wanted.add(n);

  const lines: string[] = [];
  const lineMeta: LineMeta[] = [];
  const hunkStarts: number[] = [];
  let shownTo = 0; // last new-side line already in the document

  const grey = (from: number, to: number, oldDelta: number) => {
    for (let n = from; n <= to; n++) {
      if (!wanted.has(n)) continue;
      if (n !== shownTo + 1 && lines.length > 0) {
        lines.push("⋯");
        lineMeta.push({ kind: "gap", oldNo: 0, newNo: 0, hunkId: "" });
      }
      lines.push(file[n - 1]);
      lineMeta.push({ kind: "grey", oldNo: n + oldDelta, newNo: n, hunkId: "" });
      shownTo = n;
    }
  };

  let next = 1; // first new-side line after the previous hunk
  let delta = 0; // old number minus new number between hunks
  for (const h of fd?.hunks ?? []) {
    // "+N,0" means "after line N", so an empty side starts one line later.
    const newStart = h.newLines === 0 ? h.newStart + 1 : h.newStart;
    const oldStart = h.oldLines === 0 ? h.oldStart + 1 : h.oldStart;
    grey(next, newStart - 1, oldStart - newStart);
    hunkStarts.push(lines.length);
    lines.push(h.header);
    lineMeta.push({ kind: "hunk", oldNo: 0, newNo: 0, hunkId: h.id });
    for (const l of h.lines) {
      lines.push(l.text);
      lineMeta.push({ kind: l.kind, oldNo: l.oldNo, newNo: l.newNo, hunkId: h.id, ...(l.noEol ? { noEol: true } : {}) });
    }
    next = newStart + h.newLines;
    shownTo = next - 1;
    delta = oldStart + h.oldLines - next;
  }
  grey(next, file.length, delta);
  return { text: lines.join("\n"), lineMeta, hunkStarts };
}

/**
 * The file as it is now: every line of it once, the new ones still marked as
 * added. A change that only deletes starts at the line that has moved up.
 */
export function wholeDoc(fd: FileDiff, newText: string): DiffDoc {
  const all = expandDoc(fd, newText, [{ from: 1, to: Infinity }]);
  const texts = all.text.split("\n");
  const lines: string[] = [];
  const lineMeta: LineMeta[] = [];
  const starts = new Set<number>();
  let waiting = false; // the first change of this hunk is still to come
  all.lineMeta.forEach((m, i) => {
    if (m.kind === "hunk") {
      waiting = true;
      return;
    }
    if (waiting && (m.kind === "add" || m.kind === "del")) {
      starts.add(lines.length);
      waiting = false;
    }
    if (m.kind === "del") return;
    lines.push(texts[i]);
    lineMeta.push(m);
  });
  const last = lines.length - 1; // the end of the file may be what was deleted
  const hunkStarts = last < 0 ? [] : [...new Set([...starts].map((s) => Math.min(s, last)))];
  return { text: lines.join("\n"), lineMeta, hunkStarts, whole: true };
}

export interface DocEdit {
  from: number;
  to: number;
  insert: string;
}

/** Identity of a document line across expansions; separators are never kept. */
export const lineKey = (m: LineMeta) => (m.kind === "gap" ? null : `${m.kind}:${m.oldNo}:${m.newNo}:${m.hunkId}`);

/**
 * Where a line of one document is in another: the line itself, else the next
 * one both have, else the one before. -1 if they share nothing.
 */
export function sameLine(a: DiffDoc, index: number, b: DiffDoc): { index: number; exact: boolean } {
  const at = new Map(b.lineMeta.map((m, i) => [lineKey(m), i]));
  at.delete(null);
  const find = (i: number) => at.get(lineKey(a.lineMeta[i])) ?? -1;
  for (let i = index; i < a.lineMeta.length; i++) if (find(i) >= 0) return { index: find(i), exact: i === index };
  for (let i = Math.min(index, a.lineMeta.length) - 1; i >= 0; i--) if (find(i) >= 0) return { index: find(i), exact: false };
  return { index: -1, exact: false };
}

/** Edits that turn one document of a file into another, or null if they share nothing. */
export function docEdits(a: DiffDoc, b: DiffDoc): DocEdit[] | null {
  const keysA = new Set(a.lineMeta.map(lineKey));
  const keysB = new Set(b.lineMeta.map(lineKey));
  keysA.delete(null);
  keysB.delete(null);
  const linesA = a.text.split("\n");
  const linesB = b.text.split("\n");
  const starts: number[] = [];
  let pos = 0;
  for (const l of linesA) {
    starts.push(pos);
    pos += l.length + 1;
  }

  const edits: DocEdit[] = [];
  let kept = -1; // last kept line of a
  let i = 0;
  let j = 0;
  for (;;) {
    const i0 = i;
    const j0 = j;
    while (i < a.lineMeta.length && !keysB.has(lineKey(a.lineMeta[i]))) i++;
    while (j < b.lineMeta.length && !keysA.has(lineKey(b.lineMeta[j]))) j++;
    const atEnd = i === a.lineMeta.length;
    if (atEnd !== (j === b.lineMeta.length)) return null;
    if (atEnd && kept < 0) return null;
    if (!atEnd && lineKey(a.lineMeta[i]) !== lineKey(b.lineMeta[j])) return null;
    const removed = linesA.slice(i0, i).join("\n");
    const added = linesB.slice(j0, j).join("\n");
    if ((i > i0 || j > j0) && (removed !== added || i - i0 !== j - j0)) {
      if (kept < 0) edits.push({ from: 0, to: starts[i], insert: j > j0 ? added + "\n" : "" });
      else
        edits.push({
          from: starts[kept] + linesA[kept].length,
          to: atEnd ? a.text.length : starts[i] - 1,
          insert: j > j0 ? "\n" + added : "",
        });
    }
    if (atEnd) return edits;
    kept = i;
    i++;
    j++;
  }
}
