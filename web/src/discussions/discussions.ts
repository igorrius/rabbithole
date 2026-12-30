import type { Discussion } from "../types";

/** Without those that say only what the reviewer's own comment says. */
export const fromOthers = (list: Discussion[]) => list.filter((d) => !d.comment || d.notes.length > 1);

/** Those the guide can be asked about. */
export const toCheck = (list: Discussion[]) => list.filter((d) => d.resolvable && !d.resolved && !d.check);

/** Those shown under their line: somebody still waits for an answer there. */
export const inCode = (list: Discussion[], path: string | null) => list.filter((d) => d.path === path && d.line > 0 && !d.resolved);

const TAGS = /<\/?(?:details|summary|sub|sup|br|hr|p|div|span|img|picture|source|a|b|i|em|strong|h[1-6]|table|thead|tbody|tr|td|th|ul|ol|li|kbd|blockquote)(?:\s[^<>]*)?\/?>/gi;

/** A message without the HTML and the pictures of the website; code stays as it is. */
export function plain(body: string): string {
  return body
    .replace(/\r\n/g, "\n")
    .split(/(```[\s\S]*?(?:```|$)|`[^`\n]*`)/)
    .map((piece, i) => (i % 2 ? piece : piece.replace(/<!--[\s\S]*?(?:-->|$)/g, "").replace(/!\[([^\]\n]*)\]\([^)\n]*\)/g, (_, alt: string) => (alt ? `[${alt}]` : "")).replace(TAGS, "").replace(/^\\\//gm, "/")))
    .join("")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
}

/** The beginning of a message for a folded line. */
export function beginning(body: string): string {
  const line = plain(body)
    .split("\n")
    .map((l) => l.replace(/^\s*(?:#+|>+|[-*])\s+/, "").trim())
    .find((l) => l && !l.startsWith("```"));
  return line ?? "(code)";
}

/** "2 replies", or "". */
export function replies(d: Discussion): string {
  const n = d.notes.length - 1;
  return n < 1 ? "" : n === 1 ? "1 reply" : `${n} replies`;
}
