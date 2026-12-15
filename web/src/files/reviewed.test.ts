import { describe, expect, it } from "vitest";
import { fileMark, nextToReview, toggleFile } from "./reviewed";

describe("fileMark", () => {
  it("tells untouched, partly and fully reviewed files apart", () => {
    expect(fileMark(["a", "b"], {})).toEqual({ state: "none", text: "●" });
    expect(fileMark(["a", "b"], { b: true, other: true })).toEqual({ state: "part", text: "1/2" });
    expect(fileMark(["a", "b"], { a: true, b: true })).toEqual({ state: "done", text: "✓" });
  });
  it("does not call a file without changes to review done", () => {
    expect(fileMark([], {}).state).toBe("none");
  });
});

describe("toggleFile", () => {
  it("marks what is left", () => {
    expect(toggleFile(["a", "b", "c"], { b: true })).toEqual({ ids: ["a", "c"], on: true });
  });
  it("unmarks a file that is done", () => {
    expect(toggleFile(["a", "b"], { a: true, b: true })).toEqual({ ids: ["a", "b"], on: false });
  });
});

describe("nextToReview", () => {
  const file = (path: string, ...hunks: string[]) => ({ path, hunks });
  const files = [file("README.md", "r"), file("b/x.go", "x"), file("a/y.go", "y1", "y2"), file("a/logo.png"), file("a/z.go", "z")];
  it("follows the order of the tree: folders first", () => {
    expect(nextToReview(files, "a/y.go", { y1: true, y2: true })).toBe("a/z.go");
    expect(nextToReview(files, "a/z.go", {})).toBe("b/x.go");
    expect(nextToReview(files, "b/x.go", {})).toBe("README.md");
  });
  it("leaves out what is reviewed and what has no changes to read", () => {
    expect(nextToReview(files, "a/y.go", { z: true, x: true })).toBe("README.md");
  });
  it("starts over at the end, also with a file that is done in part", () => {
    expect(nextToReview(files, "README.md", { r: true, y1: true })).toBe("a/y.go");
  });
  it("is null when everything is reviewed", () => {
    expect(nextToReview(files, "b/x.go", { r: true, x: true, y1: true, y2: true, z: true })).toBeNull();
  });
});
