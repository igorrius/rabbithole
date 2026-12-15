import { describe, expect, it } from "vitest";
import { anchorFor, metaIndexFor } from "./anchor";
import type { LineMeta } from "../diff/diffDoc";

describe("anchorFor", () => {
  it("anchors deletions to the old side", () => {
    expect(anchorFor({ kind: "del", oldNo: 7, newNo: 0, hunkId: "h" })).toEqual({ side: "old", line: 7, hunkId: "h" });
  });
  it("anchors additions and context to the new side", () => {
    expect(anchorFor({ kind: "add", oldNo: 0, newNo: 9, hunkId: "h" })).toEqual({ side: "new", line: 9, hunkId: "h" });
    expect(anchorFor({ kind: "ctx", oldNo: 3, newNo: 4, hunkId: "h" })).toEqual({ side: "new", line: 4, hunkId: "h" });
  });
  it("anchors unchanged lines to the new side without a hunk", () => {
    expect(anchorFor({ kind: "grey", oldNo: 3, newNo: 4, hunkId: "" })).toEqual({ side: "new", line: 4, hunkId: "" });
    expect(anchorFor({ kind: "gap", oldNo: 0, newNo: 0, hunkId: "" })).toBeNull();
  });
  it("does not anchor hunk separators", () => {
    expect(anchorFor({ kind: "hunk", oldNo: 0, newNo: 0, hunkId: "h" })).toBeNull();
  });
});

describe("metaIndexFor", () => {
  const meta: LineMeta[] = [
    { kind: "hunk", oldNo: 0, newNo: 0, hunkId: "h" },
    { kind: "ctx", oldNo: 1, newNo: 1, hunkId: "h" },
    { kind: "del", oldNo: 2, newNo: 0, hunkId: "h" },
    { kind: "add", oldNo: 0, newNo: 2, hunkId: "h" },
  ];
  it("finds the document line of a comment anchor", () => {
    expect(metaIndexFor(meta, "old", 2)).toBe(2);
    expect(metaIndexFor(meta, "new", 2)).toBe(3);
    expect(metaIndexFor(meta, "new", 1)).toBe(1);
  });
  it("returns -1 when the line is not in the diff", () => {
    expect(metaIndexFor(meta, "new", 99)).toBe(-1);
  });
});
