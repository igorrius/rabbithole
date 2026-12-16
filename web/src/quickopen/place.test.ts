import { describe, expect, it } from "vitest";
import { byPath, parsePlace } from "./place";

describe("parsePlace", () => {
  const at = (path: string, line = 0, col?: number) => ({ path, line, ...(col ? { col } : {}) });
  it.each([
    ["create", at("create")],
    ["  svc/create.go ", at("svc/create.go")],
    ["/home/me/shop/svc/create.go:12", at("/home/me/shop/svc/create.go", 12)],
    ["svc/create.go:12:5", at("svc/create.go", 12, 5)],
    ["svc/create.go:12-20", at("svc/create.go", 12)],
    ["create.go:12:5: undefined: x", at("create.go", 12, 5)],
    ["/home/me/shop/main.go:31 +0x1d", at("/home/me/shop/main.go", 31)],
    ["`svc/create.go:12`", at("svc/create.go", 12)],
    ["(svc/create.go:12)", at("svc/create.go", 12)],
    ["@svc/create.go#L12-20", at("svc/create.go", 12)],
    ["C:\\work\\shop\\svc\\create.go:12", at("C:/work/shop/svc/create.go", 12)],
    ["file:///home/me/a%20b/create.go#L3", at("/home/me/a b/create.go", 3)],
    ["vscode://file/home/me/shop/create.go:12:5", at("/home/me/shop/create.go", 12, 5)],
    ["https://github.com/o/shop/blob/fix/totals/svc/create.go#L12-L20", at("/o/shop/blob/fix/totals/svc/create.go", 12)],
    ["https://github.com/o/shop/blob/main/README.md?plain=1#L7C3-L8C1", at("/o/shop/blob/main/README.md", 7, 3)],
    ["https://gitlab.example.com/a/b/-/blob/main/svc/create.go?ref_type=heads#L12-20", at("/a/b/-/blob/main/svc/create.go", 12)],
  ])("reads %s", (text, want) => expect(parsePlace(text)).toEqual(want));

  it("does not stumble while the line is being typed", () => {
    for (const t of ["create.go:", "create.go#", "create.go#L"]) expect(parsePlace(t)).toEqual(at("create.go"));
  });
  it("survives text that only looks like a link", () => {
    expect(parsePlace("https://").line).toBe(0);
    expect(parsePlace("https://x.org/%zz/a.go#L2")).toEqual(at("/%zz/a.go", 2));
  });
});

describe("byPath", () => {
  const paths = ["main.go", "cmd/main.go", "svc/create.go", "old/svc/create.go", "svc/recreate.go"];
  it("finds the file of an absolute path, the longest match first", () => {
    expect(byPath("/home/me/shop/cmd/main.go", paths)).toEqual(["cmd/main.go", "main.go"]);
  });
  it("prefers the whole path to one that only ends alike", () => {
    expect(byPath("/shop/svc/create.go", ["old/svc/create.go", "svc/create.go"])).toEqual(["svc/create.go", "old/svc/create.go"]);
  });
  it("finds files by the end of their path", () => {
    expect(byPath("create.go", paths)).toEqual(["svc/create.go", "old/svc/create.go"]);
    expect(byPath("./svc/recreate.go", paths)).toEqual(["svc/recreate.go"]);
  });
  it("puts changed files first among equals", () => {
    expect(byPath("create.go", paths, new Set(["old/svc/create.go"]))).toEqual(["old/svc/create.go", "svc/create.go"]);
  });
  it("finds nothing for a part of a name", () => {
    expect(byPath("create", paths)).toEqual([]);
    expect(byPath("", paths)).toEqual([]);
  });
});
