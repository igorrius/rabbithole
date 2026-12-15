// The current route as a graph: from left to right for the wide and low panel, and
// also from top to bottom where there is height.
import { symbolLabel } from "../nav/symbols";
import type { EdgeKind, Location, Route, RouteNode } from "../types";

export interface FlowNode {
  id: string;
  label: string;
  /** The package, in a line of its own when there is room. */
  sub: string;
  node: RouteNode;
  /** Child indexes from the root of the route to where it is expanded. */
  path: number[];
  x: number;
  y: number;
  w: number;
  h: number;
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
  through: { x1: number; y1: number; x2: number; y2: number }[];
}

export interface Flow {
  nodes: FlowNode[];
  edges: FlowEdge[];
  width: number;
  height: number;
  /** From top to bottom. */
  down: boolean;
  /** Nodes left out because the route is too large. */
  hidden: number;
}

/** Low boxes for the panel below the editor, roomy ones for the whole editor area. */
const SIZES = { small: { height: 24, row: 40 }, large: { height: 40, row: 62 } };
const CHAR = 7;
const MAX_CHARS = 34;
const MAX_WHEN = 26;
const GAP = 46;
const PAD = 12;
const BELOW = 54; // between the rows of a picture from top to bottom
const SIDE = 30; // between boxes of a row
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

/** "svc.Service.Create" as a name and its package, unless it is a route. */
function split(label: string, n: RouteNode): [string, string] {
  const pkg = n.symbol.pkg.split("/").pop() ?? "";
  return label.startsWith(pkg + ".") ? [label.slice(pkg.length + 1), pkg] : [label, pkg];
}

export function layout(route: Route, size: keyof typeof SIZES = "small", down = false): Flow {
  const { height: h, row: ROW } = SIZES[size];
  const d = collect(route);
  const texts = new Map([...d.nodes].map(([id, n]) => [id, size === "large" ? split(n.label, n.node) : ([n.label, ""] as [string, string])]));
  const chars = (id: string) => {
    const t = texts.get(id);
    return t ? Math.max(cut(t[0], MAX_CHARS).length, cut(t[1], MAX_CHARS).length) : 0;
  };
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
  const pass = new Map<string, FlowEdge["through"][number]>();
  const place = (id: string, x: number, y: number) => {
    const n = d.nodes.get(id)!;
    const [name, pkg] = texts.get(id)!;
    nodes.set(id, { id, label: cut(name, MAX_CHARS), sub: cut(pkg, MAX_CHARS), node: n.node, path: n.path, x, y, w: chars(id) * CHAR + 34, h });
  };
  const edges = (): FlowEdge[] =>
    [...d.edges.values()].map((e) => ({
      from: nodes.get(e.from)!, to: nodes.get(e.to)!, when: e.always ? "" : e.when.join(" or "), via: e.via, site: e.site, back: back.has(`${e.from}\n${e.to}`),
      through: (passes.get(`${e.from}\n${e.to}`) ?? []).map((id) => pass.get(id)!),
    }));

  if (down) {
    const widthOf = (id: string) => (d.nodes.has(id) ? chars(id) * CHAR + 34 : 16);
    const line = (c: string[]) => c.reduce((n, id) => n + widthOf(id) + SIDE, -SIDE);
    const width = Math.max(...columns.map(line));
    columns.forEach((c, i) => {
      const y = PAD + i * (h + BELOW);
      let x = PAD + (width - line(c)) / 2;
      for (const id of c) {
        if (d.nodes.has(id)) place(id, x, y);
        else pass.set(id, { x1: x + 8, y1: y, x2: x + 8, y2: y + h });
        x += widthOf(id) + SIDE;
      }
    });
    return { nodes: [...nodes.values()], edges: edges(), width: width + PAD * 2 + (back.size ? 40 : 0), height: PAD * 2 + columns.length * (h + BELOW) - BELOW, down, hidden: d.hidden.size };
  }

  let x = PAD;
  columns.forEach((c, i) => {
    const wide = Math.max(...c.map(chars)) * CHAR + 34;
    c.forEach((id, k) => {
      const y = PAD + ((rows - c.length) / 2 + k) * ROW;
      if (d.nodes.has(id)) place(id, x, y);
      else pass.set(id, { x1: x, y1: y + h / 2, x2: x + wide, y2: y + h / 2 });
    });
    const labels = forward.filter((e) => column.get(e.from) === i && !e.always).map((e) => shortWhen(e.when.join(" or ")).length * 6);
    x += wide + GAP + Math.max(0, ...labels);
  });
  return { nodes: [...nodes.values()], edges: edges(), width: x - GAP + PAD, height: PAD * 2 + rows * ROW - (ROW - h) + (back.size ? 24 : 0), down, hidden: d.hidden.size };
}

const contains = (n: RouteNode, id: string): boolean => n.symbol.id === id || !!n.children?.some((c) => contains(c, id));

/** Routes that pass a declaration; without one all of them. */
export const routesWith = (routes: Route[], id: string | null) => (id ? routes.filter((r) => contains(r.root, id)) : routes);

export const routeKey = (r: Route) => `${r.entry.kind} ${r.entry.label} ${r.entry.symbol}`;

/** What a line of code is in the flow: a declaration, or a call that leads to one. */
export interface FlowPlace {
  id: string;
  call: boolean;
}

/** All lines that are part of a route, by file. */
export function placesOf(tree: { routes: Route[]; tests: Route[] }): Map<string, Map<number, FlowPlace>> {
  const out = new Map<string, Map<number, FlowPlace>>();
  const put = (at: Location, p: FlowPlace) => {
    if (at.external || !at.path || at.line < 1) return;
    const lines = out.get(at.path) ?? new Map<number, FlowPlace>();
    const known = lines.get(at.line);
    if (!known || (known.call && !p.call)) lines.set(at.line, p); // a declaration says more than a call
    out.set(at.path, lines);
  };
  const walk = (n: RouteNode, root: boolean) => {
    put(n.symbol.loc, { id: n.symbol.id, call: false });
    if (!root) put(n.site, { id: n.symbol.id, call: true });
    n.children?.forEach((c) => walk(c, false));
  };
  for (const r of [...tree.routes, ...tree.tests]) walk(r.root, true);
  return out;
}

interface Size {
  width: number;
  height: number;
}

const ratio = (flow: Size, box: Size) => Math.min(box.width / flow.width, box.height / flow.height);

/** The scale at which a picture fits, as long as it can still be read. */
export const fitScale = (flow: Size, box: Size) => Math.min(1.2, Math.max(0.75, ratio(flow, box)));

/** The picture that can be shown larger: from left to right, or from top to bottom. */
export function bestLayout(route: Route, box: Size): Flow {
  const [across, down] = [layout(route, "large"), layout(route, "large", true)];
  return ratio(down, box) > ratio(across, box) ? down : across;
}

export interface Label {
  text: string;
  /** The middle of the text, and its base line. */
  x: number;
  y: number;
}

interface Stretch {
  text: string;
  from: { x: number; y: number };
  to: { x: number; y: number };
}

const LETTER = 6.4; // width of a letter of a condition
const LINE = 13;

/** Puts each text on its arrow so that none covers another or a box. Without room the text is shortened, then left out: the tooltip has it. */
export function placeLabels(items: (Stretch | null)[], flow: Pick<Flow, "nodes" | "down">): (Label | null)[] {
  type Box = { x1: number; x2: number; y1: number; y2: number };
  const taken: Box[] = flow.nodes.map((n) => ({ x1: n.x, x2: n.x + n.w, y1: n.y, y2: n.y + n.h }));
  const boxOf = (l: Label): Box => ({ x1: l.x - (l.text.length * LETTER) / 2 - 3, x2: l.x + (l.text.length * LETTER) / 2 + 3, y1: l.y - LINE + 3, y2: l.y + 3 });
  const free = (b: Box) => b.x1 >= 0 && taken.every((t) => b.x2 <= t.x1 || b.x1 >= t.x2 || b.y2 <= t.y1 || b.y1 >= t.y2);
  return items.map((s) => {
    if (!s) return null;
    for (const length of [s.text.length, 18, 12]) {
      if (length > s.text.length) continue;
      const text = cut(s.text, length);
      for (const t of flow.down ? [0.62, 0.8, 0.45, 0.3] : [0.5, 0.65, 0.35]) {
        // The arrow is a bend, not a straight line: across it goes fastest in the middle.
        const bend = t * t * (3 - 2 * t);
        const x = s.from.x + (s.to.x - s.from.x) * (flow.down ? bend : t);
        const y = s.from.y + (s.to.y - s.from.y) * (flow.down ? t : bend) + (flow.down ? 4 : -4);
        const label = { text, x, y };
        if (!free(boxOf(label))) continue;
        taken.push(boxOf(label));
        return label;
      }
    }
    return null;
  });
}
