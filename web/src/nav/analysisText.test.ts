import { describe, expect, it } from "vitest";
import type { Analysis } from "../types";
import { analysisText } from "./analysisText";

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
