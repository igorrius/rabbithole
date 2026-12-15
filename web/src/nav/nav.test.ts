import { describe, expect, it } from "vitest";
import { navReducer, shownLevels, unrolled, type Frame, type Nav } from "./nav";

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
    expect(navReducer(s, { type: "to", index: 0 }).stack).toEqual([{ ...f("a"), home: 1, line: 42, col: 7 }]);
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

describe("the same place again", () => {
  const push = (nav: Nav, frame: Frame) => navReducer(nav, { type: "push", frame });
  const labels = (nav: Nav) => nav.stack.map((x) => x.label);
  const fn = (path: string, line: number, from: number, to: number): Frame => ({ path, line, label: `${path}@${from}`, range: { from, to } });

  it("adds no level, even when the cursor has moved away from it", () => {
    let nav = push(at(f("a")), f("b", 18));
    for (let i = 0; i < 5; i++) {
      nav = navReducer(nav, { type: "cursor", line: 12, col: 1 }); // the line of the link
      nav = push(nav, f("b", 18));
    }
    expect(labels(nav)).toEqual(["a", "b"]);
    expect(nav.stack[1].line).toBe(18);
  });
  it("is another line of the same declaration too", () => {
    const nav = push(push(at(f("a")), fn("t", 79, 60, 90)), fn("t", 80, 60, 90));
    expect(nav.stack.map((x) => x.line)).toEqual([1, 80]);
  });
  it("goes back up to a level that is in the path already, and forward leads down again", () => {
    const nav = push(at(f("a"), f("b"), f("c")), f("a"));
    expect(labels(nav)).toEqual(["a"]);
    expect(nav.future.map((x) => x.label)).toEqual(["b", "c"]);
  });
  it("does not mix up different places of one file", () => {
    expect(labels(push(at(f("a", 5)), f("a", 50)))).toHaveLength(2);
    expect(labels(push(at(fn("a", 5, 1, 9)), fn("a", 25, 20, 29)))).toHaveLength(2);
  });
  it("is taken out of paths saved before", () => {
    const old = [f("a"), fn("b", 12, 14, 30), fn("b", 12, 14, 30), fn("b", 18, 14, 30)];
    expect(unrolled(old).map((x) => [x.path, x.line])).toEqual([["a", 1], ["b", 18]]);
  });
});

describe("shownLevels", () => {
  it("shows a short path whole", () => {
    expect(shownLevels(4)).toEqual([0, 1, 2, 3]);
  });
  it("folds the middle of a long one", () => {
    expect(shownLevels(9)).toEqual([0, null, 7, 8]);
  });
});
