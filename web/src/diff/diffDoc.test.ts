import { describe, expect, it } from "vitest";
import { diffDoc } from "./diffDoc";
import type { FileDiff } from "../types";

const fd: FileDiff = {
  path: "a.go", oldPath: "a.go", newPath: "a.go", status: "modified",
  added: 2, deleted: 1, large: false,
  hunks: [
    {
      id: "h1", header: "@@ -1,3 +1,3 @@ func A()", oldStart: 1, oldLines: 3, newStart: 1, newLines: 3,
      lines: [
        { kind: "ctx", oldNo: 1, newNo: 1, text: "package a" },
        { kind: "del", oldNo: 2, newNo: 0, text: "x := 1" },
        { kind: "add", oldNo: 0, newNo: 2, text: "x := 2" },
        { kind: "ctx", oldNo: 3, newNo: 3, text: "}" },
      ],
    },
    {
      id: "h2", header: "@@ -10,1 +10,2 @@", oldStart: 10, oldLines: 1, newStart: 10, newLines: 2,
      lines: [
        { kind: "ctx", oldNo: 10, newNo: 10, text: "a" },
        { kind: "add", oldNo: 0, newNo: 11, text: "b", noEol: true },
      ],
    },
  ],
};

describe("diffDoc", () => {
  const doc = diffDoc(fd);

  it("emits one separator line per hunk and records where hunks start", () => {
    expect(doc.hunkStarts).toEqual([0, 5]);
    expect(doc.lineMeta.map((m) => m.kind)).toEqual(["hunk", "ctx", "del", "add", "ctx", "hunk", "ctx", "add"]);
  });

  it("keeps text and metadata aligned", () => {
    expect(doc.text.split("\n").length).toBe(doc.lineMeta.length);
    expect(doc.text.split("\n")[3]).toBe("x := 2");
    expect(doc.lineMeta[3]).toMatchObject({ kind: "add", oldNo: 0, newNo: 2, hunkId: "h1" });
  });

  it("does not render the no-newline marker as text", () => {
    expect(doc.text).not.toContain("No newline");
    expect(doc.lineMeta[7].noEol).toBe(true);
  });

  it("returns an empty document for a diff without hunks", () => {
    const empty = diffDoc({ ...fd, hunks: [] });
    expect(empty.text).toBe("");
    expect(empty.lineMeta).toEqual([]);
    expect(empty.hunkStarts).toEqual([]);
  });
});
