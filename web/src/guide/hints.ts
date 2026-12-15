import type { Hint, RouteNode } from "../types";

/** Hints inside the declaration of a route node; none where it is only repeated. */
export function hintsIn(n: RouteNode, hints: Hint[]): Hint[] {
  if (n.repeat) return [];
  const { path, line, startLine = line, endLine = line } = n.symbol.loc;
  return hints.filter((h) => h.path === path && h.line >= startLine && h.line <= endLine);
}

export function hintsByPath(hints: Hint[]): Map<string, number> {
  const out = new Map<string, number>();
  for (const h of hints) out.set(h.path, (out.get(h.path) ?? 0) + 1);
  return out;
}
