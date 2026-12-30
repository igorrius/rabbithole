import { allLanguages, languageNames } from "../languages";
import type { Frame } from "../nav/nav";
import { hasWord, wordsOf } from "../nav/filterRows";
import { symbolFrame, symbolLabel } from "../nav/symbols";
import type { Analysis, Route, RouteNode, RouteTree } from "../types";

// A row key is the place in the tree: "r0.2.1" is route 0, third child, second child. Tests use "t".

const OPEN_ROUTES = 5;

export type NodeStatus = "none" | "changed" | "reviewed";

export function nodeStatus(n: RouteNode, reviewed: Record<string, boolean>): NodeStatus {
  if (!n.change) return "none";
  return n.hunkIds?.length && n.hunkIds.every((h) => reviewed[h]) ? "reviewed" : "changed";
}

/** Rows open at start: down to the first change on every path of the nearest routes. */
export function initialExpanded(t: RouteTree): Set<string> {
  const out = new Set<string>();
  const walk = (n: RouteNode, key: string) => {
    if (n.change || !n.children?.length) return;
    out.add(key);
    n.children.forEach((c, i) => walk(c, `${key}.${i}`));
  };
  t.routes.slice(0, OPEN_ROUTES).forEach((r, i) => walk(r.root, `r${i}`));
  return out;
}

export interface Row {
  key: string;
  depth: number;
  label: string;
  node: RouteNode;
  route: Route;
  /** Child indexes from the route's root. */
  path: number[];
}

export function visibleRows(routes: Route[], prefix: string, expanded: Set<string>): Row[] {
  const rows: Row[] = [];
  const walk = (route: Route, node: RouteNode, key: string, path: number[]) => {
    rows.push({ key, depth: path.length, label: path.length === 0 ? route.entry.label : symbolLabel(node.symbol), node, route, path });
    if (expanded.has(key)) node.children?.forEach((c, i) => walk(route, c, `${key}.${i}`, [...path, i]));
  };
  routes.forEach((r, i) => walk(r, r.root, `${prefix}${i}`, []));
  return rows;
}

/** The dive stack from the entry point to a node. "Back" lands on the call that led down. */
export function framesTo(route: Route, path: number[]): Frame[] {
  const nodes = [route.root];
  for (const i of path) nodes.push(nodes[nodes.length - 1].children![i]);
  return nodes.map((n, i) => {
    const f = symbolFrame(n.symbol);
    const site = nodes[i + 1]?.site;
    return { ...f, label: i === 0 ? route.entry.label : f.label, ...(site && site.path === f.path ? { line: site.line, col: site.col } : {}) };
  });
}

/** Key of the node where a repeated symbol is expanded. */
export function firstOccurrence(route: Route, symbolId: string, key: string): string | null {
  const queue: [RouteNode, string][] = [[route.root, key]];
  for (let item = queue.shift(); item; item = queue.shift()) {
    const [n, k] = item;
    if (n.symbol.id === symbolId && !n.repeat) return k;
    n.children?.forEach((c, i) => queue.push([c, `${k}.${i}`]));
  }
  return null;
}

export function withAncestors(expanded: Set<string>, key: string): Set<string> {
  const out = new Set(expanded);
  for (let i = key.lastIndexOf("."); i > 0; i = key.lastIndexOf(".", i - 1)) out.add(key.slice(0, i));
  return out;
}

/** Languages of the change of which only the structure is known: "Python and Rust", or "". */
export function structureOnly(languages: Analysis["languages"]): string {
  const ids = new Set(languages.filter((l) => l.mode === "structure").map((l) => l.id));
  const names = allLanguages().filter((l) => ids.has(l.id)).map((l) => l.name);
  return names.length > 1 ? `${names.slice(0, -1).join(", ")} and ${names.at(-1)}` : (names[0] ?? "");
}

/** Changed code without routes, as rows of one step; production code comes first. */
export const apartRoutes = (t: RouteTree): Route[] =>
  [...t.apart]
    .sort((a, b) => Number(!!a.test) - Number(!!b.test))
    .map((s) => ({ entry: { symbol: s.id, kind: "apart", tag: "", label: s.name, site: s.loc }, root: { symbol: s, change: s.change, hunkIds: s.hunkIds, site: s.loc } }));

/** Why the panel is empty, or null when there is something to show. */
export function panelMessage(a: Analysis, t: RouteTree | null, hasCode: boolean, nothing = false): string | null {
  if (nothing) return "Nothing has changed here.";
  if (!hasCode) return `No ${languageNames()} files in this change, so there are no routes.`;
  switch (a.state) {
    case "running":
      return "Indexing the code. Routes and navigation appear when it ends; the diff is ready to read.";
    case "failed":
      return `Code analysis failed: ${a.error}`;
    case "off":
      return "Code analysis is turned off.";
  }
  if (!t) return "Loading routes…";
  if (t.routes.length + t.tests.length + t.deleted.length + t.apart.length === 0) return "The change touches no declarations (imports or comments only).";
  return null;
}

/** "kafka: 2 places where the handler is not visible". */
export function unseenText(unseen: Analysis["unseen"]): string {
  const tags = [...new Set(unseen.map((u) => u.tag))].join(", ");
  return `${tags}: ${unseen.length} ${unseen.length === 1 ? "place" : "places"} where the handler is not visible`;
}

export interface Matches {
  /** Keys of the routes that match. */
  roots: Set<string>;
  /** Keys to open so that functions that matched inside are visible. */
  open: Set<string>;
}

/** Routes with every word of the query in the label, the tag or a function on the way; null without a query. */
export function matchRoutes(routes: Route[], prefix: string, query: string): Matches | null {
  const words = wordsOf(query);
  if (words.length === 0) return null;
  const out: Matches = { roots: new Set(), open: new Set() };
  routes.forEach((r, i) => {
    const root = `${prefix}${i}`;
    const label = `${r.entry.label} ${r.entry.tag} ${symbolLabel(r.root.symbol)}`.toLowerCase();
    const inside = words.filter((w) => !hasWord(label, w));
    const missing = new Set(inside);
    const open = new Set<string>();
    const walk = (n: RouteNode, key: string, above: string[]) =>
      n.children?.forEach((c, j) => {
        const name = symbolLabel(c.symbol).toLowerCase();
        const found = inside.filter((w) => hasWord(name, w));
        found.forEach((w) => missing.delete(w));
        if (found.length) [...above, key].forEach((k) => open.add(k));
        walk(c, `${key}.${j}`, [...above, key]);
      });
    if (inside.length) walk(r.root, root, []);
    if (missing.size) return;
    out.roots.add(root);
    open.forEach((k) => out.open.add(k));
  });
  return out;
}

/** "POST /orders/{id}" as method and path: of a long path the end says most. Other labels are not split. */
export function splitLabel(label: string): [string, string] | null {
  const m = /^(?:([A-Z]+) )?(\/\S*)$/.exec(label);
  return m ? [m[1] ?? "", m[2]] : null;
}
