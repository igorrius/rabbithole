import type { Hint, RouteNode } from "../types";

/** How a kind of hint is marked. */
export const hintMark = { security: "⛨", risk: "⚠", question: "?", marker: "⚑" } satisfies Record<Hint["kind"], string>;
const hintName = { security: "Security", risk: "Guide", question: "Guide", marker: "Rules" } satisfies Record<Hint["kind"], string>;

/** Who speaks: a look by its name. */
export const hintTitle = (h: Hint) => h.look ?? hintName[h.kind];

/** Hints inside the declaration of a route node; none where it is only repeated. */
export function hintsIn(n: RouteNode, hints: Hint[]): Hint[] {
  if (n.repeat) return [];
  const { path, line, startLine = line, endLine = line } = n.symbol.loc;
  return hints.filter((h) => h.path === path && h.line >= startLine && h.line <= endLine);
}

/** Hints to mark a row with: its own and, while it is closed, those below it. */
export function hintsOn(n: RouteNode, hints: Hint[], open: boolean): Hint[] {
  const below = open ? [] : (n.children ?? []).flatMap((c) => hintsOn(c, hints, false));
  return [...new Set([...hintsIn(n, hints), ...below])];
}

export function hintsByPath(hints: Hint[]): Map<string, number> {
  const out = new Map<string, number>();
  for (const h of hints) out.set(h.path, (out.get(h.path) ?? 0) + 1);
  return out;
}
