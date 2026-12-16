import { beforeEach, describe, expect, it } from "vitest";
import { isCode, isTest, languageNames, languageOf, setLanguages } from "./languages";

describe("languages", () => {
  beforeEach(() =>
    setLanguages([
      { id: "go", name: "Go", extensions: [".go"], tests: ["_test.go"] },
      { id: "x", name: "X", extensions: [".x", ".xx"], tests: [".check.x"] },
    ]),
  );

  it("tells the language of a file by its name", () => {
    expect(languageOf("a/b.go")?.id).toBe("go");
    expect(languageOf("a/b.xx")?.id).toBe("x");
    expect(languageOf("go.mod")).toBeUndefined();
    expect(isCode("README.md")).toBe(false);
    expect(languageNames()).toBe("Go or X");
  });

  it("tells tests from other code", () => {
    expect([isTest("a_test.go"), isTest("a.go"), isTest("a.check.x"), isTest("a.x")]).toEqual([true, false, true, false]);
  });

  it("knows nothing before the review is there", () => {
    setLanguages([]);
    expect(isCode("a.go")).toBe(false);
  });
});
