import { describe, expect, it } from "vitest";
import type { CodeSymbol, InputValue } from "../types";
import { endsOf, verdict, wayOf } from "./input";

const symbol: CodeSymbol = { id: "m.F", name: "F", pkg: "m", signature: "", kind: "func", loc: { path: "f.go", line: 3, col: 1 } };
const step = (line: number) => ({ symbol, line });
const value = (more: Partial<InputValue>): InputValue => ({ name: "note", checks: [], ends: [{ sql: "writes orders", steps: [step(1), step(1), step(4)] }], ...more });
const check = (weak = false) => ({ ...step(2), text: "len(note) > 3", weak });

describe("what a request brings", () => {
  it("says how much is known of a value", () => {
    expect(verdict(value({})).text).toBe("nothing checks it");
    expect(verdict(value({ checks: [check(true)] })).text).toBe("only checked for being empty");
    expect(verdict(value({ checks: [check()] })).text).toBe("");
    expect(verdict(value({ kind: "number" })).text).toBe("can only be: number");
    expect(verdict(value({ ends: [{ sql: "reads orders", text: true, steps: [step(1)] }] })).tone).toBe("bad");
    expect(verdict(value({ checks: [check()], ends: [{ sql: "reads orders", text: true, steps: [step(1)] }] })).tone).toBe("warn");
  });
  it("tells a statement and a line once", () => {
    const v = value({ ends: [...value({}).ends, ...value({}).ends, { sql: "reads orders", steps: [step(1)] }] });
    expect(endsOf(v).map((e) => e.sql)).toEqual(["writes orders", "reads orders"]);
    expect(wayOf(v.ends[0].steps).map((s) => s.line)).toEqual([1, 4]);
  });
});
