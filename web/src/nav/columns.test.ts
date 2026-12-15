import { describe, expect, it } from "vitest";
import { byteCol, utf16Col } from "./columns";

describe("columns", () => {
  const go = '\tlog("кількість", req.Qty)';
  it("counts bytes before the position", () => {
    expect(byteCol(go, 0)).toBe(1);
    // 9 Cyrillic letters take 18 bytes.
    expect(byteCol(go, go.indexOf("req"))).toBe(go.indexOf("req") + 9 + 1);
  });
  it("handles surrogate pairs", () => {
    const s = 'x := "🐇" + y';
    expect(byteCol(s, s.indexOf("y"))).toBe(s.indexOf("y") + 2 + 1); // 4 bytes, 2 UTF-16 units
  });
  it("round-trips at every character", () => {
    for (const s of [go, 'a🐇b"ї"', ""]) {
      let i = 0;
      for (const ch of s) {
        expect(utf16Col(s, byteCol(s, i))).toBe(i);
        i += ch.length;
      }
      expect(utf16Col(s, byteCol(s, s.length))).toBe(s.length);
    }
  });
  it("clamps columns past the end", () => {
    expect(utf16Col("ab", 99)).toBe(2);
  });
});
