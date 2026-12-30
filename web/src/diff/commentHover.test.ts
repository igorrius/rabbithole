import { go } from "@codemirror/lang-go";
import { ensureSyntaxTree } from "@codemirror/language";
import { EditorState } from "@codemirror/state";
import { describe, expect, it } from "vitest";
import { commentAround } from "./commentHover";

const doc = ["package a", "", "// One.", "//", "// Two.", "func A() {", "\tx := 1 // trailing", "\t/* a", "\tb */", '\ts := "// no"', "}"].join("\n");
const fresh = EditorState.create({ doc, extensions: [go()] });
ensureSyntaxTree(fresh, doc.length, 10_000); // a new state reads for 20 ms only, too little on a busy computer
const state = fresh.update({}).state;

describe("commentAround", () => {
  it("is the whole comment, from any of its lines", () => {
    for (const n of [3, 4, 5]) expect(commentAround(state, n)).toEqual({ from: 3, to: 5 });
    for (const n of [8, 9]) expect(commentAround(state, n)).toEqual({ from: 8, to: 9 });
  });
  it("is the line for a comment after code", () => {
    expect(commentAround(state, 7)).toEqual({ from: 7, to: 7 });
  });
  it("is nothing without a comment", () => {
    for (const n of [1, 2, 6, 10]) expect(commentAround(state, n)).toBeNull();
  });
});
