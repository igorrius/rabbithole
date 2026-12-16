import type { Frame } from "../nav/nav";
import type { Change, CodeSymbol, Location, RatedFunction, RouteNode, RouteTree } from "../types";

/** A function on the way to the change, or changed itself. */
export interface Fn {
  symbol: CodeSymbol;
  change?: Change;
  hunkIds: string[];
  level: RatedFunction["level"];
  reasons: string[];
  /** What it calls that is changed or leads to a change, in the order of the code. */
  down: { id: string; site: Location; when?: string }[];
}

/** All functions of the routes by ID; order has the changed ones, those to read first in front. */
export interface ForkMap {
  fns: Map<string, Fn>;
  order: string[];
}

export interface Fork {
  fn: Fn;
  /** Where it is called. */
  site: Location;
  when?: string;
  /** Changed functions there, itself included, that nobody has opened. */
  left: number;
  why: string[];
}

/** Where to go on: down, back up to a way that was left out, or to another part of the change. */
export type Step = { kind: "deeper"; to: Fn; site: Location } | { kind: "back"; index: number; to: Fn; site: Location; from: Fn } | { kind: "start"; to: Fn };

export function mapOf(tree: RouteTree, functions: RatedFunction[]): ForkMap {
  const fns = new Map<string, Fn>();
  const rated = new Map(functions.map((f) => [f.id, f]));
  const visit = (n: RouteNode) => {
    const r = rated.get(n.symbol.id);
    let fn = fns.get(n.symbol.id);
    if (!fn) fns.set(n.symbol.id, (fn = { symbol: n.symbol, change: n.change, hunkIds: n.hunkIds ?? [], level: r?.level ?? "low", reasons: r?.reasons ?? [], down: [] }));
    for (const c of n.children ?? []) {
      if (c.symbol.kind === "var" || c.symbol.kind === "const") continue;
      if (!fn.down.some((d) => d.id === c.symbol.id)) fn.down.push({ id: c.symbol.id, site: c.site, when: c.when });
      visit(c);
    }
  };
  for (const r of tree.routes) visit(r.root);
  for (const f of functions) if (!fns.has(f.id)) fns.set(f.id, { symbol: f, change: f.change, hunkIds: f.hunkIds, level: f.level, reasons: f.reasons, down: [] });
  return { fns, order: functions.map((f) => f.id) };
}

type Marks = Record<string, boolean>;

const seen = (fn: Fn, opened: ReadonlySet<string>, reviewed: Marks) => !fn.change || opened.has(fn.symbol.id) || (fn.hunkIds.length > 0 && fn.hunkIds.every((h) => reviewed[h]));

/** Everything below a function, itself included; not through the functions one came from. */
function below(map: ForkMap, id: string, without: string): Fn[] {
  const out = new Map<string, Fn>();
  const todo = [id];
  for (let at = todo.pop(); at !== undefined; at = todo.pop()) {
    const fn = map.fns.get(at);
    if (!fn || at === without || out.has(at)) continue;
    out.set(at, fn);
    for (const d of fn.down) todo.push(d.id);
  }
  return [...out.values()];
}

/** The ways down from a function: those with something left first, the riskiest in front. */
export function forksOf(map: ForkMap, id: string, opened: ReadonlySet<string>, reviewed: Marks): Fork[] {
  const place = new Map(map.order.map((x, i) => [x, i]));
  const placeOf = (fn: Fn) => place.get(fn.symbol.id) ?? map.order.length;
  const out: { fork: Fork; rank: number }[] = [];
  for (const d of map.fns.get(id)?.down ?? []) {
    const fn = map.fns.get(d.id);
    if (!fn || d.id === id) continue;
    const left = below(map, d.id, id).filter((f) => !seen(f, opened, reviewed)).sort((a, b) => placeOf(a) - placeOf(b));
    const top = left[0];
    // Where it runs from is known to who comes from there.
    const why = fn.change ? fn.reasons.filter((r) => !r.startsWith("runs from")) : top ? [`leads to ${top.symbol.name}${top.reasons[0] ? `: ${top.reasons[0]}` : ""}`] : [];
    out.push({ fork: { fn, site: d.site, when: d.when, left: left.length, why }, rank: top ? placeOf(top) : Infinity });
  }
  return out.sort((a, b) => (a.rank === b.rank ? 0 : a.rank - b.rank)).map((x) => x.fork);
}

/** The innermost function of the routes around a line. */
export function functionAt(map: ForkMap, path: string, line: number): Fn | null {
  let best: Fn | null = null;
  const size = (f: Fn) => (f.symbol.loc.endLine ?? f.symbol.loc.line) - (f.symbol.loc.startLine ?? f.symbol.loc.line);
  for (const f of map.fns.values()) {
    const { loc } = f.symbol;
    if (loc.path === path && (loc.startLine ?? loc.line) <= line && line <= (loc.endLine ?? loc.line) && (!best || size(f) < size(best))) best = f;
  }
  return best;
}

/** Where to go from the function current, which is the last level of the stack. */
export function nextStep(map: ForkMap, stack: Frame[], current: string | null, opened: ReadonlySet<string>, reviewed: Marks): Step | null {
  const here = new Set(opened);
  if (current) here.add(current);
  const open = (id: string) => forksOf(map, id, here, reviewed).find((f) => f.left > 0);
  const down = current ? open(current) : undefined;
  if (down) return { kind: "deeper", to: down.fn, site: down.site };
  // Outside of the routes the level itself is where to go back to.
  for (let i = stack.length - (current ? 2 : 1); i >= 0; i--) {
    const from = functionAt(map, stack[i].path, stack[i].line);
    const f = from && from.symbol.id !== current ? open(from.symbol.id) : undefined;
    if (from && f) return { kind: "back", index: i, to: f.fn, site: f.site, from };
  }
  const [other] = neverOpened(map, here, reviewed);
  return other ? { kind: "start", to: other } : null;
}

/** Changed functions nobody has looked at, the riskiest first. */
export const neverOpened = (map: ForkMap, opened: ReadonlySet<string>, reviewed: Marks): Fn[] => map.order.map((id) => map.fns.get(id)!).filter((f) => !seen(f, opened, reviewed));

/** Where a step leads and why, in a sentence. */
export function stepText(s: Step): string {
  const { name } = s.to.symbol;
  if (s.kind === "start") return `${name} is the riskiest changed function you have not opened yet`;
  const where = s.kind === "back" ? `back in ${s.from.symbol.name}, line ${s.site.line}` : `here, line ${s.site.line}`;
  return s.to.change ? `${name} is changed and is called ${where}` : `${name} is called ${where}, and leads to changed code`;
}

/** Why a way down is worth going, in plain words. */
export function whyText(f: Fork): string {
  if (!f.fn.change) return f.why[0] ?? "leads to changed code";
  return [f.fn.change === "added" ? "new" : "changed", ...f.why.slice(0, 2)].join(" · ");
}
