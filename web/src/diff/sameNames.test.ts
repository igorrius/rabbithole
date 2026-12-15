import { EditorState } from "@codemirror/state";
import { describe, expect, it } from "vitest";
import type { FileDiff } from "../types";
import { diffDoc } from "./diffDoc";
import { shownSpans } from "./sameNames";

const fd: FileDiff = {
  path: "a.go", oldPath: "a.go", newPath: "a.go", status: "modified", added: 1, deleted: 1, large: false,
  hunks: [
    {
      id: "h", header: "@@ Max", oldStart: 4, oldLines: 2, newStart: 4, newLines: 2,
      lines: [
        { kind: "del", oldNo: 4, newNo: 0, text: "return Max" },
        { kind: "add", oldNo: 0, newNo: 4, text: 'f("ї", Max)' },
        { kind: "ctx", oldNo: 5, newNo: 5, text: "Max" },
      ],
    },
  ],
};

describe("shownSpans", () => {
  const doc = diffDoc(fd);
  const state = EditorState.create({ doc: doc.text });
  const texts = (...places: [number, number, number][]) =>
    shownSpans(state, doc, places.map(([line, col, end]) => ({ line, col, end }))).map((s) => `${state.doc.lineAt(s.from).number}:${state.sliceDoc(s.from, s.to)}`);
  it("finds the places among deleted lines and after other alphabets", () => {
    expect(texts([4, 9, 12], [5, 1, 4])).toEqual(["3:Max", "4:Max"]);
  });
  it("leaves out places that are not on the screen", () => {
    expect(texts([1, 7, 10], [5, 1, 4])).toEqual(["4:Max"]);
  });
});
