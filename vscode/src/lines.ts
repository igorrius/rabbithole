/** A piece of a diff without context: from lines [a, a+b) to lines [c, c+d). */
interface Hunk {
  a: number;
  b: number;
  c: number;
  d: number;
}

/** Reads the output of `git diff -U0` for one file. */
export function hunks(diff: string): Hunk[] {
  return [...diff.matchAll(/^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/gm)].map((m) => ({
    a: Number(m[1]),
    b: Number(m[2] ?? 1),
    c: Number(m[3]),
    d: Number(m[4] ?? 1),
  }));
}

/**
 * Where a line of the old version is in the new one, or the other way round. A line that is
 * not there leads to the place where it would be.
 */
export function follow(list: Hunk[], line: number, back = false): number {
  let moved = 0;
  for (const h of list) {
    const [from, count, to, size] = back ? [h.c, h.d, h.a, h.b] : [h.a, h.b, h.c, h.d];
    const first = count === 0 ? from + 1 : from; // nothing there: the place is after the line `from`
    if (line < first) break;
    if (line < first + count) return Math.max(1, size === 0 ? to : to + Math.min(line - first, size - 1));
    moved = (size === 0 ? to + 1 : to) + size - (first + count);
  }
  return line + moved;
}
