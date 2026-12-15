import { describe, expect, it } from "vitest";
import type { LineMeta } from "../diff/diffDoc";
import type { Hint } from "../types";
import { hintMarks } from "./hintMarks";

const meta: LineMeta[] = [
  { kind: "hunk", oldNo: 0, newNo: 0, hunkId: "h" },
  { kind: "del", oldNo: 7, newNo: 0, hunkId: "h" },
  { kind: "add", oldNo: 0, newNo: 7, hunkId: "h" },
  { kind: "ctx", oldNo: 8, newNo: 8, hunkId: "h" },
];
const hint = (line: number, kind: Hint["kind"] = "risk"): Hint => ({ id: `${line}${kind}`, path: "a.go", line, hunkId: "h", kind, text: "" });

describe("hintMarks", () => {
  it("marks the lines of the new code", () => {
    expect(hintMarks([hint(8), hint(7, "question")], meta)).toEqual([{ index: 2, security: false }, { index: 3, security: false }]);
  });
  it("marks a line once, as security if any of its notes is", () => {
    expect(hintMarks([hint(7), hint(7, "security"), hint(7, "question")], meta)).toEqual([{ index: 2, security: true }]);
  });
  it("leaves out lines that are not shown", () => {
    expect(hintMarks([hint(90)], meta)).toEqual([]);
  });
});
