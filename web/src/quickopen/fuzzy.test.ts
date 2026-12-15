import { describe, expect, it } from "vitest";
import { fuzzyScore, rank } from "./fuzzy";

describe("fuzzyScore", () => {
  it("prefers basename and consecutive matches", () => {
    expect(fuzzyScore("create", "svc/create.go")!).toBeGreaterThan(fuzzyScore("create", "cmd/recreate_test.go")!);
  });
  it("matches subsequences", () => {
    expect(fuzzyScore("cr", "svc/create.go")).not.toBeNull();
    expect(fuzzyScore("svcgo", "svc/create.go")).not.toBeNull();
  });
  it("returns null when not all characters match in order", () => {
    expect(fuzzyScore("zzz", "svc/create.go")).toBeNull();
    expect(fuzzyScore("og", "go")).toBeNull();
  });
  it("is case-insensitive", () => {
    expect(fuzzyScore("README", "readme.md")).not.toBeNull();
  });
});

describe("rank", () => {
  it("orders matches best first and drops non-matches", () => {
    expect(rank("create", ["cmd/recreate_test.go", "x.go", "svc/create.go"])).toEqual(["svc/create.go", "cmd/recreate_test.go"]);
  });
  it("returns everything in original order for an empty query", () => {
    expect(rank("", ["b", "a"])).toEqual(["b", "a"]);
  });
  it("puts changed files before others that match as well, but not before better matches", () => {
    const all = ["x/order.go", "y/order.go", "border/z.go"];
    expect(rank("order", all, new Set(["y/order.go"]))).toEqual(["y/order.go", "x/order.go", "border/z.go"]);
    expect(rank("order.go", all, new Set(["border/z.go"]))[0]).toBe("x/order.go");
  });
  it("starts with the changed files", () => {
    expect(rank("", ["a.go", "b.go", "c.go"], new Set(["c.go"]))).toEqual(["c.go", "a.go", "b.go"]);
  });
});
