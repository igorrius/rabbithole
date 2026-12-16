import { describe, expect, it } from "vitest";
import type { FileDiff, Line } from "../types";
import { diffDoc, type DiffDoc } from "./diffDoc";
import { docEdits, expandDoc, sameLine, wholeDoc } from "./expand";

const ctx = (oldNo: number, newNo: number, text: string): Line => ({ kind: "ctx", oldNo, newNo, text });
const add = (newNo: number, text: string): Line => ({ kind: "add", oldNo: 0, newNo, text });
const del = (oldNo: number, text: string): Line => ({ kind: "del", oldNo, newNo: 0, text });

// New file: n1..n20. Line 4 was added, old line 13 ("gone") removed before new line 14.
const text = Array.from({ length: 20 }, (_, i) => `n${i + 1}`).join("\n") + "\n";
const fd: FileDiff = {
  path: "a.go", oldPath: "a.go", newPath: "a.go", status: "modified", added: 1, deleted: 1, large: false,
  hunks: [
    { id: "h1", header: "@@ 1", oldStart: 3, oldLines: 2, newStart: 3, newLines: 3, lines: [ctx(3, 3, "n3"), add(4, "n4"), ctx(4, 5, "n5")] },
    { id: "h2", header: "@@ 2", oldStart: 12, oldLines: 3, newStart: 13, newLines: 2, lines: [ctx(12, 13, "n13"), del(13, "gone"), ctx(14, 14, "n14")] },
  ],
};

/** One line per document line: kind, old:new numbers and text. */
const show = (d: DiffDoc) => d.text.split("\n").map((t, i) => `${d.lineMeta[i].kind} ${d.lineMeta[i].oldNo}:${d.lineMeta[i].newNo} ${t}`);

describe("expandDoc", () => {
  it("without ranges equals the plain diff", () => {
    expect(expandDoc(fd, text, [])).toEqual(diffDoc(fd));
  });
  it("fills the gap between hunks with numbers of both sides", () => {
    const d = expandDoc(fd, text, [{ from: 6, to: 12 }]);
    expect(show(d).slice(3, 12)).toEqual([
      "ctx 4:5 n5", "grey 5:6 n6", "grey 6:7 n7", "grey 7:8 n8", "grey 8:9 n9", "grey 9:10 n10", "grey 10:11 n11", "grey 11:12 n12", "hunk 0:0 @@ 2",
    ]);
    expect(d.hunkStarts).toEqual([0, 11]);
  });
  it("adds lines before the first and after the last hunk", () => {
    const s = show(expandDoc(fd, text, [{ from: 1, to: 2 }, { from: 15, to: 16 }]));
    expect(s.slice(0, 3)).toEqual(["grey 1:1 n1", "grey 2:2 n2", "hunk 0:0 @@ 1"]);
    expect(s.slice(-2)).toEqual(["grey 15:15 n15", "grey 16:16 n16"]);
  });
  it("does not duplicate lines that a hunk already shows", () => {
    const d = expandDoc(fd, text, [{ from: 1, to: 20 }, { from: 2, to: 6 }]);
    const shown = d.lineMeta.map((m) => m.newNo).filter((n) => n > 0);
    expect(shown).toEqual(Array.from({ length: 20 }, (_, i) => i + 1));
  });
  it("separates runs that are not adjacent", () => {
    const s = show(expandDoc(fd, text, [{ from: 7, to: 7 }, { from: 9, to: 9 }, { from: 18, to: 18 }]));
    expect(s.slice(3, 9)).toEqual(["ctx 4:5 n5", "gap 0:0 ⋯", "grey 6:7 n7", "gap 0:0 ⋯", "grey 8:9 n9", "hunk 0:0 @@ 2"]);
    expect(s.slice(-2)).toEqual(["gap 0:0 ⋯", "grey 18:18 n18"]);
  });
  it("keeps hunk ids and gives grey lines none", () => {
    const d = expandDoc(fd, text, [{ from: 1, to: 20 }]);
    expect(new Set(d.lineMeta.filter((m) => m.kind !== "grey").map((m) => m.hunkId))).toEqual(new Set(["h1", "h2"]));
    expect(d.lineMeta.filter((m) => m.kind === "grey").every((m) => m.hunkId === "")).toBe(true);
  });
  it("shows a whole unchanged file", () => {
    const d = expandDoc(null, "a\r\nb\n", []);
    expect(show(d)).toEqual(["grey 1:1 a", "grey 2:2 b"]);
    expect(d.hunkStarts).toEqual([]);
  });
  it("handles a hunk that only deletes", () => {
    const only: FileDiff = { ...fd, hunks: [{ id: "h", header: "@@", oldStart: 3, oldLines: 1, newStart: 2, newLines: 0, lines: [del(3, "gone")] }] };
    expect(show(expandDoc(only, "n1\nn2\nn3\n", [{ from: 1, to: 3 }]))).toEqual(["grey 1:1 n1", "grey 2:2 n2", "hunk 0:0 @@", "del 3:0 gone", "grey 4:3 n3"]);
  });
  it("ignores ranges outside the file", () => {
    expect(show(expandDoc(fd, text, [{ from: 19, to: 99 }])).slice(-1)).toEqual(["grey 20:20 n20"]);
  });
});

describe("docEdits", () => {
  const apply = (from: DiffDoc, to: DiffDoc) => {
    const edits = docEdits(from, to)!;
    let out = "";
    let pos = 0;
    for (const e of edits) {
      out += from.text.slice(pos, e.from) + e.insert;
      pos = e.to;
    }
    return out + from.text.slice(pos);
  };
  it("turns one document into the other without touching kept lines", () => {
    const a = expandDoc(fd, text, [{ from: 9, to: 9 }, { from: 18, to: 18 }]);
    const b = expandDoc(fd, text, [{ from: 1, to: 11 }, { from: 15, to: 20 }]);
    const plain = diffDoc(fd);
    expect(apply(plain, b)).toBe(b.text);
    expect(apply(a, b)).toBe(b.text);
    expect(apply(b, a)).toBe(a.text);
    expect(docEdits(a, a)).toEqual([]);
    // Nothing between the first and the last kept line of a hunk is rewritten.
    const h = plain.text.indexOf("n3");
    expect(docEdits(plain, b)!.every((e) => e.to <= h || e.from >= h + "n3\nn4\nn5".length)).toBe(true);
  });
  it("refuses unrelated documents", () => {
    expect(docEdits(diffDoc(fd), expandDoc(null, text, []))).toBeNull();
  });
});

describe("wholeDoc", () => {
  it("has every line of the file once, with the new ones marked", () => {
    const d = wholeDoc(fd, text);
    expect(d.text + "\n").toBe(text);
    expect(d.lineMeta.map((m) => m.newNo)).toEqual(Array.from({ length: 20 }, (_, i) => i + 1));
    expect(d.lineMeta.flatMap((m) => (m.kind === "add" ? [m.newNo] : []))).toEqual([4]);
  });
  it("leads to the first changed line, or to the one after what was deleted", () => {
    const d = wholeDoc(fd, text);
    expect(d.hunkStarts.map((i) => d.lineMeta[i].newNo)).toEqual([4, 14]);
  });
  it("stays inside a file whose end was deleted", () => {
    const end: FileDiff = { ...fd, hunks: [{ id: "h", header: "@@", oldStart: 1, oldLines: 2, newStart: 1, newLines: 1, lines: [ctx(1, 1, "n1"), del(2, "gone")] }] };
    expect(wholeDoc(end, "n1\n").hunkStarts).toEqual([0]);
    const empty: FileDiff = { ...fd, hunks: [{ id: "h", header: "@@", oldStart: 1, oldLines: 1, newStart: 0, newLines: 0, lines: [del(1, "gone")] }] };
    expect(wholeDoc(empty, "")).toMatchObject({ text: "", lineMeta: [], hunkStarts: [] });
  });
  it("turns into the diff and back by edits", () => {
    const [diff, whole] = [diffDoc(fd), wholeDoc(fd, text)];
    const apply = (from: DiffDoc, to: DiffDoc) => docEdits(from, to)!.reduceRight((s, e) => s.slice(0, e.from) + e.insert + s.slice(e.to), from.text);
    expect(apply(diff, whole)).toBe(whole.text);
    expect(apply(whole, diff)).toBe(diff.text);
  });
});

describe("sameLine", () => {
  const [diff, whole] = [diffDoc(fd), wholeDoc(fd, text)];
  const to = (i: number) => {
    const { index, exact } = sameLine(diff, i, whole);
    return [whole.lineMeta[index].newNo, exact];
  };
  it("finds the line itself", () => expect(to(2)).toEqual([4, true]));
  it("goes on with the next line from a header or a deleted line", () => {
    expect(to(0)).toEqual([3, false]);
    expect(to(6)).toEqual([14, false]);
  });
  it("goes back when nothing follows", () => {
    expect(diff.lineMeta[sameLine(whole, 19, diff).index].newNo).toBe(14);
  });
});
