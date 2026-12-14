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
});
