import { beforeEach, describe, expect, it } from "vitest";
import { Boxes, draftOf, forget, newKey, remember, unsaved } from "./drafts";

const at = (line: number) => ({ side: "new" as const, line, hunkId: "h" });
const write = (path: string, line: number, body: string) => remember(newKey(path, at(line)), { path, line, side: "new", kind: "remark", body }, { kind: "remark", body: "" });

beforeEach(() => [1, 2, 3].forEach((n) => forget(newKey("a.go", at(n)))));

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
