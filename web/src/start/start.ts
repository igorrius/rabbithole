import type { Frame } from "../nav/nav";
import { symbolFrame } from "../nav/symbols";
import { framesTo } from "../routes/routeState";
import type { CodeSymbol, RatedFunction, Route, RouteNode, RouteTree } from "../types";

/** The way to a function from an entry point, the shortest one; only the function itself if none leads there. */
export function framesOf(tree: RouteTree | null, f: CodeSymbol): Frame[] {
  let best: { route: Route; path: number[] } | null = null;
  for (const route of tree?.routes ?? []) {
    const queue: [RouteNode, number[]][] = [[route.root, []]];
    for (let item = queue.shift(); item; item = queue.shift()) {
      const [n, path] = item;
      if (best && path.length >= best.path.length) break; // only longer ones follow
      if (n.symbol.id === f.id) {
        best = { route, path };
        break;
      }
      n.children?.forEach((c, i) => queue.push([c, [...path, i]]));
    }
  }
  return best ? framesTo(best.route, best.path) : [symbolFrame(f)];
}

export const isReviewed = (f: RatedFunction, reviewed: Record<string, boolean>) => f.hunkIds.length > 0 && f.hunkIds.every((h) => reviewed[h]);

/** The first function nobody has looked at yet. */
export const nextToRead = (list: RatedFunction[], reviewed: Record<string, boolean>) => list.find((f) => !isReviewed(f, reviewed));
