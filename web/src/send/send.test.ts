import { describe, expect, it } from "vitest";
import type { Comment } from "../types";
import { chosenAtFirst, summary } from "./send";

const c = (id: number, o: Partial<Comment> = {}) => ({ id, kind: "remark", settled: false, check: null, ...o }) as Comment;

describe("sending comments", () => {
  it("chooses what is surely meant for the author and not there yet", () => {
    const comments = [c(1), c(2, { sent: { link: "x", changed: true } }), c(3, { kind: "note" }), c(4, { check: { status: "fixed", reason: "", by: "guide" } }), c(5, { kind: "blocker" })];
    expect([...chosenAtFirst([1, 2, 3, 4, 5, 6].map((id) => ({ id, body: "", general: false })), comments)]).toEqual([1, 5]);
  });

  it("tells what has happened", () => {
    expect(summary([{ id: 1, link: "x" }])).toBe("1 comment sent");
    expect(summary([{ id: 1, link: "x" }, { id: 2, error: "e" }])).toBe("1 comment sent, 1 not");
    expect(summary([{ id: 2, error: "e" }, { id: 3, error: "e" }])).toBe("Nothing was sent");
  });
});
