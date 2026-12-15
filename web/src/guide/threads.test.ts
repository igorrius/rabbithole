import { describe, expect, it } from "vitest";
import type { CodeSymbol } from "../types";
import { answered, asked, explained, moduleThread, pending, question, questionOf, restoreThreads, sorted, splitThreads, type Thread } from "./threads";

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
