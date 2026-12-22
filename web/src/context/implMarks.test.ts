import { describe, expect, it } from "vitest";
import { diffDoc } from "../diff/diffDoc";
import type { CodeSymbol, FileDiff, ImplementedMark } from "../types";
import { implMarks, implText } from "./implMarks";

const lines = ["type Store interface {", "\tPut()", "}"];
const fd: FileDiff = {
  path: "a.go", oldPath: "a.go", newPath: "a.go", status: "added", added: 3, deleted: 0, large: false,
  hunks: [{ id: "h", header: "@@", oldStart: 0, oldLines: 0, newStart: 1, newLines: 3, lines: lines.map((text, i) => ({ kind: "add", oldNo: 0, newNo: i + 1, text })) }],
};
const sym = (name: string, line: number): CodeSymbol => ({ id: `m/memory.${name}`, name, pkg: "m/memory", signature: "", kind: "type", loc: { path: "a.go", line, col: 1 } });
const mark = (line: number, total = 1, tests = false): ImplementedMark => ({ symbol: sym("Store", line), first: sym("Memory", 9), total, tests });

describe("implMarks", () => {
  it("stand at the lines that are shown, one at each", () => {
    expect(implMarks([mark(1), mark(1, 5), mark(2), mark(40)], diffDoc(fd)).map((m) => m.mark.symbol.loc.line)).toEqual([1, 2]);
  });
  it("name the only implementation and count several", () => {
    expect(implText(mark(1))).toBe("implemented by memory.Memory");
    expect(implText(mark(1, 3))).toBe("3 implementations");
    expect(implText(mark(1, 2, true))).toBe("2 implementations, in tests");
  });
});
