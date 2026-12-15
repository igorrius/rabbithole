// The current route as a graph, laid out from left to right: the panel is wide and low.
import { symbolLabel } from "../nav/symbols";
import type { EdgeKind, Location, Route, RouteNode } from "../types";

export interface FlowNode {
  id: string;
  label: string;
  node: RouteNode;
  /** Child indexes from the root of the route to where it is expanded. */
  path: number[];
  x: number;
  y: number;
  w: number;
}

export interface FlowEdge {
  from: FlowNode;
  to: FlowNode;
  /** Conditions of the calls between the two, or "". */
  when: string;
  via?: EdgeKind;
  site: Location;
  /** It leads back, as in recursion. */
  back: boolean;
  /** Stretches through the columns it passes, where no node is in the way. */
  through: { x1: number; x2: number; y: number }[];
}

export interface Flow {
  nodes: FlowNode[];
  edges: FlowEdge[];
  width: number;
  height: number;
  /** Nodes left out because the route is too large. */
  hidden: number;
}

export const NODE_HEIGHT = 24;
const CHAR = 7;
const MAX_CHARS = 34;
const MAX_WHEN = 26;
const ROW = 40;
const GAP = 46;
const PAD = 12;
export const MAX_NODES = 60;

export const cut = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1) + "…" : s);
export const shortWhen = (w: string) => cut(w, MAX_WHEN);

interface Draft {
  nodes: Map<string, { label: string; node: RouteNode; path: number[] }>;
  edges: Map<string, { from: string; to: string; when: string[]; always: boolean; via?: EdgeKind; site: Location }>;
  hidden: Set<string>;
}

/** Every declaration once, whatever number of calls lead to it. Nodes nearest to the entry point come first. */
function collect(route: Route): Draft {
  const d: Draft = { nodes: new Map(), edges: new Map(), hidden: new Set() };
  const queue: { node: RouteNode; path: number[]; parent?: string }[] = [{ node: route.root, path: [] }];
  for (let item = queue.shift(); item; item = queue.shift()) {
    const { node, path, parent } = item;
    const id = node.symbol.id;
    const known = d.nodes.get(id);
    if (!known) {
      if (d.nodes.size >= MAX_NODES) {
        d.hidden.add(id);
        continue;
      }
      d.nodes.set(id, { label: path.length ? symbolLabel(node.symbol) : route.entry.label, node, path });
    } else if (known.node.repeat && !node.repeat) Object.assign(known, { node, path });
    if (parent !== undefined) {
      const key = `${parent}\n${id}`;
      const e = d.edges.get(key) ?? { from: parent, to: id, when: [], always: false, via: node.via, site: node.site };
      if (!node.when) e.always = true;
      else if (!e.when.includes(node.when)) e.when.push(node.when);
      d.edges.set(key, e);
    }
    node.children?.forEach((c, i) => queue.push({ node: c, path: [...path, i], parent: id }));
  }
  return d;
}

/** Edges that close a cycle, found by walking down from the root. */
function backEdges(root: string, out: Map<string, string[]>): Set<string> {
  const back = new Set<string>();
  const state = new Map<string, 1 | 2>(); // 1: on the way down, 2: done
  const stack: [string, number][] = [[root, 0]];
  state.set(root, 1);
  while (stack.length) {
    const top = stack[stack.length - 1];
    const next = (out.get(top[0]) ?? [])[top[1]++];
    if (next === undefined) {
      state.set(top[0], 2);
      stack.pop();
    } else if (state.get(next) === 1) back.add(`${top[0]}\n${next}`);
    else if (!state.has(next)) {
      state.set(next, 1);
      stack.push([next, 0]);
    }
  }
  return back;
}

export function layout(route: Route): Flow {
  const d = collect(route);
  const ids = [...d.nodes.keys()];
  const out = new Map<string, string[]>();
  for (const e of d.edges.values()) out.set(e.from, [...(out.get(e.from) ?? []), e.to]);
  const back = backEdges(ids[0], out);
  const forward = [...d.edges.values()].filter((e) => !back.has(`${e.from}\n${e.to}`));

  // A node stands right of everything that leads to it.
  const column = new Map(ids.map((id) => [id, 0]));
  for (let changed = true; changed; ) {
    changed = false;
    for (const e of forward)
      if (column.get(e.to)! <= column.get(e.from)!) {
        column.set(e.to, column.get(e.from)! + 1);
        changed = true;
      }
  }
  const columns: string[][] = [];
  for (const id of ids) (columns[column.get(id)!] ??= []).push(id);

  // An edge over several columns gets a place in each of them, like a node.
  const steps: { from: string; to: string }[] = [];
  const passes = new Map<string, string[]>();
  for (const e of forward) {
    const key = `${e.from}\n${e.to}`;
    let last = e.from;
    for (let c = column.get(e.from)! + 1; c < column.get(e.to)!; c++) {
      const id = `${key}\n${c}`;
      columns[c].push(id);
      passes.set(key, [...(passes.get(key) ?? []), id]);
      steps.push({ from: last, to: id });
      last = id;
    }
    steps.push({ from: last, to: e.to });
  }

  // Nodes near those that lead to them: a few sweeps are enough for small graphs.
  const row = new Map<string, number>();
  columns.forEach((c) => c.forEach((id, i) => row.set(id, i)));
  const mean = (l: string[], id: string) => (l.length ? l.reduce((n, x) => n + row.get(x)!, 0) / l.length : row.get(id)!);
  for (let sweep = 0; sweep < 4; sweep++)
    for (const c of columns.slice(1)) {
      const at = new Map(c.map((id) => [id, mean(steps.filter((e) => e.to === id).map((e) => e.from), id)]));
      c.sort((a, b) => at.get(a)! - at.get(b)!);
      c.forEach((id, i) => row.set(id, i));
    }

  const rows = Math.max(...columns.map((c) => c.length));
  const nodes = new Map<string, FlowNode>();
  const pass = new Map<string, { x1: number; x2: number; y: number }>();
  let x = PAD;
  columns.forEach((c, i) => {
    const wide = Math.max(...c.map((id) => cut(d.nodes.get(id)?.label ?? "", MAX_CHARS).length)) * CHAR + 34;
    c.forEach((id, k) => {
      const y = PAD + ((rows - c.length) / 2 + k) * ROW;
      const n = d.nodes.get(id);
      if (!n) return pass.set(id, { x1: x, x2: x + wide, y: y + NODE_HEIGHT / 2 });
      const label = cut(n.label, MAX_CHARS);
      nodes.set(id, { id, label, node: n.node, path: n.path, x, y, w: label.length * CHAR + 34 });
    });
    const labels = forward.filter((e) => column.get(e.from) === i && !e.always).map((e) => shortWhen(e.when.join(" or ")).length * 6);
    x += wide + GAP + Math.max(0, ...labels);
  });
  const edges = [...d.edges.values()].map((e) => ({
    from: nodes.get(e.from)!, to: nodes.get(e.to)!, when: e.always ? "" : e.when.join(" or "), via: e.via, site: e.site, back: back.has(`${e.from}\n${e.to}`),
    through: (passes.get(`${e.from}\n${e.to}`) ?? []).map((id) => pass.get(id)!),
  }));
  return { nodes: [...nodes.values()], edges, width: x - GAP + PAD, height: PAD * 2 + rows * ROW - (ROW - NODE_HEIGHT) + (back.size ? 24 : 0), hidden: d.hidden.size };
}

const contains = (n: RouteNode, id: string): boolean => n.symbol.id === id || !!n.children?.some((c) => contains(c, id));

/** Routes that pass a declaration; without one all of them. */
export const routesWith = (routes: Route[], id: string | null) => (id ? routes.filter((r) => contains(r.root, id)) : routes);

export const routeKey = (r: Route) => `${r.entry.kind} ${r.entry.label} ${r.entry.symbol}`;
