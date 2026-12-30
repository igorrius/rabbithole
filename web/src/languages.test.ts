import { beforeEach, describe, expect, it } from "vitest";
import { hasLinks, isCode, isTest, languageNames, languageOf, noLinks, setAnalyzed, setLanguages } from "./languages";

describe("languages", () => {
  beforeEach(() =>
    setLanguages([
      { id: "go", name: "Go", extensions: [".go"], tests: ["_test.go"], testStarts: null, testDirs: null, level: 3, experimental: false },
      { id: "x", name: "X", extensions: [".x", ".xx"], tests: [".check.x"], testStarts: ["check_"], testDirs: ["checks"], level: 1, experimental: true },
    ]),
  );

  it("tells the language of a file by its name", () => {
    expect(languageOf("a/b.go")?.id).toBe("go");
    expect(languageOf("a/b.xx")?.id).toBe("x");
    expect(languageOf("go.mod")).toBeUndefined();
    expect(isCode("README.md")).toBe(false);
    expect(languageNames()).toBe("Go");
  });

  it("tells tests from other code", () => {
    expect([isTest("a_test.go"), isTest("a.go"), isTest("a.check.x"), isTest("a.x")]).toEqual([true, false, true, false]);
    expect([isTest("a/check_a.x"), isTest("checks/b/a.x"), isTest("a/recheck_a.x"), isTest("checks/a.go")]).toEqual([true, true, false, false]);
  });

  it("says where names cannot be followed", () => {
    expect([hasLinks("a.go"), hasLinks("a.x"), hasLinks("a.md")]).toEqual([true, false, false]);
    expect([noLinks("a.go"), noLinks("a.x"), noLinks("a.md")]).toEqual(["", "What names stand for is not known yet in X", "Names are known in Go files only"]);
  });

  it("names several languages as people do", () => {
    const l = (id: string, name: string) => ({ id, name, extensions: [`.${id}`], tests: [], testStarts: null, testDirs: null, level: 3, experimental: false });
    setLanguages([l("a", "A"), l("b", "B"), l("c", "C")]);
    expect(languageNames()).toBe("A, B or C");
  });

  it("knows less of a language that was analyzed without its program", () => {
    setLanguages([
      { id: "go", name: "Go", extensions: [".go"], tests: [], testStarts: null, testDirs: null, level: 3, experimental: false },
      { id: "ts", name: "TS", extensions: [".ts"], tests: [], testStarts: null, testDirs: null, level: 2, experimental: true },
    ]);
    expect(hasLinks("a.ts")).toBe(true);
    setAnalyzed([{ id: "ts", mode: "structure" }]);
    expect([hasLinks("a.ts"), hasLinks("a.go"), languageNames()]).toEqual([false, true, "Go"]);
    expect(noLinks("a.ts")).toContain("without its program");
    setAnalyzed([]);
  });

  it("knows a language whose tests have no names of their own, such as Rust", () => {
    setLanguages([{ id: "rs", name: "Rust", extensions: [".rs"], tests: null, testStarts: null, testDirs: ["tests"], level: 2, experimental: true }]);
    expect([isTest("src/main.rs"), isTest("tests/api.rs")]).toEqual([false, true]);
  });

  it("knows nothing before the review is there", () => {
    setLanguages([]);
    expect(isCode("a.go")).toBe(false);
  });
});
