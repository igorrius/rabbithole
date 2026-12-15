import { describe, expect, it } from "vitest";
import { navReducer, type Frame } from "./nav";

const f = (path: string, line = 1): Frame => ({ path, line, label: path });

describe("navReducer", () => {
  it("reset replaces the stack, optionally with a whole path", () => {
    expect(navReducer([f("a"), f("b")], { type: "reset", frames: [f("c")] })).toEqual([f("c")]);
    expect(navReducer([f("a")], { type: "reset", frames: [f("x"), f("y")] })).toEqual([f("x"), f("y")]);
  });
  it("push dives one level", () => {
    expect(navReducer([f("a")], { type: "push", frame: f("b") })).toEqual([f("a"), f("b")]);
  });
  it("push of the current place does nothing", () => {
    const s = [f("a", 5)];
    expect(navReducer(s, { type: "push", frame: f("a", 5) })).toBe(s);
    expect(navReducer(s, { type: "push", frame: f("a", 6) })).toHaveLength(2);
  });
  it("back returns to the remembered cursor line", () => {
    let s = navReducer([f("a", 1)], { type: "cursor", line: 42, col: 7 });
    s = navReducer(s, { type: "push", frame: f("b") });
    expect(navReducer(s, { type: "back" })).toEqual([{ ...f("a"), line: 42, col: 7 }]);
  });
  it("back keeps the last frame", () => {
    const s = [f("a")];
    expect(navReducer(s, { type: "back" })).toBe(s);
    expect(navReducer([], { type: "back" })).toEqual([]);
  });
  it("to cuts the stack at a breadcrumb", () => {
    const s = [f("a"), f("b"), f("c")];
    expect(navReducer(s, { type: "to", index: 1 })).toEqual([f("a"), f("b")]);
    expect(navReducer(s, { type: "to", index: 2 })).toBe(s);
  });
  it("cursor keeps identity when nothing changes", () => {
    const s = [{ ...f("a", 3), col: 2 }];
    expect(navReducer(s, { type: "cursor", line: 3, col: 2 })).toBe(s);
    expect(navReducer([], { type: "cursor", line: 3, col: 1 })).toEqual([]);
  });
});
