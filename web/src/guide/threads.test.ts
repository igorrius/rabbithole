import { describe, expect, it } from "vitest";
import type { CodeSymbol } from "../types";
import { forgotten, threadGist, answered, asked, askedAgain, refreshable, explained, moduleThread, pending, question, questionOf, restoreThreads, sorted, splitThreads, type Thread } from "./threads";

const sym = { id: "m/a.F", name: "F", pkg: "m/a", kind: "func", signature: "", loc: { path: "a/a.go", line: 5, col: 1 } } as CodeSymbol;
const at = { id: "1", head: "h1", now: 10 };
const q = question({ ...at, text: "Why?\nReally", symbol: sym, trail: ["x"], place: { path: "a/a.go", line: 7 } });

describe("threads", () => {
  it("start with a question about the code at the cursor", () => {
    expect(q).toMatchObject({ kind: "question", title: "Why?", symbol: "m/a.F", path: "a/a.go", line: 7, read: false, closed: false });
    expect(questionOf(q)).toEqual({ kind: "chat", symbol: "m/a.F", trail: ["x"], path: "a/a.go", line: 7, messages: [{ role: "user", text: "Why?\nReally" }] });
  });
  it("remember the piece of code they are about", () => {
    const f = question({ ...at, text: "Why?", symbol: sym, trail: [], place: { path: "a/a.go", line: 7 }, fragment: { text: "app.Service", symbol: "m/app.Service" } });
    expect(questionOf(asked(answered(f, "So.", 11), "And?", 12))).toMatchObject({ path: "a/a.go", line: 7, fragment: { text: "app.Service", symbol: "m/app.Service" } });
    expect("fragment" in questionOf(q)).toBe(false);
  });
  it("are about the commit of now when they had no answer before", () => {
    const e = explained({ ...at, symbol: sym });
    expect(askedAgain(e, "h2").head).toBe("h2");
    expect(askedAgain(q, "h2").head).toBe("h2");
    expect(askedAgain(asked(answered(q, "So.", 11), "And?", 12), "h2").head).toBe("h1");
    expect([refreshable(e), refreshable(answered(e, "It.", 11)), refreshable(answered(q, "So.", 11))]).toEqual([false, true, false]);
  });
  it("remember what an answer has cost", () => {
    expect(answered(q, "So.", 11, 0.02).messages[1]).toEqual({ role: "guide", text: "So.", cost: 0.02 });
    expect(answered(q, "So.", 11, 0).messages[1]).toEqual({ role: "guide", text: "So." });
  });
  it("tell what the guide no longer sees", () => {
    expect(forgotten(q)).toBe("");
    expect(forgotten({ ...q, leftOut: { after: 1, count: 12 } })).toBe("This conversation is long: the guide no longer sees the 12 messages after the first one. Repeat what matters in your question.");
    expect(forgotten({ ...q, leftOut: { after: 1, count: 1 } })).toContain("sees the message after the first one.");
    expect(forgotten({ ...q, leftOut: { after: 0, count: 3 } })).toContain("sees the first 3 messages.");
    expect(forgotten({ ...q, leftOut: { after: 0, count: 1 } })).toContain("sees the first message.");
  });
  it("can be about an entry point module", () => {
    const m = moduleThread({ ...at, title: "Kafka", text: "Write one", module: "cron" });
    expect(questionOf(asked(answered(m, "Done.", 11), "Also partitions", 12))).toEqual({ kind: "module", module: "cron", messages: [{ role: "user", text: "Write one" }, { role: "guide", text: "Done." }, { role: "user", text: "Also partitions" }] });
  });
  it("start with an explanation, and go on as a conversation", () => {
    const e = explained({ ...at, symbol: sym });
    expect(e).toMatchObject({ kind: "explain", title: "a.F", path: "a/a.go", line: 5 });
    expect(questionOf(e)).toEqual({ kind: "explain", symbol: "m/a.F" });
    expect(questionOf(asked(answered(e, "It does.", 11), "Why?", 12))).toMatchObject({ kind: "chat", messages: [{ role: "guide" }, { role: "user", text: "Why?" }] });
  });
  it("wait for an answer until it comes", () => {
    expect(pending(q)).toBe(true);
    expect(pending(answered(q, "So.", 11))).toBe(false);
    expect(pending(asked(answered(q, "So.", 11), "And?", 12))).toBe(true);
  });
  it("come back from the archive when they go on", () => {
    expect(asked({ ...answered(q, "So.", 11), read: true, closed: true }, "And?", 12)).toMatchObject({ read: false, closed: false, updatedAt: 12 });
  });
  it("show unread ones and the archive apart, the latest first", () => {
    const t = (id: string, updatedAt: number, read = false): Thread => ({ ...q, id, updatedAt, read });
    const all = [t("a", 1), t("b", 3), t("c", 2, true), t("d", 5, true)];
    const s = splitThreads(all);
    expect([s.open.map((x) => x.id), s.archive.map((x) => x.id)]).toEqual([["b", "a"], ["d", "c"]]);
    expect(sorted([])).toEqual([]);
  });
  it("skip saved data that is broken or newer", () => {
    expect(restoreThreads([q, { ...q, v: 2 }, null, { v: 1, id: 5 }, { ...q, messages: [{}] }])).toEqual([q]);
    expect(restoreThreads("x")).toEqual([]);
  });
});

describe("threadGist", () => {
  const t = (more: Partial<Thread>): Thread => ({ v: 1, id: "t", kind: "question", title: "What does it do?", head: "h", messages: [], read: true, closed: true, updatedAt: 0, ...more });
  const talk = (text: string) => ({ messages: [{ role: "user" as const, text: "What does it do?" }, { role: "guide" as const, text }, { role: "user" as const, text: "And?" }, { role: "guide" as const, text: "Later." }] });

  it("shows the code the question was about", () => {
    expect(threadGist(t({ fragment: { text: "svc.Check(ctx)" }, symbol: "m/app/guardrail.accessControl" })).code).toBe("svc.Check(ctx)");
    expect(threadGist(t({ fragment: { text: "if x {\n\treturn\n}" } })).code).toBe("if x { …");
  });
  it("falls back to the function it was asked from", () => {
    expect(threadGist(t({ symbol: "m/app/guardrail.accessControl" })).code).toBe("guardrail.accessControl");
    expect(threadGist(t({ symbol: "m/app/order.(Service).Place" })).code).toBe("order.Service.Place");
    expect(threadGist(t({})).code).toBe("");
  });
  it("does not repeat a title that is the symbol already", () => {
    expect(threadGist(t({ kind: "explain", title: "guardrail.accessControl", symbol: "m/guardrail.accessControl" })).code).toBe("");
  });
  it("shows how the first answer begins, as plain text", () => {
    expect(threadGist(t(talk("## Short\n\n**It** checks `roles` of [the user](a.go:3).\n\nMore."))).answer).toBe("It checks roles of the user.");
    expect(threadGist(t(talk("- first point\n- second"))).answer).toBe("first point");
    expect(threadGist(t(talk("```go\nx()\n```\nCalls x."))).answer).toBe("Calls x.");
    expect(threadGist(t(talk("## Only a heading"))).answer).toBe("Only a heading");
    expect(threadGist(t({})).answer).toBe("");
  });
});
