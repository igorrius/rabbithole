import { describe, expect, it } from "vitest";
import type { Comment } from "../types";
import { action, chosenAtFirst, summary } from "./send";

const c = (id: number, o: Partial<Comment> = {}) => ({ id, kind: "remark", settled: false, check: null, ...o }) as Comment;

const out = (id: number, there?: string) => ({ id, body: "", general: false, updatedAt: "", there });

describe("sending comments", () => {
  it("chooses what is surely meant for the author and not there yet", () => {
    const comments = [c(1), c(2, { sent: { link: "x", changed: true } }), c(3, { kind: "note" }), c(4, { check: { status: "fixed", reason: "", by: "guide" } }), c(5, { kind: "blocker" })];
    expect([...chosenAtFirst([1, 2, 3, 4, 5, 6].map((id) => out(id)), comments)]).toEqual([1, 5]);
  });

  it("chooses what was edited since it was sent", () => {
    const sent = { link: "x", changed: true };
    const comments = [c(1, { sent }), c(2, { sent, kind: "note" }), c(3, { sent })];
    expect([...chosenAtFirst([out(1, "old"), out(2, "old"), out(3)], comments)]).toEqual([1, 2]);
  });

  it("says what the button does", () => {
    expect(action([])).toBe("Send 0 comments");
    expect(action([out(1)])).toBe("Send 1 comment");
    expect(action([out(1, "old")])).toBe("Update 1 comment");
    expect(action([out(1, "old"), out(2), out(3)])).toBe("Send 2 comments, update 1");
  });

  it("tells what has happened", () => {
    expect(summary([{ id: 1, link: "x" }])).toBe("1 comment sent");
    expect(summary([{ id: 1, link: "x" }, { id: 2, error: "e" }])).toBe("1 comment sent, 1 not");
    expect(summary([{ id: 1, link: "x", updated: true }])).toBe("1 comment updated");
    expect(summary([{ id: 1, link: "x", updated: true }, { id: 2, link: "x" }, { id: 3, error: "e" }])).toBe("1 comment sent, 1 updated, 1 not");
    expect(summary([{ id: 2, error: "e" }, { id: 3, error: "e" }])).toBe("Nothing was sent");
  });
});
