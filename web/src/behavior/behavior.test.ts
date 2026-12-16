import { describe, expect, it } from "vitest";
import type { BehaviorRoute, Effect } from "../types";
import { groupsOf, shortened } from "./behavior";

const at = { id: "m.F", name: "F", pkg: "m", signature: "", kind: "func" as const, loc: { path: "f.go", line: 3, col: 1 } };
const effect = (text: string, kind = "database"): Effect => ({ kind, text, at, line: 5 });
const route = (label: string, status: BehaviorRoute["status"], gained: Effect[], lost: Effect[] = []): BehaviorRoute => ({ entry: { symbol: label, kind: "http", tag: "http", label, site: at.loc }, status, gained, lost });

describe("what entry points do differently", () => {
  it("tells the same difference once", () => {
    const groups = groupsOf([route("a", "changed", [effect("reads x"), effect("writes x")]), route("b", "changed", [effect("writes x"), effect("reads x")]), route("c", "changed", [effect("reads x")]), route("d", "new", []), route("e", "new", [])]);
    expect(groups.map((g) => g.routes.map((r) => r.entry.label).join())).toEqual(["a,b", "c", "d", "e"]);
  });
  it("starts with what matters most", () => {
    const [g] = groupsOf([route("a", "changed", [effect("reads the environment variable X", "setting"), effect("reads x"), effect("writes x"), effect("sends messages", "message")])]);
    expect(g.gained.map((e) => e.text)).toEqual(["sends messages", "writes x", "reads x", "reads the environment variable X"]);
  });
  it("folds a long list of what is only read", () => {
    const reads = ["a", "b", "c", "d", "e"].map((t) => effect(`reads ${t}`));
    expect(shortened([effect("writes x"), ...reads])).toEqual({ shown: [effect("writes x"), ...reads.slice(0, 2)], more: 3 });
    expect(shortened(reads.slice(0, 4))).toEqual({ shown: reads.slice(0, 4), more: 0 });
  });
});
