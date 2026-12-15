import { describe, expect, it } from "vitest";
import { lineSpans, quote, type Fragment } from "./fragment";
import { offsetsOf, spotAt } from "./textPlace";

const text = 'func f() {\n\tx := "їж" + y\n}';

describe("places in a text", () => {
  it("count lines of the file and bytes", () => {
    expect(spotAt(text, 10, 0)).toEqual({ line: 10, col: 1 });
    expect(spotAt(text, 10, text.indexOf("y"))).toEqual({ line: 11, col: 16 });
    expect(spotAt(text, 10, text.length)).toEqual({ line: 12, col: 2 });
  });
  it("lead back to offsets", () => {
    const y = text.indexOf("y");
    expect(offsetsOf(text, 10, { line: 11, from: 16, to: 17 })).toEqual([y, y + 1]);
    expect(offsetsOf(text, 10, { line: 11, from: 1, to: 0 })).toEqual([text.indexOf("x"), y + 1]); // without indentation
    expect(offsetsOf(text, 10, { line: 9, from: 1, to: 0 })).toBeNull();
    expect(offsetsOf(text, 10, { line: 13, from: 1, to: 0 })).toBeNull();
  });
});

describe("fragments", () => {
  it("are split into lines", () => {
    const f = { from: { line: 3, col: 5 }, to: { line: 5, col: 2 } } as Fragment;
    expect(lineSpans(f)).toEqual([{ line: 3, from: 5, to: 0 }, { line: 4, from: 1, to: 0 }, { line: 5, from: 1, to: 2 }]);
  });
  it("are quoted without the indentation of the place", () => {
    expect(quote("if x {\n\t\ta()\n\n\t}")).toEqual({ text: "if x {\n\ta()\n\n}", more: 0 });
    expect(quote("a\nb\nc\nd", 2)).toEqual({ text: "a\nb", more: 2 });
    expect(quote("a\nb\nc", 2)).toEqual({ text: "a\nb\nc", more: 0 }); // "1 more line" takes a line too
  });
});
