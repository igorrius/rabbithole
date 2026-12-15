import { describe, expect, it } from "vitest";
import { navReducer, type Frame, type Nav } from "./nav";

const f = (path: string, line = 1): Frame => ({ path, line, label: path });
const at = (...stack: Frame[]): Nav => ({ stack, future: [] });

describe("navReducer", () => {
  it("reset replaces the stack, optionally with a whole path", () => {
    expect(navReducer(at(f("a"), f("b")), { type: "reset", frames: [f("c")] })).toEqual(at(f("c")));
    expect(navReducer(at(f("a")), { type: "reset", frames: [f("x"), f("y")] })).toEqual(at(f("x"), f("y")));
  });
  it("push dives one level", () => {
    expect(navReducer(at(f("a")), { type: "push", frame: f("b") })).toEqual(at(f("a"), f("b")));
  });
  it("push of the current place does nothing", () => {
    const s = at(f("a", 5));
    expect(navReducer(s, { type: "push", frame: f("a", 5) })).toBe(s);
    expect(navReducer(s, { type: "push", frame: f("a", 6) }).stack).toHaveLength(2);
  });
  it("to goes up to a breadcrumb and remembers the levels below it", () => {
    const s = at(f("a"), f("b"), f("c"));
    expect(navReducer(s, { type: "to", index: 0 })).toEqual({ stack: [f("a")], future: [f("b"), f("c")] });
    expect(navReducer(s, { type: "to", index: 2 })).toBe(s);
  });
  it("going up returns to the remembered cursor", () => {
    let s = navReducer(at(f("a")), { type: "cursor", line: 42, col: 7 });
    s = navReducer(s, { type: "push", frame: f("b") });
    expect(navReducer(s, { type: "to", index: 0 }).stack).toEqual([{ ...f("a"), line: 42, col: 7 }]);
  });
  it("forward walks the same path down again, one level at a time", () => {
    let s = navReducer(at(f("a"), f("b"), f("c")), { type: "to", index: 1 });
    s = navReducer(s, { type: "to", index: 0 });
    s = navReducer(s, { type: "forward" });
    expect(s).toEqual({ stack: [f("a"), f("b")], future: [f("c")] });
    expect(navReducer(s, { type: "forward" })).toEqual(at(f("a"), f("b"), f("c")));
  });
  it("forward without a way forward does nothing", () => {
    const s = at(f("a"));
    expect(navReducer(s, { type: "forward" })).toBe(s);
  });
  it("a new dive or another file drops the way forward", () => {
    const s = navReducer(at(f("a"), f("b")), { type: "to", index: 0 });
    expect(navReducer(s, { type: "push", frame: f("c") })).toEqual(at(f("a"), f("c")));
    expect(navReducer(s, { type: "reset", frames: [f("d")] })).toEqual(at(f("d")));
  });
  it("cursor keeps the way forward, and identity when nothing changes", () => {
    const s: Nav = { stack: [{ ...f("a", 3), col: 2 }], future: [f("b")] };
    expect(navReducer(s, { type: "cursor", line: 3, col: 2 })).toBe(s);
    expect(navReducer(s, { type: "cursor", line: 9, col: 1 }).future).toEqual([f("b")]);
    const none = at();
    expect(navReducer(none, { type: "cursor", line: 3, col: 1 })).toBe(none);
  });
  it("restore brings back both directions", () => {
    const nav: Nav = { stack: [f("a")], future: [f("b")] };
    expect(navReducer(at(), { type: "restore", nav })).toBe(nav);
  });
});
