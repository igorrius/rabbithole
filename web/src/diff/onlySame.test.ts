import { describe, expect, it } from "vitest";
import type { DiffDoc, LineMeta } from "./diffDoc";
import { hiddenRuns, withoutHunks } from "./onlySame";

describe("hiddenRuns", () => {
  it("keeps the lines and two around each", () => {
    expect(hiddenRuns(20, [5, 14])).toEqual([{ from: 0, to: 2 }, { from: 8, to: 11 }, { from: 17, to: 19 }]);
  });
  it("joins places that are near each other", () => {
    expect(hiddenRuns(12, [2, 6])).toEqual([{ from: 9, to: 11 }]);
  });
  it("shows a single line, since a separator would take its place", () => {
    expect(hiddenRuns(9, [2, 8])).toEqual([]);
  });
});

describe("withoutHunks", () => {
  it("leaves out the headers of changes, with their numbers", () => {
    const m = (kind: LineMeta["kind"], newNo: number): LineMeta => ({ kind, oldNo: 0, newNo, hunkId: "" });
    const doc: DiffDoc = { text: "a\n@@ x\nb", lineMeta: [m("grey", 1), m("hunk", 0), m("add", 2)], hunkStarts: [1] };
    expect(withoutHunks(doc)).toEqual({ text: "a\nb", lineMeta: [m("grey", 1), m("add", 2)], hunkStarts: [] });
  });
});
