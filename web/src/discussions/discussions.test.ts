import { describe, expect, it } from "vitest";
import type { Discussion } from "../types";
import { beginning, fromOthers, inCode, plain, replies, toCheck } from "./discussions";

const d = (o: Partial<Discussion>): Discussion => ({ id: "1", path: "a.go", side: "new", line: 3, outdated: false, resolved: false, resolvable: true, notes: [{ author: "ann", body: "Why?", createdAt: "", link: "" }], ...o });

describe("discussions", () => {
  it("shows open ones that have a line in the code", () => {
    const list = [d({}), d({ id: "2", resolved: true }), d({ id: "3", line: 0 }), d({ id: "4", path: "b.go" }), d({ id: "5", path: "" })];
    expect(inCode(list, "a.go").map((x) => x.id)).toEqual(["1"]);
    expect(inCode(list, null)).toEqual([]);
  });

  it("leaves out HTML and pictures, but not code", () => {
    expect(plain("<!-- bot -->\n<details><summary>More</summary>\r\n\r\n\r\n![shot](https://x.example/a.png) Is `List<a>` right?\n```go\nvar x <b> // <!-- -->\n```\n</details>")).toBe(
      "More\n\n[shot] Is `List<a>` right?\n```go\nvar x <b> // <!-- -->\n```",
    );
    expect(plain("Clash:\n\\/close\n`\\/x`")).toBe("Clash:\n/close\n`\\/x`");
    expect(plain("a < b and Map<K, V> stay")).toBe("a < b and Map<K, V> stay");
  });

  it("begins with the first words", () => {
    expect(beginning("<!-- x -->\n\n## Summary\ntext")).toBe("Summary");
    expect(beginning("> quoted\n\nanswer")).toBe("quoted");
    expect(beginning("```suggestion\nreturn nil\n```")).toBe("return nil");
    expect(beginning("```\n```")).toBe("(code)");
  });

  it("does not repeat a comment that was sent until somebody answers", () => {
    const n = d({}).notes[0];
    expect(fromOthers([d({}), d({ id: "2", comment: 7 }), d({ id: "3", comment: 8, notes: [n, n] })]).map((x) => x.id)).toEqual(["1", "3"]);
  });

  it("asks about open ones once", () => {
    const list = [d({}), d({ id: "2", resolved: true }), d({ id: "3", resolvable: false }), d({ id: "4", check: { status: "open", reason: "", by: "guide" } })];
    expect(toCheck(list).map((x) => x.id)).toEqual(["1"]);
  });

  it("counts replies", () => {
    const n = d({}).notes[0];
    expect([1, 2, 3].map((k) => replies(d({ notes: Array(k).fill(n) })))).toEqual(["", "1 reply", "2 replies"]);
  });
});
