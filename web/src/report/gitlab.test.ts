import { describe, expect, it } from "vitest";
import type { Comment } from "../types";
import { gitlabText, inReport } from "./gitlab";

const c = (more: Partial<Comment>): Comment => ({ id: 1, headSha: "h", path: "b.go", side: "new", line: 7, hunkId: "", kind: "remark", body: " Why? \n", createdAt: "", updatedAt: "", outdated: false, settled: false, check: null, ...more });

describe("inReport", () => {
  it("leaves out settled comments and follows the order of the report", () => {
    const list = [c({ id: 1 }), c({ id: 2, kind: "blocker" }), c({ id: 3, settled: true }), c({ id: 4, path: "a.go", line: 9 }), c({ id: 5, line: 2 })];
    expect(inReport(list).map((x) => x.id)).toEqual([2, 4, 5, 1]);
  });
});

describe("gitlabText", () => {
  it("names the place and takes the given text", () => {
    expect(gitlabText(c({}), " Чому? ")).toBe("**remark** `b.go:7`\n\nЧому?\n");
  });
});
