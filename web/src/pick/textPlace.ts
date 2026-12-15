import { byteCol, utf16Col } from "../nav/columns";
import type { Spot } from "./fragment";

/** The place in the file of an offset in a text that starts at a line of it. */
export function spotAt(text: string, firstLine: number, offset: number): Spot {
  const before = text.slice(0, offset);
  const start = before.lastIndexOf("\n") + 1;
  const end = text.indexOf("\n", start);
  return { line: firstLine + before.split("\n").length - 1, col: byteCol(text.slice(start, end < 0 ? undefined : end), offset - start) };
}

/** Offsets of a part of a line, or null if the text does not have the line; to 0 means its end. */
export function offsetsOf(text: string, firstLine: number, s: { line: number; from: number; to: number }): [number, number] | null {
  const lines = text.split("\n");
  const i = s.line - firstLine;
  if (i < 0 || i >= lines.length) return null;
  const start = lines.slice(0, i).reduce((n, l) => n + l.length + 1, 0);
  const l = lines[i];
  const from = Math.max(utf16Col(l, s.from), l.length - l.trimStart().length);
  const to = s.to ? utf16Col(l, s.to) : l.trimEnd().length;
  return from < to ? [start + from, start + to] : null;
}
