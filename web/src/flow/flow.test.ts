import { describe, expect, it } from "vitest";
import type { Route, RouteNode } from "../types";
import { fitScale, layout, MAX_NODES, placeLabels, placesOf, routesWith } from "./flow";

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
      for (const n of f.nodes) expect(n.x < p.x2 && n.x + n.w > p.x1 && Math.abs(n.y + 12 - p.y1) < 12).toBe(false);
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
  it("gives a fan of arrows the width to spread", () => {
    const fan = (n: number) => layout(route(node("a", Array.from({ length: n }, (_, i) => node(`n${i}`)))));
    const gap = (f: ReturnType<typeof layout>) => at(f, "n0").x - (at(f, "a").x + at(f, "a").w);
    expect(gap(fan(20))).toBeGreaterThan(gap(fan(2)) + 60);
    expect(gap(fan(50))).toBeLessThan(320); // but the next boxes stay near
  });
  it("writes conditions so that none covers another", () => {
    const from = { x: 400, y: 40 };
    const arrows = Array.from({ length: 8 }, (_, i) => ({ text: `name is "callers${i}"`, from, to: { x: 700, y: 40 + i * 40 } }));
    const got = placeLabels([null, ...arrows], { nodes: [] });
    expect(got[0]).toBeNull();
    const shown = got.filter((l) => l !== null);
    expect(shown.length).toBeGreaterThanOrEqual(6);
    for (const a of shown) for (const b of shown) if (a !== b) expect(Math.abs(a.y - b.y) >= 13 || Math.abs(a.x - b.x) >= ((a.text.length + b.text.length) / 2) * 6.4).toBe(true);
  });
  it("knows which lines of code it consists of", () => {
    const places = placesOf({ routes: [diamond], tests: [] });
    expect(places.get("b.go")?.get(1)).toEqual({ id: "b", call: false });
    expect(places.get("x.go")?.get(3)?.call).toBe(true);
    expect(places.get("a.go")?.get(2)).toBeUndefined();
  });
  it("fits if it can be read then, else it has its own size", () => {
    expect(fitScale({ width: 1000, height: 100 }, { width: 800, height: 800 })).toBe(0.8);
    expect(fitScale({ width: 9000, height: 100 }, { width: 800, height: 800 })).toBe(1);
    expect(fitScale({ width: 100, height: 100 }, { width: 800, height: 800 })).toBe(1.2);
  });
  it("finds the routes of a declaration", () => {
    const other = route(node("z"));
    expect(routesWith([diamond, other], "e")).toEqual([diamond]);
    expect(routesWith([diamond, other], null)).toHaveLength(2);
  });
});
