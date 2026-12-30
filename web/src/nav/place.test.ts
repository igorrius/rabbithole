import { describe, expect, it } from "vitest";
import type { Frame } from "./nav";
import { restorePlace, type Place } from "./place";

const f = (path: string, line = 5): Frame => ({ path, line, label: path, range: { from: 1, to: 9 } });
const saved = (more: Partial<Place> = {}): Place => ({
  v: 1, head: "h1", tabs: ["a.go", "lib.go"], stack: [f("a.go"), f("lib.go")], future: [f("b.go")], blocks: ["x>y"], bottom: "report", ...more,
});
const files = ["a.go", "b.go"];

describe("restorePlace", () => {
  it("brings everything back for the same commit, also files outside the review", () => {
    const s = saved();
    expect(restorePlace(s, "h1", files)).toEqual(s);
  });
  it("shortens a path that goes in circles", () => {
    const r = restorePlace(saved({ stack: [f("a.go"), f("lib.go", 5), f("lib.go", 9), f("lib.go", 5)] }), "h1", files)!;
    expect(r.stack.map((x) => x.path)).toEqual(["a.go", "lib.go"]);
  });
  it("keeps the whole way when the code has changed, without files that are gone", () => {
    const way = [f("a.go"), f("gone.go"), f("lib.go")];
    const r = restorePlace(saved({ tabs: ["gone.go", "a.go", "lib.go"], stack: way, future: [f("gone.go"), f("b.go")] }), "h2", [...files, "lib.go"])!;
    expect(r.tabs).toEqual(["a.go", "lib.go"]);
    expect(r.stack.map((x) => x.path)).toEqual(["a.go", "lib.go"]);
    expect(r.future.map((x) => x.path)).toEqual(["b.go"]);
    expect(r.blocks).toEqual(["x>y"]);
  });
  it("goes up to the last file that is still there", () => {
    expect(restorePlace(saved(), "h2", files)!.stack.map((x) => x.path)).toEqual(["a.go"]);
  });
  it("remembers the functions one has been to, until they may have changed", () => {
    expect(restorePlace(saved({ opened: ["m.A"] }), "h1", files)!.opened).toEqual(["m.A"]);
    const at = { id: "m.B", path: "a.go", from: 1, to: 9 }; // the server has left it in
    expect(restorePlace(saved({ opened: ["m.A", at] }), "h2", files)!.opened).toEqual([at]);
  });
  it("opens the last tab left if no level of the dive is", () => {
    const r = restorePlace(saved({ tabs: ["b.go"], stack: [f("lib.go")] }), "h2", files)!;
    expect(r.stack).toEqual([{ path: "b.go", line: 0, label: "b.go" }]);
  });
  it("gives nothing for a first visit, broken or newer data", () => {
    expect(restorePlace(null, "h1", files)).toBeNull();
    expect(restorePlace({ v: 2 }, "h1", files)).toBeNull();
    expect(restorePlace({ v: 1, head: "h1", tabs: "a.go" }, "h1", files)).toBeNull();
    expect(restorePlace(saved({ stack: [{ line: 1 } as never] }), "h1", files)).toBeNull();
  });
});
