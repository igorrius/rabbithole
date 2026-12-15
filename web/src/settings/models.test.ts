import { describe, expect, it } from "vitest";
import { filterRows } from "../nav/filterRows";
import type { ModelInfo, ProviderInfo } from "../types";
import { aboutModel, checkResult, contextSize, modelRows, priceOf, usable } from "./models";

const provider = (id: string, models: ModelInfo[], problem: ProviderInfo["status"]["problem"] = ""): ProviderInfo => ({
  id, name: id[0].toUpperCase() + id.slice(1), models, status: { program: "", version: "", problem, detail: "", fix: "" },
});
const claude = provider("claude", [{ id: "opus", name: "Opus", subscription: true }, { id: "haiku", name: "Haiku", subscription: true }]);
const router = provider("router", [
  { id: "a/opus-5", name: "A: Opus 5", context: 1_000_000, price: { input: 2.5, output: 10 } },
  { id: "b/tiny", name: "B: Tiny", context: 131_072, price: { input: 0, output: 0 } },
]);

describe("what a model costs", () => {
  it("is told for a million tokens", () => {
    expect(priceOf(router.models[0])).toBe("$2.50 / $10");
    expect(priceOf({ id: "x", name: "x", price: { input: 0.075, output: 0.3 } })).toBe("$0.075 / $0.30");
    expect(priceOf(router.models[1])).toBe("free");
    expect(priceOf(claude.models[0])).toBe("subscription");
    expect(priceOf({ id: "x", name: "x" })).toBe("");
  });
});

describe("contextSize", () => {
  it("is short", () => {
    expect([1_000_000, 1_048_576, 2_500_000, 200_000, 131_072, 8192, 0, undefined].map(contextSize)).toEqual(["1M", "1M", "2.5M", "200K", "131K", "8K", "", ""]);
  });
});

describe("modelRows", () => {
  const rows = modelRows([claude, router, provider("third", [{ id: "x", name: "X" }], "not-set-up")], [{ provider: "router", id: "b/tiny" }, { provider: "third", id: "x" }, { provider: "claude", id: "typed-by-hand" }]);
  it("has the recent ones first and every model once", () => {
    expect(rows.map((r) => `${r.group}: ${r.text}, ${r.place}`)).toEqual([
      "Recent: B: Tiny, Router", "Recent: typed-by-hand, Claude", "All models: Opus, Claude", "All models: Haiku, Claude", "All models: A: Opus 5, Router",
    ]);
  });
  it("tells price and context", () => {
    expect(rows[4].note).toBe("$2.50 / $10 · 1M");
  });
  it("finds a model by a few letters of any provider, also by its ID", () => {
    const found = (q: string) => filterRows(rows, q).map((i) => rows[i].model.id);
    expect(found("opus")).toEqual(["opus", "a/opus-5"]);
    expect(found("a/op")).toEqual(["a/opus-5"]);
    expect(found("router ti")).toEqual(["b/tiny"]);
  });
  it("needs no headings without recent ones", () => {
    expect(modelRows([claude], []).every((r) => !r.group)).toBe(true);
  });
});

describe("usable", () => {
  it("leaves out what was never set up", () => {
    expect(usable([claude, provider("x", [], "not-set-up"), provider("y", [], "signed-out")]).map((p) => p.id)).toEqual(["claude", "y"]);
  });
});

describe("aboutModel", () => {
  it("says in words what the list says in short", () => {
    expect(aboutModel([claude, router], { provider: "router", id: "a/opus-5" })).toBe("Router · $2.50 in, $10 out for a million tokens · 1M context");
    expect(aboutModel([claude, router], { provider: "router", id: "b/tiny" })).toBe("Router · free · 131K context");
    expect(aboutModel([claude, router], { provider: "claude", id: "opus" })).toBe("Claude · subscription");
    expect(aboutModel([claude, router], { provider: "claude", id: "unknown" })).toBe("Claude");
    expect(aboutModel([claude, { ...router, experimental: true }], { provider: "router", id: "b/tiny" })).toBe("Router · experimental · free · 131K context");
    expect(aboutModel([], { provider: "gone", id: "x" })).toBe("gone");
  });
});

describe("checkResult", () => {
  it("tells that the model answers, how fast and for how much", () => {
    expect(checkResult({ problem: "", detail: "", tookMs: 1240, cost: 0.0002 })).toEqual({ ok: true, text: "It answers: 1.2 s, $0.0002" });
    expect(checkResult({ problem: "", detail: "", tookMs: 900, cost: 0 }).text).toBe("It answers: 0.9 s");
  });
  it("tells what to do otherwise", () => {
    expect(checkResult({ problem: "signed-out", detail: "no", tookMs: 1, cost: 0 })).toMatchObject({ ok: false, command: "rabbithole init" });
    expect(checkResult({ problem: "unknown-model", detail: "No such model.", tookMs: 1, cost: 0 }).text).toContain("No such model.");
  });
});
