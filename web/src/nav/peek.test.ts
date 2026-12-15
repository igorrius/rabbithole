import { describe, expect, it } from "vitest";
import { peek } from "./peek";

const lines = (n: number) => Array.from({ length: n }, (_, i) => `line ${i + 1}`).join("\n");

describe("peek", () => {
  it("shows short code whole", () => {
    expect(peek(lines(18))).toEqual({ text: lines(18), more: 0 });
  });
  it("shows the beginning of long code and how much is left", () => {
    expect(peek(lines(60))).toEqual({ text: lines(15), more: 45 });
  });
  it("does not hide just a few lines", () => {
    expect(peek(lines(17)).more).toBe(0);
  });
  it("keeps the code in sight under a long comment", () => {
    const p = peek([...Array(40).fill("// about it"), "func F() {", "\tbody()", "}"].join("\n"));
    expect(p.text.split("\n")).toEqual([...Array(8).fill("// about it"), "// …", "func F() {", "\tbody()", "}"]);
    expect(p.more).toBe(0);
  });
});
