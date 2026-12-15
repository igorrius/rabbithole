import { describe, expect, it } from "vitest";
import { identifierAt } from "./identifier";

describe("identifierAt", () => {
  const line = "x := svc.Create2(ctx, 10)";
  const word = (text: string, offset: number) => {
    const r = identifierAt(text, offset);
    return r && text.slice(r.from, r.to);
  };

  it("finds the identifier around the position", () => {
    expect(identifierAt(line, 11)).toEqual({ from: 9, to: 16 });
  });
  it("includes both edges", () => {
    expect(word(line, 9)).toBe("Create2");
    expect(word(line, 16)).toBe("Create2");
  });
  it("finds nothing between identifiers and in numbers", () => {
    expect(word(line, 3)).toBeNull();
    expect(word(line, 23)).toBeNull();
    expect(word("", 0)).toBeNull();
  });
  it("knows Go's letters go beyond ASCII", () => {
    expect(word("a.їжак_1()", 4)).toBe("їжак_1");
  });
});
