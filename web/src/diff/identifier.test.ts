import { describe, expect, it } from "vitest";
import { identifierAt, identifiers, qualifierOf } from "./identifier";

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

describe("identifiers", () => {
  it("lists every identifier of a text", () => {
    expect(identifiers("a.B(1x, c)").map((r) => "a.B(1x, c)".slice(r.from, r.to))).toEqual(["a", "B", "c"]);
  });
});

describe("qualifierOf", () => {
  const of = (text: string, name: string) => {
    const r = qualifierOf(text, text.indexOf(name));
    return r && text.slice(r.from, r.to);
  };
  it("finds the name before the dot", () => {
    expect(of("MustInvoke[app.Service](i)", "Service")).toBe("app");
  });
  it("ignores names that are not first in the chain, and plain names", () => {
    expect(of("a.b.Service", "Service")).toBeNull();
    expect(of("f().Service", "Service")).toBeNull();
    expect(of("x Service", "Service")).toBeNull();
  });
});
