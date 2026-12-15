import { describe, expect, it } from "vitest";
import type { CodeSymbol, Hint, RouteNode } from "../types";
import { hintsByPath, hintsIn, hintsOn } from "./hints";

const h = (path: string, line: number): Hint => ({ id: `${path}${line}`, path, line, hunkId: "h", kind: "risk", text: "x" });
const node = (path: string, from: number, to: number, repeat = false): RouteNode => ({
  symbol: { loc: { path, line: from + 1, col: 1, startLine: from, endLine: to } } as CodeSymbol,
  site: { path, line: 1, col: 1 }, change: "modified", repeat,
});
const all = [h("a.go", 5), h("a.go", 30), h("b.go", 5)];

describe("hints", () => {
  it("belong to the declaration that contains the line", () => {
    expect(hintsIn(node("a.go", 5, 10), all).map((x) => x.line)).toEqual([5]);
    expect(hintsIn(node("a.go", 6, 10), all)).toEqual([]);
    expect(hintsIn(node("b.go", 1, 100), all).map((x) => x.path)).toEqual(["b.go"]);
  });
  it("show once when a declaration is repeated in the tree", () => {
    expect(hintsIn(node("a.go", 1, 100, true), all)).toEqual([]);
  });
  it("show on a closed row for what is inside it", () => {
    const tree = { ...node("c.go", 1, 9), children: [{ ...node("c.go", 10, 19), children: [node("a.go", 1, 10)] }] };
    expect(hintsOn(tree, all, false).map((x) => x.line)).toEqual([5]);
    expect(hintsOn(tree, all, true)).toEqual([]);
  });
  it("are counted per file", () => {
    expect(hintsByPath(all)).toEqual(new Map([["a.go", 2], ["b.go", 1]]));
  });
});
