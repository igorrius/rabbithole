import type { CommentKind, Side } from "../types";
import type { Anchor } from "./anchor";

/**
 * What is being written under lines of code. A card is made anew when it scrolls into view and is
 * gone while another file is open, so the text lives here until it is saved or given up.
 */
export interface Draft {
  body: string;
  kind?: CommentKind;
  /** Where it is, to tell the person about it. */
  path: string;
  line: number;
  side: Side;
}

const written = new Map<string, Draft>();

export const draftOf = (key: string) => written.get(key);
export const forget = (key: string) => void written.delete(key);
/** Keeps a text; unchanged is what the box began with, which nobody would miss. */
export function remember(key: string, d: Draft, unchanged: { kind?: CommentKind; body: string }) {
  if (d.body === unchanged.body && d.kind === unchanged.kind) written.delete(key);
  else written.set(key, d);
}

/** Texts that would be lost with the page. */
export const unsaved = (): Draft[] => [...written.values()].filter((d) => d.body.trim());

export const newKey = (path: string, a: Pick<Anchor, "side" | "line">) => `new:${path}:${a.side}:${a.line}`;

/** Boxes for new comments that are open, by file. */
export class Boxes {
  private readonly open = new Map<string, Anchor[]>();
  of(path: string): Anchor[] {
    return this.open.get(path) ?? [];
  }
  /** Opens a box; those of the file in which nothing was written close. */
  add(path: string, a: Anchor) {
    this.open.set(path, [...this.kept(path).filter((x) => x.side !== a.side || x.line !== a.line), a]);
  }
  remove(path: string, a: Anchor) {
    forget(newKey(path, a));
    this.open.set(path, this.of(path).filter((x) => x.side !== a.side || x.line !== a.line));
  }
  /** The file is left: only what was written stays. */
  leave(path: string) {
    this.open.set(path, this.kept(path));
  }
  private kept(path: string) {
    return this.of(path).filter((x) => draftOf(newKey(path, x))?.body.trim());
  }
}
