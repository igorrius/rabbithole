import { describe, expect, it } from "vitest";
import type { Marker, MarkerKind } from "../types";
import { setLanguages } from "../languages";
import { countByKind, countByPath, dismissedMarkers, notChecked, offAfter, questionAbout, toLookAt, withDone, placesCount } from "./markers";

const kinds: MarkerKind[] = [
  { id: "contract", name: "Contract", about: "", on: true },
  { id: "errors", name: "Errors", about: "", on: false },
  { id: "resources", name: "Resources", about: "", on: true },
];
const marker = (id: string, kind: string, more: Partial<Marker> = {}): Marker => ({ id, kind, path: "a.go", line: 3, hunkId: "h", text: "x is never closed", places: [], total: 0, ...more });
const all = { kinds, markers: [marker("1", "contract"), marker("2", "errors"), marker("3", "contract", { done: "dismissed" }), marker("4", "resources", { done: "commented" })] };

describe("markers", () => {
  it("leaves out kinds that are off and what was dealt with", () => {
    expect(toLookAt(all).map((m) => m.id)).toEqual(["1"]);
    expect(dismissedMarkers(all).map((m) => m.id)).toEqual(["3"]);
  });
  it("counts kinds that are off, too", () => {
    expect([...countByKind(all)]).toEqual([["contract", 1], ["errors", 1]]);
  });
  it("says what could not be checked, and why", () => {
    const problems = [{ package: "shop", message: "go.mod requires go >= 1.99" }];
    expect(notChecked({ mode: "full", problems: [], languages: [] })).toBe("");
    expect(notChecked({ mode: "partial", problems, languages: [] })).toContain("missing tests and neighbors were not looked at");
    expect(notChecked({ mode: "partial", problems: [{ package: "PHP", message: "1 of 9 calls", kind: "calls" }], languages: [] })).toMatch(/^Some calls could not be followed, so/);
    expect(notChecked({ mode: "ast", problems, languages: [] })).toContain("shop: go.mod requires go >= 1.99");
  });
  it("tells a missing program from a language without rules", () => {
    setLanguages([{ id: "cs", name: "C#", extensions: [".cs"], tests: [], testStarts: null, testDirs: null, level: 1, experimental: false }]);
    const languages = [{ id: "cs", mode: "structure" as const }];
    expect(notChecked({ mode: "structure", problems: [], languages })).toBe("The rules about code do not know C# yet.");
    expect(notChecked({ mode: "structure", problems: [{ package: "C#", message: "not installed", kind: "program" }], languages })).toMatch(/^Calls of C# are not known without a language server/);
  });
  it("counts by file", () => {
    expect([...countByPath([marker("1", "errors"), marker("2", "errors"), marker("3", "errors", { path: "b.go" })])]).toEqual([["a.go", 2], ["b.go", 1]]);
  });
  it("turns one kind off or on and leaves the others", () => {
    expect(offAfter(kinds, "contract")).toEqual(["contract", "errors"]);
    expect(offAfter(kinds, "errors")).toEqual([]);
  });
  it("brings a marker back", () => {
    expect(toLookAt(withDone(all, "3", undefined)).map((m) => m.id)).toEqual(["1", "3"]);
  });
  it("tells the guide where the changed thing is used", () => {
    const place = { from: "", to: "", kind: "call" as const, site: { path: "b.go", line: 7, col: 1 }, symbol: { id: "m.B", name: "B", pkg: "m", signature: "", kind: "func" as const, loc: { path: "b.go", line: 5, col: 1 } } };
    expect(questionAbout(marker("1", "contract", { places: [place], total: 3 }))).toContain("x is never closed.\nUsed at: b.go:7 and 2 more places.");
    expect(questionAbout(marker("1", "neighbors", { places: [place], total: 1 }))).toContain("The others call it at: b.go:7.");
    expect(questionAbout(marker("1", "errors"))).not.toContain("Used at");
  });
  it("says what the places are", () => {
    expect(placesCount(marker("1", "contract", { total: 1 }))).toBe("1 place uses it as before");
    expect(placesCount(marker("1", "input", { total: 3 }))).toBe("3 steps on its way");
    expect(placesCount(marker("1", "neighbors", { total: 5 }))).toBe("5 to compare with");
  });
});
