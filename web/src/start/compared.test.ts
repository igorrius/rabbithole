import { describe, expect, it } from "vitest";
import { comparedText, emptyText } from "./compared";

const base = "aaaaaaaaaa";
const commit = "bbbbbbbbbb";
const r = { headRef: "HEAD", baseRef: "origin/main", mergeBase: base, commit, head: commit, worktree: false, uncommitted: false };

describe("comparedText", () => {
  it("names commits others know", () => {
    expect(comparedText(r)).toBe("aaaaaaa..bbbbbbb");
    expect(comparedText({ ...r, head: "c", worktree: true, uncommitted: true })).toBe("aaaaaaa..bbbbbbb + uncommitted");
    expect(comparedText({ ...r, commit: base, head: "c", worktree: true, uncommitted: true })).toBe("aaaaaaa + uncommitted");
  });
});

describe("emptyText", () => {
  const none = { ...r, head: base, commit: base };
  it("says whether changed files would be shown", () => {
    expect(emptyText({ ...none, worktree: true })).toMatchObject({ why: expect.stringContaining("nothing uncommitted"), then: expect.stringContaining("offer to show") });
    expect(emptyText({ ...none, worktree: true, baseRef: "HEAD" }).why).toBe("Everything is committed.");
    expect(emptyText(none).then).toContain("commits only");
  });
});
