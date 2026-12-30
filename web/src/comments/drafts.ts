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
const listeners = new Set<() => void>();
const changed = () => listeners.forEach((l) => l());
/** Tells about every change of what is being written; returns how to stop. */
export function onDrafts(l: () => void) {
  listeners.add(l);
  return () => void listeners.delete(l);
}

export const draftOf = (key: string) => written.get(key);
export function forget(key: string) {
  if (written.delete(key)) changed();
}
/** Keeps a text; unchanged is what the box began with, which nobody would miss. */
export function remember(key: string, d: Draft, unchanged: { kind?: CommentKind; body: string }) {
  if (d.body === unchanged.body && d.kind === unchanged.kind) written.delete(key);
  else written.set(key, d);
  changed();
}

/** Texts that would be lost with the page. */
export const unsaved = (): KeptDraft[] => [...written].filter(([, d]) => d.body.trim()).map(([key, d]) => ({ key, ...d }));

/** A text as the saved place has it. */
export type KeptDraft = Draft & { key: string };

const isDraft = (x: unknown): x is KeptDraft => {
  const d = x as Partial<KeptDraft> | null;
  return typeof d?.key === "string" && typeof d.body === "string" && typeof d.path === "string" && typeof d.line === "number" && (d.side === "old" || d.side === "new");
};

/**
 * Brings back texts of a page that was closed. In another commit notes of the guide and markers
 * may be gone, so what was written there goes on as a comment of its own on the line. What is
 * written here already wins. Returns the texts whose file is not there any more.
 */
export function restoreDrafts(saved: unknown, sameCommit: boolean, there: (path: string) => boolean): KeptDraft[] {
  const lost: KeptDraft[] = [];
  const back = new Map<string, Draft>();
  for (const { key, ...d } of Array.isArray(saved) ? saved.filter(isDraft) : []) {
    if (!sameCommit && !there(d.path)) {
      lost.push({ key, ...d });
      continue;
    }
    const to = key.startsWith("new:") || (!sameCommit && /^(hint|marker):/.test(key)) ? newKey(d.path, d) : key;
    const same = back.get(to); // two lines may have become one
    back.set(to, same ? { ...same, body: `${same.body}\n\n${d.body}` } : d);
  }
  for (const [key, d] of back) if (!written.has(key)) written.set(key, d);
  if (back.size) changed();
  return lost;
}

export const newKey = (path: string, a: Pick<Anchor, "side" | "line">) => `new:${path}:${a.side}:${a.line}`;

/** Boxes for new comments that are open, by file. */
export class Boxes {
  private readonly open = new Map<string, Anchor[]>();
  of(path: string): Anchor[] {
    const open = this.open.get(path) ?? [];
    // Texts of a page that was closed have no box yet.
    const more = unsaved().filter((d) => d.key === newKey(path, d) && !open.some((a) => a.side === d.side && a.line === d.line));
    if (!more.length) return open;
    const all = [...open, ...more.map(({ side, line }) => ({ side, line, hunkId: "" }))];
    this.open.set(path, all);
    return all;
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
