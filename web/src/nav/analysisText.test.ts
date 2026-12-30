import { describe, expect, it } from "vitest";
import type { Analysis } from "../types";
import { analysisText, incompleteText, withoutProgram } from "./analysisText";

const a = (more: Partial<Analysis>): Analysis => ({ state: "running", stage: "", done: 0, total: 0, startedAt: 1000, tookMs: 0, cached: false, mode: "full", languages: [], problems: [], unseen: [], error: "", ...more });

describe("analysisText", () => {
  it("says what is going on and for how long", () => {
    expect(analysisText(a({ stage: "load" }), 1400)).toBe("Indexing: listing packages, downloading missing modules");
    expect(analysisText(a({ stage: "check", done: 120, total: 340 }), 6200)).toBe("Indexing: checking packages, 120 of 340 · 5 s");
  });
  it("copes with a stage it does not know", () => {
    expect(analysisText(a({ stage: "new" }), 1000)).toBe("Indexing the code");
  });
  it("says how it ended", () => {
    expect(analysisText(a({ state: "ready", tookMs: 7460 }), 0)).toBe("Indexed in 7.5 s");
    expect(analysisText(a({ state: "ready", tookMs: 340, cached: true }), 0)).toBe("Saved index loaded in 0.3 s");
    expect(analysisText(a({ state: "failed", error: "boom" }), 0)).toBe("Not indexed: boom");
  });
});

describe("incompleteText", () => {
  const calls = { package: "PHP", message: "3 of 90 calls", kind: "calls" as const };
  const libraries = { package: "PHP", message: "2 missing", kind: "libraries" as const };
  const broken = { package: "shop", message: "undefined: x" };
  it("says nothing when all is known", () => {
    expect(incompleteText(a({}))).toBe("");
    expect(incompleteText(a({ mode: "structure" }))).toBe("");
    expect(incompleteText(a({ mode: "full", problems: [libraries] }))).toBe("");
  });
  it("tells a missing program from broken code", () => {
    const program = { package: "PHP", message: "not installed", kind: "program" as const };
    expect(incompleteText(a({ mode: "partial", problems: [calls, program] }))).toBe("Some calls could not be followed: a few routes may be missing.");
    expect(withoutProgram([calls, program, { ...program, package: "Java" }])).toBe("PHP and Java");
    expect(analysisText(a({ state: "ready", mode: "structure", tookMs: 3000 }), 0)).toBe("Code read in 3.0 s");
  });
  it("speaks of broken code only when there is some", () => {
    expect(incompleteText(a({ mode: "partial", problems: [calls] }))).toBe("Some calls could not be followed: a few routes may be missing.");
    expect(incompleteText(a({ mode: "partial", problems: [libraries, calls] }))).toContain("Some libraries are missing or out of date");
    expect(incompleteText(a({ mode: "partial", problems: [broken] }))).toBe("⚠ Some code does not compile: routes may be incomplete.");
    expect(incompleteText(a({ mode: "partial", problems: [calls, broken] }))).toContain("does not compile, and some calls could not be followed");
    expect(incompleteText(a({ mode: "ast" }))).toContain("no call graph");
  });
});
