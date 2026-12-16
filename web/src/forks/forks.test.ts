import { describe, expect, it } from "vitest";
import type { Frame } from "../nav/nav";
import type { RatedFunction, RouteNode, RouteTree } from "../types";
import { forksOf, functionAt, mapOf, neverOpened, nextStep, stepText, whyText } from "./forks";

const loc = (name: string) => ({ path: `${name}.go`, line: 5, col: 6, startLine: 4, endLine: 20 });
const sym = (name: string) => ({ id: `m.${name}`, name, pkg: "m", signature: "", kind: "func" as const, loc: loc(name) });
let line = 10;
const node = (name: string, changed: boolean, children: RouteNode[] = []): RouteNode => ({
  symbol: sym(name), site: { path: "x.go", line: line++, col: 1 }, children, ...(changed ? { change: "modified" as const, hunkIds: [name] } : {}),
});
const tree = (...roots: RouteNode[]) =>
  ({ routes: roots.map((root) => ({ entry: { symbol: root.symbol.id, kind: "http", tag: "http", label: root.symbol.name, site: root.symbol.loc }, root })), tests: [], deleted: [], apart: [], hiddenEntries: 0, hiddenTests: 0, truncated: false, testsTruncated: false }) as RouteTree;
const rated = (name: string, level: RatedFunction["level"] = "low", ...reasons: string[]): RatedFunction => ({ ...sym(name), change: "modified", hunkIds: [name], level, reasons });
const frame = (name: string): Frame => ({ path: `${name}.go`, line: 7, label: name });

// handle → check, mid → save, pay;  list → save
const routes = tree(
  node("handle", true, [node("check", true), node("mid", false, [node("save", true), node("pay", true)])]),
  node("list", false, [{ ...node("save", true), repeat: true }]),
);
const map = mapOf(routes, [rated("pay", "high", "touches money"), rated("handle"), rated("save", "medium"), rated("check"), rated("alone")]);
const names = (ids: string[]) => new Set(ids.map((n) => `m.${n}`));
const forks = (at: string, opened: string[], reviewed: Record<string, boolean> = {}) => forksOf(map, `m.${at}`, names(opened), reviewed).map((f) => `${f.fn.symbol.name}${f.left ? ` ${f.left}` : ""}`);
const step = (stack: string[], opened: string[], reviewed: Record<string, boolean> = {}) => {
  const s = nextStep(map, stack.map(frame), `m.${stack[stack.length - 1]}`, names(opened), reviewed);
  return s && `${s.kind}${s.kind === "back" ? ` ${s.index}` : ""} ${s.to.symbol.name}`;
};

describe("forks", () => {
  it("lists the ways down, the riskiest first, with what is left there", () => {
    expect(forks("handle", ["handle"])).toEqual(["mid 2", "check 1"]);
    expect(forks("mid", ["handle"])).toEqual(["pay 1", "save 1"]);
    expect(forks("pay", [])).toEqual([]);
  });
  it("puts ways that are done to the end", () => {
    expect(forks("handle", ["save", "pay"])).toEqual(["check 1", "mid"]);
    expect(forks("mid", [], { pay: true })).toEqual(["save 1", "pay"]);
  });
  it("tells why, also for code that only leads there", () => {
    const [mid] = forksOf(map, "m.handle", new Set(), {});
    expect(mid.why).toEqual(["leads to pay: touches money"]);
  });
  it("does not go round in circles", () => {
    const a = node("a", true, [node("b", true, [{ ...node("a", true), repeat: true }])]);
    expect(forksOf(mapOf(tree(a), []), "m.b", new Set(), {}).map((f) => f.left)).toEqual([1]);
  });
});

describe("the next step", () => {
  it("goes deeper, then back to what was left, then on to what no route leads to", () => {
    expect(step(["handle"], ["handle"])).toBe("deeper mid");
    expect(step(["handle", "mid"], ["handle"])).toBe("deeper pay");
    expect(step(["handle", "mid", "pay"], ["handle", "pay"])).toBe("back 1 save");
    expect(step(["handle", "mid", "save"], ["handle", "pay", "save"])).toBe("back 0 check");
    expect(step(["handle", "check"], ["handle", "pay", "save", "check"])).toBe("start alone");
    expect(step(["alone"], ["handle", "pay", "save", "check", "alone"])).toBeNull();
  });
  it("comes back from code outside of the routes", () => {
    const s = nextStep(map, [frame("handle")], null, names(["handle"]), {});
    expect(s?.kind === "back" && [s.index, s.to.symbol.name]).toEqual([0, "mid"]);
  });
  it("takes what is reviewed for seen", () => {
    expect(step(["handle"], [], { handle: true, check: true, pay: true, save: true })).toBe("start alone");
  });
  it("does not offer the place one is at", () => {
    expect(step(["alone"], ["handle", "pay", "save", "check"])).toBeNull();
  });
});

it("finds the function around a line", () => {
  expect(functionAt(map, "mid.go", 12)?.symbol.name).toBe("mid");
  expect(functionAt(map, "mid.go", 21)).toBeNull();
});

it("knows what was never opened, the riskiest first", () => {
  expect(neverOpened(map, names(["handle"]), { save: true }).map((f) => f.symbol.name)).toEqual(["pay", "check", "alone"]);
});

it("says in a sentence where a step leads and why", () => {
  const text = (stack: string[], opened: string[]) => stepText(nextStep(map, stack.map(frame), `m.${stack[stack.length - 1]}`, names(opened), {})!);
  expect(text(["handle"], ["handle"])).toMatch(/^mid is called here, line \d+, and leads to changed code$/);
  expect(text(["handle", "mid", "pay"], ["handle", "pay"])).toMatch(/^save is changed and is called back in mid, line \d+$/);
  expect(text(["alone"], [])).toBe("pay is the riskiest changed function you have not opened yet");
  expect(forksOf(map, "m.handle", new Set(), {}).map(whyText)).toEqual(["leads to pay: touches money", "changed"]);
});
