import type { CodeSymbol } from "../types";
import type { PieceRect } from "./placeBar";

/** A place in a file as the server counts: 1-based lines and byte columns. */
export interface Spot {
  line: number;
  col: number;
}

/** A whole piece of syntax. */
export interface Fragment {
  kind: string;
  from: Spot;
  /** The place after the end. */
  to: Spot;
  /** The name it is about; line 0 if there is none. */
  name: Spot;
  text: string;
  /** What the name stands for, if the analysis knows. */
  symbol?: string;
  /** The name is declared on this very line: there is no definition to go to. */
  declared?: boolean;
}

export interface FragmentInfo {
  /** The smallest piece first. */
  levels: Fragment[];
  within: CodeSymbol | null;
}

/** Code on the screen in which a piece can be picked: the diff, or a block opened in it. */
export interface Surface {
  path: string;
  /** For a block: the line of the diff to come back to. */
  from?: number;
  /** Highlights a piece, or nothing. */
  mark: (f: Fragment | null) => void;
  /** Where a piece is on the screen, or null if nothing of it is visible. */
  rect: (f: Fragment) => PieceRect | null;
  scrollBy: (dy: number) => void;
  /** Whether a click lands on the lines of a piece; beside the text of a line counts, notes between lines do not. */
  holds: (e: MouseEvent, f: Fragment) => boolean;
}

/** A click (both places are the same) or a selection; null means beside the code. */
export type OnPick = (s: Surface, from: Spot | null, to: Spot | null, ask?: boolean) => void;

/** The part of every line that belongs to a piece, without indentation, in byte columns; col 0 as the end means the whole line. */
export function lineSpans(f: Fragment): { line: number; from: number; to: number }[] {
  const out = [];
  for (let line = f.from.line; line <= f.to.line; line++) out.push({ line, from: line === f.from.line ? f.from.col : 1, to: line === f.to.line ? f.to.col : 0 });
  return out;
}

/** The first lines of a piece without the common indentation, for a quote. */
export function quote(text: string, most = 6): { text: string; more: number } {
  const lines = text.split("\n");
  const rest = lines.slice(1).filter((l) => l.trim());
  const indent = rest.length ? Math.min(...rest.map((l) => l.length - l.trimStart().length)) : 0;
  const plain = lines.map((l, i) => (i ? l.slice(indent) : l));
  const shown = plain.length > most + 1 ? plain.slice(0, most) : plain;
  return { text: shown.join("\n"), more: plain.length - shown.length };
}
