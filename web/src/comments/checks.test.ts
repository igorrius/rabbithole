import { describe, expect, it } from "vitest";
import type { Comment } from "../types";
import { byState, unchecked } from "./checks";

const c = (id: number, more: Partial<Comment> = {}): Comment => ({
  id, headSha: "old", path: "a.go", side: "new", line: 1, hunkId: "h", kind: "remark", body: "x", createdAt: "", updatedAt: "", outdated: false, settled: false, check: null, ...more,
});
const ids = (l: Comment[]) => l.map((x) => x.id);

describe("comments after new commits", () => {
  it("are checked once, except notes, settled and new ones", () => {
    const all = [c(1), c(2, { headSha: "new" }), c(3, { settled: true }), c(4, { kind: "note" }), c(5, { check: { status: "open", reason: "", by: "guide" } })];
    expect(ids(unchecked(all, "new"))).toEqual([1]);
  });
  it("are grouped by what is left to do", () => {
    const fixed = { status: "fixed", reason: "", by: "guide" } as const;
    const s = byState([c(1), c(2, { outdated: true }), c(3, { check: fixed, outdated: true }), c(4, { check: fixed, settled: true }), c(5, { check: { ...fixed, status: "open" } })]);
    expect([ids(s.proposed), ids(s.current), ids(s.changed), ids(s.settled)]).toEqual([[3], [1, 5], [2], [4]]);
  });
});
