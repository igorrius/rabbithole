import { describe, expect, it } from "vitest";
import type { GuideEvent } from "../types";
import { advice, apply, byText, failed, idle, lookingUp, price, type Answer, madeWith } from "./answer";

const run = (...events: GuideEvent[]) => events.reduce(apply, { ...idle, state: "running" } as Answer);

describe("cost", () => {
  it("stays with the finished answer, and with one that failed", () => {
    expect(run({ kind: "text", text: "a" }, { kind: "cost", cost: 0.02 }, { kind: "done", text: "a" })).toMatchObject({ state: "done", text: "a", cost: 0.02 });
    expect(run({ kind: "cost", cost: 0.02 }, { kind: "error", problem: "failed" })).toMatchObject({ state: "error", cost: 0.02 });
    expect(run({ kind: "done", text: "saved" }).cost).toBe(0);
  });
  it("is written so that small sums are not zero", () => {
    expect([0, 0.00004, 0.0042, 0.0312, 1.5].map(price)).toEqual(["", "less than $0.0001", "$0.0042", "$0.031", "$1.50"]);
  });
});

describe("apply", () => {
  it("collects text and shows what is looked up", () => {
    expect(run({ kind: "tool", tool: "source" })).toMatchObject({ state: "running", tool: "source", text: "" });
    expect(run({ kind: "tool", tool: "source" }, { kind: "text", text: "a" }, { kind: "text", text: "b" })).toMatchObject({ state: "running", tool: null, text: "ab" });
  });
  it("begins a paragraph after a lookup, so that a stopped answer can be read", () => {
    expect(run({ kind: "text", text: "Let me look." }, { kind: "tool", tool: "diff" }, { kind: "tool", tool: "file" }, { kind: "text", text: "It adds." }).text).toBe("Let me look.\n\nIt adds.");
    expect(run({ kind: "tool", tool: "diff" }).text).toBe("");
  });
  it("keeps the answer that was there when a new one fails", () => {
    const hint = { id: "1", path: "a.go", line: 1, hunkId: "h", kind: "risk" as const, text: "x" };
    const before = run({ kind: "done", text: "whole", hints: [hint] });
    const broken = run({ kind: "text", text: "half" }, { kind: "cost", cost: 0.1 }, { kind: "error", problem: "rate-limited", text: "5pm" });
    expect(failed(broken, before)).toMatchObject({ state: "error", text: "whole", hints: [hint], problem: "rate-limited", detail: "5pm", cost: 0.1, earlier: true });
    expect(failed(broken, null)).toBe(broken);
  });
  it("drops thinking aloud before a lookup once the answer is complete", () => {
    expect(run({ kind: "text", text: "Let me look." }, { kind: "tool", tool: "diff" }, { kind: "text", text: "It adds." }, { kind: "done", text: "It adds." }).text).toBe("It adds.");
  });
  it("keeps what has arrived when it fails", () => {
    expect(run({ kind: "text", text: "half" }, { kind: "error", problem: "failed", text: "boom" })).toMatchObject({ state: "error", text: "half", problem: "failed", detail: "boom" });
  });
  it("takes the hints with the finished answer", () => {
    const hint = { id: "1", path: "a.go", line: 1, hunkId: "h", kind: "risk" as const, text: "x" };
    expect(run({ kind: "done", text: "a", hints: [hint] }).hints).toEqual([hint]);
    expect(run({ kind: "done", text: "a" }).hints).toEqual([]);
  });
  it("tells what an earlier answer was made with", () => {
    expect(run({ kind: "done", text: "a", outdated: ["model"] }).outdated).toEqual(["model"]);
    expect(madeWith(["instruction", "model"])).toBe("Made with an earlier review instruction and another model. The code is the same.");
    expect(madeWith([])).toBe("");
    expect(madeWith(["something new"])).toBe("");
  });
  it("knows who answers until the answer is there", () => {
    const by = { provider: "Grok Build", model: "grok-5" };
    const started = run({ kind: "by", by });
    expect(started).toMatchObject({ state: "running", by });
    expect(apply(apply(started, { kind: "tool", tool: "diff" }), { kind: "text", text: "a" }).by).toEqual(by);
    expect(apply(started, { kind: "done", text: "a" }).by).toBeNull();
  });
  it("knows that nothing is cached", () => {
    expect(run({ kind: "none" }).state).toBe("idle");
  });
});

describe("words", () => {
  it("explains every problem", () => {
    const all = ["not-set-up", "no-model", "not-installed", "signed-out", "rate-limited", "unknown-model", "no-tools", "failed"];
    const texts = all.map((p) => advice(p, "detail").text);
    expect(new Set(texts).size).toBe(all.length);
    expect(advice("no-model", "").settings).toBe(true);
    expect(advice("signed-out", "").settings).toBe(true); // which provider it is shows there
    expect(advice("failed", "detail").text).toContain("detail");
  });
  it("says why a model without tools is of no use", () => {
    expect(advice("no-tools", "It only wrote text.")).toEqual({ text: "This model cannot use tools, so it cannot read the code. Choose another one. It only wrote text.", settings: true });
  });
  it("lets the provider say how to install it", () => {
    expect(advice("not-installed", "the provider is not installed. Get it there")).toMatchObject({ text: "The guide cannot answer: the provider is not installed. Get it there, then run:", command: "rabbithole init" });
  });
  it("names lookups for people", () => {
    expect(lookingUp("callers")).toBe("Looking for callers…");
    expect(lookingUp("brand_new")).toBe("Reading the code…");
    expect(lookingUp(null)).toBe("Thinking…");
    expect(lookingUp(null, true)).toBe("Writing…");
    expect(lookingUp("callers", true)).toBe("Looking for callers…");
  });
  it("names the provider and the model", () => {
    expect(byText({ provider: "Grok Build", model: "grok-5" })).toBe("Grok Build · grok-5");
    expect(byText({ provider: "Claude", model: "" })).toBe("Claude");
    expect(byText({ provider: "", model: "" })).toBe("");
    expect(byText(null)).toBe("");
  });
});
