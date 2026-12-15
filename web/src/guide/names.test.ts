import { describe, expect, it, vi } from "vitest";
import type { Definition } from "../types";
import { codeNames, createNames, nearLine } from "./names";

const sym = (id: string) => ({ id, name: id, loc: { path: "a.go", line: 1, col: 1 } }) as Definition;

describe("codeNames", () => {
  it("takes what is marked as code, once each, but not places or blocks", () => {
    expect(codeNames("Uses `A`, **`B.C`** and `A`; see `x/a.go:5`.\n\n- `D()`\n\n```go\n`E`\n```")).toEqual(["A", "B.C", "D()"]);
  });
});

describe("nearLine", () => {
  it("takes the place a line mentions, unless the context is known", () => {
    expect(nearLine("x/run.go:57: `Run` and y.go:2", {})).toEqual({ path: "x/run.go", line: 57 });
    expect(nearLine("x/run.go:57", { symbol: "s" })).toEqual({ symbol: "s" });
    expect(nearLine("`Run`", {})).toEqual({});
  });
});

describe("createNames", () => {
  it("asks about every name once for the same context", async () => {
    const ask = vi.fn(async (names: string[]) => Object.fromEntries(names.filter((n) => n !== "no").map((n) => [n, [sym(n)]])));
    const resolve = createNames(ask);
    expect(Object.keys(await resolve(["A", "no"], { symbol: "s" }))).toEqual(["A"]);
    const both = await resolve(["A", "no", "B"], { symbol: "s" });
    expect(Object.keys(both)).toEqual(["A", "B"]);
    await resolve(["A"], { symbol: "other" });
    expect(ask.mock.calls.map((c) => c[0])).toEqual([["A", "no"], ["B"], ["A"]]);
  });
  it("tries again after a failure", async () => {
    const ask = vi.fn().mockRejectedValueOnce(new Error("busy")).mockResolvedValue({ A: [sym("A")] });
    const resolve = createNames(ask);
    expect(await resolve(["A"], {})).toEqual({});
    expect(Object.keys(await resolve(["A"], {}))).toEqual(["A"]);
  });
  it("is not confused by names every object has", async () => {
    const resolve = createNames(async () => ({}));
    expect(Object.keys(await resolve(["constructor", "toString"], {}))).toEqual([]);
  });
});
