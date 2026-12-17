import { describe, expect, it } from "vitest";
import { expandDoc, wholeDoc } from "../diff/expand";
import type { CodeSymbol, FileContext, FileDiff, LinkedSymbol } from "../types";
import { annotationsFor, foldsFor } from "./annotations";

// Function A spans lines 1..40 of a.go; the hunk covers 20..22 with 21 added and one line deleted.
const text = Array.from({ length: 60 }, (_, i) => `n${i + 1}`).join("\n");
const fd: FileDiff = {
  path: "a.go", oldPath: "a.go", newPath: "a.go", status: "modified", added: 1, deleted: 1, large: false,
  hunks: [{
    id: "h", header: "@@", oldStart: 20, oldLines: 3, newStart: 20, newLines: 3,
    lines: [
      { kind: "ctx", oldNo: 20, newNo: 20, text: "n20" },
      { kind: "del", oldNo: 21, newNo: 0, text: "gone" },
      { kind: "add", oldNo: 0, newNo: 21, text: "n21" },
      { kind: "ctx", oldNo: 22, newNo: 22, text: "n22" },
    ],
  }],
};
const sym = (name: string, line = 1, endLine = line): CodeSymbol => ({
  id: `m/p.${name}`, name, pkg: "m/p", signature: "", kind: "func", loc: { path: "a.go", line, col: 1, startLine: line, endLine },
});
const link = (name: string, line: number, more: Partial<LinkedSymbol> = {}): LinkedSymbol => ({
  from: "", to: "", kind: "call", site: { path: "a.go", line, col: 1 }, symbol: sym(name), ...more,
});
const ctx = (calls: LinkedSymbol[], callers: LinkedSymbol[] = []): FileContext => ({
  symbols: [{ symbol: sym("A", 1, 40), change: "modified", callers, callersTotal: callers.length, calls, similar: [] }],
});
const whole = expandDoc(fd, text, [{ from: 1, to: 40 }]);
const summary = (c: FileContext, doc = whole) => annotationsFor(c, doc).map((a) => `${a.kind}@${doc.lineMeta[a.index].newNo} ${a.items.map((i) => i.symbol.name).join(",")}`);

describe("annotationsFor", () => {
  it("puts callers under the signature even when it is outside the hunks", () => {
    expect(summary(ctx([], [link("main", 5)]))).toEqual(["callers@1 main"]);
  });
  it("puts callers from the same file first, keeping the order otherwise", () => {
    const away = (name: string, line: number) => link(name, line, { site: { path: "b.go", line, col: 1 } });
    expect(summary(ctx([], [away("x", 3), link("main", 50), away("y", 9), link("run", 45)]))).toEqual(["callers@1 main,run,x,y"]);
  });
  it("adds no caller line without callers", () => {
    expect(summary(ctx([]))).toEqual([]);
  });
  it("offers blocks only for calls on added lines", () => {
    expect(summary(ctx([link("unchanged", 20), link("added", 21), link("grey", 30)]))).toEqual(["block@21 added"]);
  });
  it("offers the same callee once per line and skips recursion and plain uses", () => {
    expect(summary(ctx([link("b", 21), link("b", 21), link("c", 21), link("A", 21), link("T", 21, { kind: "use" })]))).toEqual(["block@21 b,c"]);
  });
  it("offers a type definition once per function, at its first use on an added line", () => {
    const type = (name: string, line: number) => link(name, line, { kind: "use", symbol: { ...sym(name), kind: "type" } });
    const two: FileDiff = { ...fd, hunks: [{ ...fd.hunks[0], lines: [{ kind: "add", oldNo: 0, newNo: 20, text: "n20" }, { kind: "add", oldNo: 0, newNo: 21, text: "n21" }] }] };
    const c = ctx([type("T", 20), link("b", 20), type("T", 21), link("b", 21), type("U", 30)]);
    expect(summary(c, expandDoc(two, text, [{ from: 1, to: 40 }]))).toEqual(["block@20 b,T", "block@21 b"]);
  });
  it("skips a signature that is not visible", () => {
    expect(summary(ctx([], [link("main", 5)]), expandDoc(fd, text, []))).toEqual([]);
  });
  it("ignores call sites in other files", () => {
    expect(summary(ctx([link("b", 21, { site: { path: "b.go", line: 21, col: 1 } })]))).toEqual([]);
  });
});

describe("foldsFor", () => {
  const lines = (keep: number[], opened: number[] = [], doc = whole) =>
    foldsFor(doc, new Set(keep), new Set(opened)).map((f) => `${doc.lineMeta[f.from].newNo}-${doc.lineMeta[f.to].newNo}`);
  it("folds long unchanged runs but keeps lines next to the hunk and kept lines", () => {
    expect(lines([1])).toEqual(["2-16", "26-40"]);
  });
  it("splits around kept lines and leaves short pieces open", () => {
    expect(lines([1, 14])).toEqual(["2-13", "26-40"]);
  });
  it("does not fold runs of 12 lines or less", () => {
    expect(lines([], [], expandDoc(fd, text, [{ from: 8, to: 19 }]))).toEqual([]);
  });
  it("leaves a fold open once one of its lines was opened", () => {
    expect(lines([1], [5])).toEqual(["26-40"]);
  });
  it("never folds a file shown without a diff", () => {
    expect(lines([], [], expandDoc(null, text, []))).toEqual([]);
  });
  it("points to code that a new function looks like, under its signature", () => {
    const like = [{ symbol: sym("Old", 90, 95), score: 0.8 }];
    const a = annotationsFor({ symbols: [{ symbol: sym("A", 1, 40), change: "added", callers: [], callersTotal: 0, calls: [], similar: like }] }, whole);
    expect(a.map((x) => [x.kind, x.similar])).toEqual([["similar", like]]);
  });
});

it("folds nothing in a file shown whole", () => {
  expect(foldsFor(wholeDoc(fd, text), new Set(), new Set())).toEqual([]);
});
