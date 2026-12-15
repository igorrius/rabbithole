import { describe, expect, it } from "vitest";
import type { Route, RouteNode } from "../types";
import { layout, MAX_NODES, routesWith } from "./flow";

const node = (name: string, children: RouteNode[] = [], more: Partial<RouteNode> = {}): RouteNode => ({
  symbol: { id: name, name, pkg: "m/p", signature: "", kind: "func", loc: { path: `${name}.go`, line: 1, col: 1 } },
  site: { path: "x.go", line: 3, col: 1 }, via: "call", children, ...more,
});
const route = (root: RouteNode): Route => ({ entry: { symbol: root.symbol.id, kind: "http", tag: "http", label: "GET /x", site: root.site }, root });
const at = (f: ReturnType<typeof layout>, id: string) => f.nodes.find((n) => n.id === id)!;

describe("layout", () => {
  const diamond = route(node("a", [node("b", [node("d", [node("e")])], { when: "if x" }), node("c", [node("d", [], { repeat: true, when: "if y" })])]));
  it("shows every declaration once, right of what leads to it", () => {
    const f = layout(diamond);
    expect(f.nodes.map((n) => n.id).sort()).toEqual(["a", "b", "c", "d", "e"]);
    for (const e of f.edges) expect(e.to.x).toBeGreaterThanOrEqual(e.from.x + e.from.w);
    expect(at(f, "a").label).toBe("GET /x");
    expect(at(f, "d").path).toEqual([0, 0]); // where it is expanded
  });
  it("does not put nodes on each other", () => {
    const f = layout(diamond);
    const places = f.nodes.map((n) => `${n.x} ${n.y}`);
    expect(new Set(places).size).toBe(places.length);
    for (const n of f.nodes) expect(n.x + n.w <= f.width && n.y < f.height).toBe(true);
  });
  it("leads long arrows past the nodes between", () => {
    const f = layout(route(node("a", [node("b", [node("c", [node("d")])]), node("d", [], { repeat: true })])));
    const long = f.edges.find((e) => e.from.id === "a" && e.to.id === "d")!;
    expect(long.through).toHaveLength(2);
    for (const p of long.through)
      for (const n of f.nodes) expect(n.x < p.x2 && n.x + n.w > p.x1 && Math.abs(n.y + 12 - p.y) < 12).toBe(false);
  });
  it("names conditions, unless some call has none", () => {
    const f = layout(diamond);
    const when = (a: string, b: string) => f.edges.find((e) => e.from.id === a && e.to.id === b)!.when;
    expect([when("a", "b"), when("a", "c"), when("c", "d")]).toEqual(["if x", "", "if y"]);
    const twice = layout(route(node("a", [node("b", [], { when: "if x" }), node("b", [], { repeat: true, when: "defer" })])));
    expect(twice.edges).toHaveLength(1);
    expect(twice.edges[0].when).toBe("if x or defer");
    const always = layout(route(node("a", [node("b", [], { when: "if x" }), node("b", [], { repeat: true })])));
    expect(always.edges[0].when).toBe("");
  });
  it("survives recursion", () => {
    const f = layout(route(node("a", [node("b", [node("a", [], { repeat: true }), node("b", [], { repeat: true })])])));
    expect(f.edges.filter((e) => e.back).map((e) => `${e.from.id}${e.to.id}`).sort()).toEqual(["ba", "bb"]);
  });
  it("stays small", () => {
    const f = layout(route(node("a", Array.from({ length: 200 }, (_, i) => node(`n${i}`)))));
    expect(f.nodes).toHaveLength(MAX_NODES);
    expect(f.hidden).toBe(201 - MAX_NODES);
  });
  it("finds the routes of a declaration", () => {
    const other = route(node("z"));
    expect(routesWith([diamond, other], "e")).toEqual([diamond]);
    expect(routesWith([diamond, other], null)).toHaveLength(2);
  });
});
