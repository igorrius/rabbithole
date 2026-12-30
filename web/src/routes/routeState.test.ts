import { setLanguages } from "../languages";
import { describe, expect, it } from "vitest";
import type { Analysis, Route, RouteNode, RouteTree } from "../types";
import { apartRoutes, structureOnly, matchRoutes, splitLabel, firstOccurrence, framesTo, initialExpanded, nodeStatus, panelMessage, visibleRows, withAncestors, unseenText } from "./routeState";

/** node("a", {change}, child, child…); lines: the symbol is at 10, its call site in the parent at 20. */
const node = (name: string, opts: Partial<RouteNode> = {}, ...children: RouteNode[]): RouteNode => ({
  symbol: { id: `m/p.${name}`, name, pkg: "m/p", signature: "", kind: "func", loc: { path: `${name}.go`, line: 10, col: 6, startLine: 9, endLine: 30 } },
  site: { path: "parent.go", line: 20, col: 1 },
  ...opts,
  ...(children.length ? { children } : {}),
});
const route = (label: string, root: RouteNode): Route => ({ entry: { symbol: root.symbol.id, kind: "http", tag: "http", label, site: root.symbol.loc }, root });
const tree = (routes: Route[], tests: Route[] = []): RouteTree => ({ routes, tests, deleted: [], apart: [], hiddenEntries: 0, hiddenTests: 0, truncated: false, testsTruncated: false });
const mod = { change: "modified" as const, hunkIds: ["h1", "h2"] };

describe("unseenText", () => {
  it("counts places by library", () => {
    const u = (tag: string) => ({ kind: tag, tag, label: "x", site: { path: "a.go", line: 1, col: 1 } });
    expect(unseenText([u("kafka")])).toBe("kafka: 1 place where the handler is not visible");
    expect(unseenText([u("kafka"), u("grpc"), u("kafka")])).toBe("kafka, grpc: 3 places where the handler is not visible");
  });
});

describe("nodeStatus", () => {
  it("is reviewed only when every hunk is", () => {
    expect(nodeStatus(node("a"), {})).toBe("none");
    expect(nodeStatus(node("a", mod), {})).toBe("changed");
    expect(nodeStatus(node("a", mod), { h1: true })).toBe("changed");
    expect(nodeStatus(node("a", mod), { h1: true, h2: true })).toBe("reviewed");
  });
});

describe("initialExpanded", () => {
  it("opens paths down to the first change in the first five routes", () => {
    const deep = () => node("a", {}, node("b", {}, node("x", mod, node("y", mod))), node("z", mod));
    const t = tree(Array.from({ length: 6 }, (_, i) => route(`r${i}`, deep())));
    const e = initialExpanded(t);
    expect([...e].filter((k) => k.startsWith("r0"))).toEqual(["r0", "r0.0"]);
    expect(e.has("r4")).toBe(true);
    expect(e.has("r5")).toBe(false);
  });
});

describe("visibleRows", () => {
  const t = tree([route("POST /order", node("a", {}, node("b", {}, node("x", mod)), node("c")))]);
  const keys = (expanded: string[]) => visibleRows(t.routes, "r", new Set(expanded)).map((r) => `${r.depth} ${r.key} ${r.label}`);
  it("lists only children of expanded nodes", () => {
    expect(keys([])).toEqual(["0 r0 POST /order"]);
    expect(keys(["r0"])).toEqual(["0 r0 POST /order", "1 r0.0 p.b", "1 r0.1 p.c"]);
    expect(keys(["r0", "r0.0"])).toEqual(["0 r0 POST /order", "1 r0.0 p.b", "2 r0.0.0 p.x", "1 r0.1 p.c"]);
  });
});

describe("framesTo", () => {
  it("builds the whole dive; upper levels point at the call that leads down", () => {
    const b = node("b", { site: { path: "a.go", line: 15, col: 3 } }, node("x", { ...mod, site: { path: "b.go", line: 22, col: 4 } }));
    const t = tree([route("POST /order", node("a", {}, b))]);
    expect(framesTo(t.routes[0], [0, 0])).toEqual([
      { path: "a.go", line: 15, col: 3, label: "POST /order", range: { from: 9, to: 30 } },
      { path: "b.go", line: 22, col: 4, label: "p.b", range: { from: 9, to: 30 } },
      { path: "x.go", line: 10, col: 6, label: "p.x", range: { from: 9, to: 30 } },
    ]);
  });
  it("keeps the declaration line when the call is in another file", () => {
    const t = tree([route("cmd", node("a", {}, node("b")))]);
    expect(framesTo(t.routes[0], [0])[0].line).toBe(10);
  });
});

describe("repeated nodes", () => {
  const t = tree([route("r", node("a", {}, node("b", {}, node("x", { ...mod, repeat: true })), node("c", {}, node("x", mod))))]);
  it("finds where the symbol is expanded", () => {
    expect(firstOccurrence(t.routes[0], "m/p.x", "r0")).toBe("r0.1.0");
  });
  it("opens everything above a key", () => {
    expect([...withAncestors(new Set(["r3"]), "r0.1.0")].sort()).toEqual(["r0", "r0.1", "r3"]);
  });
});

describe("panelMessage", () => {
  const a = (state: Analysis["state"], more: Partial<Analysis> = {}): Analysis => ({ state, stage: "", done: 0, total: 0, startedAt: 0, tookMs: 0, cached: false, mode: "full", languages: [], problems: [], unseen: [], error: "", ...more });
  const full = tree([route("r", node("a", mod))]);
  it("explains every reason for an empty panel differently", () => {
    setLanguages([{ id: "go", name: "Go", extensions: [".go"], tests: ["_test.go"], testStarts: null, testDirs: null, level: 3, experimental: false }]);
    const messages = [
      panelMessage(a("running", { stage: "load" }), null, true),
      panelMessage(a("failed", { error: "boom" }), null, true),
      panelMessage(a("off"), null, false),
      panelMessage(a("off"), null, true),
      panelMessage(a("ready"), tree([]), true),
    ];
    expect(new Set(messages).size).toBe(5);
    expect(messages.every((m) => m)).toBe(true);
    expect(messages[1]).toContain("boom");
    expect(messages[2]).toContain("No Go files");
    expect(panelMessage(a("off"), null, false, true)).toBe("Nothing has changed here.");
  });
  it("is silent when there is something to show", () => {
    expect(panelMessage(a("ready"), full, true)).toBeNull();
    expect(panelMessage(a("ready"), tree([], full.routes), true)).toBeNull();
    expect(panelMessage(a("ready"), { ...tree([]), deleted: [{} as never] }, true)).toBeNull();
  });
});

describe("matchRoutes", () => {
  const t = tree([route("POST /orders", node("handlers.Create", {}, node("svc.Check", {}, node("db.Save", mod)))), route("GET /users", node("handlers.List", mod)), route("consume orders.paid", node("kafka.Paid", mod))]);
  const keys = (q: string) => [...matchRoutes(t.routes, "r", q)!.roots];
  it("is off without a query", () => {
    expect(matchRoutes(t.routes, "r", " ")).toBeNull();
  });
  it("finds by method, path, topic and function, all words in any order", () => {
    expect(keys("orders")).toEqual(["r0", "r2"]);
    expect(keys("orders post")).toEqual(["r0"]);
    expect(keys("list")).toEqual(["r1"]);
    expect(keys("zzz")).toEqual([]);
  });
  it("opens the way to a function that matched inside", () => {
    expect([...matchRoutes(t.routes, "r", "save")!.open]).toEqual(["r0", "r0.0"]);
    expect([...matchRoutes(t.routes, "r", "orders")!.open]).toEqual([]);
  });
});

describe("splitLabel", () => {
  it("parts the method from the path, whose end matters most", () => {
    expect(splitLabel("POST /api/{id}")).toEqual(["POST", "/api/{id}"]);
    expect(splitLabel("/orders.Orders/Create")).toEqual(["", "/orders.Orders/Create"]);
    expect(splitLabel("consume orders.paid")).toBeNull();
    expect(splitLabel("main cmd")).toBeNull();
  });
});

describe("code without routes", () => {
  const changed = (name: string, test = false) => ({ ...node(name).symbol, id: `x:${name}`, name, test, change: "modified" as const, hunkIds: ["h1"] });

  it("is listed with production code first", () => {
    const t = { ...tree([]), apart: [changed("check", true), changed("save")] };
    expect(apartRoutes(t).map((r) => r.entry.label)).toEqual(["save", "check"]);
    expect(visibleRows(apartRoutes(t), "a", new Set()).map((r) => r.key)).toEqual(["a0", "a1"]);
    expect(nodeStatus(apartRoutes(t)[0].root, { h1: true })).toBe("reviewed");
  });

  it("names the languages", () => {
    const l = (id: string, name: string) => ({ id, name, extensions: [`.${id}`], tests: [], testStarts: null, testDirs: null, level: 1, experimental: false });
    setLanguages([l("a", "A"), l("b", "B"), l("c", "C")]);
    const of = (...ids: string[]) => structureOnly(ids.map((id) => ({ id, mode: id === "c" ? "full" : "structure" })));
    expect([of("a", "b", "c"), of("b"), of("c")]).toEqual(["A and B", "B", ""]);
  });
});
