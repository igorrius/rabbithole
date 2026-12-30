import { describe, expect, it } from "vitest";
import type { Hint } from "../types";
import { idle } from "./answer";
import { hintTitle } from "./hints";
import { distinct, labelled, lookState } from "./looks";

const h: Hint = { id: "1", path: "a.go", line: 3, hunkId: "h", kind: "security", text: "x" };

describe("looks", () => {
  it("tells where a note is from", () => {
    expect(hintTitle(h)).toBe("Security");
    expect(hintTitle(labelled([{ ...h, kind: "risk" }], "Concurrency")[0])).toBe("Concurrency");
    expect(hintTitle({ ...h, kind: "risk" })).toBe("Guide");
  });
  it("shows a note once, the first one", () => {
    const b = { ...h, id: "2" };
    expect(distinct([h, b, { ...h, look: "Tests" }])).toEqual([h, b]);
  });
  it("says in a word what has come out", () => {
    const done = { ...idle, state: "done" as const };
    expect(lookState(idle, 0)).toBe("");
    expect(lookState({ ...done, hints: [h] }, 1)).toBe("1 note");
    expect(lookState({ ...done, hints: [h, h] }, 2)).toBe("2 notes");
    expect(lookState({ ...done, hints: [h] }, 0)).toBe("dealt with");
    expect(lookState(done, 0)).toBe("nothing found");
    expect(lookState({ ...idle, state: "error", problem: "failed" }, 0)).toBe("no answer");
    expect(lookState({ ...idle, state: "error", problem: "not-set-up" }, 0)).toBe("");
  });
});
