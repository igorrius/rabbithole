import { describe, expect, it } from "vitest";
import { fileMark, toggleFile } from "./reviewed";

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
