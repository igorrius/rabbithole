import { beforeEach, describe, expect, it } from "vitest";
import { Boxes, draftOf, forget, newKey, onDrafts, remember, restoreDrafts, unsaved } from "./drafts";

const at = (line: number) => ({ side: "new" as const, line, hunkId: "h" });
const write = (path: string, line: number, body: string) => remember(newKey(path, at(line)), { path, line, side: "new", kind: "remark", body }, { kind: "remark", body: "" });

beforeEach(() => unsaved().forEach((d) => forget(d.key)));

describe("texts of a page that was closed", () => {
  const all = () => true;
  const kept = (key: string, line: number, body: string, path = "a.go") => ({ key, path, line, side: "new" as const, body });

  it("come back with their boxes, at the line where the code is now", () => {
    let told = 0;
    const stop = onDrafts(() => told++);
    expect(restoreDrafts([kept(newKey("a.go", at(1)), 7, "Why?"), kept("reply:5", 2, "Yes."), { key: 1 }], false, all)).toEqual([]);
    stop();
    expect(told).toBe(1);
    expect(draftOf(newKey("a.go", at(7)))?.body).toBe("Why?");
    expect(draftOf("reply:5")?.body).toBe("Yes.");
    expect(new Boxes().of("a.go").map((a) => a.line)).toEqual([7]);
  });
  it("go on as comments when the note they were written at may be gone", () => {
    restoreDrafts([kept("hint:3", 2, "A")], true, all);
    expect(draftOf("hint:3")?.body).toBe("A");
    forget("hint:3");
    restoreDrafts([kept("hint:3", 2, "A"), kept("marker:x", 2, "B")], false, all);
    expect(unsaved().map((d) => [d.key, d.body])).toEqual([[newKey("a.go", at(2)), "A\n\nB"]]);
  });
  it("do not replace what is written now, and are named when their file is gone", () => {
    write("a.go", 1, "Now");
    const lost = restoreDrafts([kept(newKey("a.go", at(1)), 1, "Before"), kept(newKey("b.go", at(1)), 1, "Lost", "b.go")], false, (p) => p === "a.go");
    expect(draftOf(newKey("a.go", at(1)))?.body).toBe("Now");
    expect(lost.map((d) => d.body)).toEqual(["Lost"]);
  });
  it("are nothing in a place of an older version", () => expect(restoreDrafts(undefined, true, all)).toEqual([]));
});

describe("texts being written", () => {
  it("are known until they are given up or are what they were", () => {
    write("a.go", 1, "Why?");
    expect(unsaved()).toMatchObject([{ path: "a.go", line: 1, body: "Why?" }]);
    write("a.go", 1, "");
    expect(unsaved()).toEqual([]);
    expect(draftOf(newKey("a.go", at(1)))).toBeUndefined();
  });
  it("only of spaces are not worth a warning", () => {
    write("a.go", 1, "  ");
    expect(unsaved()).toEqual([]);
  });
});

describe("open boxes", () => {
  it("keep what was written when another one opens or the file is left", () => {
    const b = new Boxes();
    b.add("a.go", at(1));
    write("a.go", 1, "Why?");
    b.add("a.go", at(2));
    expect(b.of("a.go").map((a) => a.line)).toEqual([1, 2]);
    b.add("a.go", at(3)); // nothing was written at 2
    expect(b.of("a.go").map((a) => a.line)).toEqual([1, 3]);
    b.leave("a.go");
    expect(b.of("a.go").map((a) => a.line)).toEqual([1]);
    expect(b.of("b.go")).toEqual([]);
    b.remove("a.go", at(1));
    expect(b.of("a.go")).toEqual([]);
    expect(unsaved()).toEqual([]);
  });
});
