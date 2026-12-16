import { describe, expect, it } from "vitest";
import type { RatedFunction, RouteNode, RouteTree } from "../types";
import { framesOf, nextToRead } from "./start";

const sym = (name: string) => ({ id: `m.${name}`, name, pkg: "m", signature: "", kind: "func" as const, loc: { path: `${name}.go`, line: 5, col: 1 } });
const node = (name: string, children: RouteNode[] = []): RouteNode => ({ symbol: sym(name), site: { path: "", line: 0, col: 0 }, children });
const route = (label: string, root: RouteNode) => ({ entry: { symbol: root.symbol.id, kind: "http", tag: "http", label, site: root.symbol.loc }, root });
const tree = {
  routes: [route("GET /long", node("List", [node("load", [node("pay")])])), route("POST /pay", node("Create", [node("pay")]))],
  tests: [], deleted: [], apart: [], hiddenEntries: 0, hiddenTests: 0, truncated: false, testsTruncated: false,
} as RouteTree;
const rated = (name: string, ...hunkIds: string[]): RatedFunction => ({ ...sym(name), change: "modified", hunkIds, level: "low", reasons: [] });

describe("start here", () => {
  it("goes down the shortest way to a function", () => {
    expect(framesOf(tree, rated("pay")).map((f) => f.label)).toEqual(["POST /pay", "m.pay"]);
  });
  it("opens a function no route leads to", () => {
    expect(framesOf(tree, rated("lonely")).map((f) => f.label)).toEqual(["m.lonely"]);
    expect(framesOf(null, rated("pay")).map((f) => f.label)).toEqual(["m.pay"]);
  });
  it("passes over what is reviewed", () => {
    const list = [rated("a", "1", "2"), rated("b", "2", "3")];
    expect(nextToRead(list, { 1: true, 2: true })?.name).toBe("b");
    expect(nextToRead(list, { 1: true, 2: true, 3: true })).toBeUndefined();
  });
});
