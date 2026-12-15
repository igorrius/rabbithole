import { describe, expect, it } from "vitest";
import { inline, parse } from "./markdown";

const show = (s: string) => inline(s).map((t) => (t.kind === "link" ? `[${t.path}:${t.line}]` : t.kind === "text" ? t.text : `${t.kind}(${t.text})`)).join("");

describe("inline", () => {
  it("finds places in the code", () => {
    expect(show("see internal/store/x.go:12, then cmd/a-b/main.go:7-9.")).toBe("see [internal/store/x.go:12], then [cmd/a-b/main.go:7].");
    expect(show("`web/src/App.tsx:3` and go.mod:1")).toBe("[web/src/App.tsx:3] and [go.mod:1]");
    expect(show("in internal/guide/claude/run.go too")).toBe("in [internal/guide/claude/run.go:0] too");
    expect(show("**internal/a.go:5** first")).toBe("[internal/a.go:5] first");
  });
  it("reads Markdown links: places by their name, anything else as text", () => {
    expect(inline("see [the test](a/b_test.go:8) now")).toEqual([{ kind: "text", text: "see " }, { kind: "link", text: "the test", path: "a/b_test.go", line: 8 }, { kind: "text", text: " now" }]);
    expect(show("[`Limit`](a/b.go:3)")).toBe("[a/b.go:3]");
    expect(show("[docs](https://example.com/x.html) and a[i](b)")).toBe("docs (https://example.com/x.html) and a[i](b)");
  });
  it("leaves other things alone", () => {
    for (const s of ["127.0.0.1:8080", "example.com:443", "at 10:30", "v1.2.3", "svc.Create", "a/b", "https://example.com/x.html"]) expect(show(s)).toBe(s);
  });
  it("reads emphasis and code", () => {
    expect(show("**Що робить** `Ask` і `a **b**`")).toBe("bold(Що робить) code(Ask) і code(a **b**)");
    expect(show("**`Ask` first**: `B`")).toBe("code(Ask)bold( first): code(B)");
    expect(show("an open ** and ` stay")).toBe("an open ** and ` stay");
  });
});

describe("parse", () => {
  it("splits paragraphs, lists and code", () => {
    expect(
      parse("One\nline.\n\n**List**\n- a\n- b\n  more\n* c\n\n```go\nx := 1\n\n- y\n```\n1. first\n2. second\n\n### Head").map((b) =>
        b.kind === "list" ? `list:${b.items.join("|")}` : `${b.kind}:${b.text}`,
      ),
    ).toEqual(["p:One line.", "p:**List**", "list:a|b more|c", "code:x := 1\n\n- y", "list:first|second", "p:**Head**"]);
  });
  it("shows an unfinished answer", () => {
    expect(parse("Text\n```go\nfunc (")).toEqual([{ kind: "p", text: "Text" }, { kind: "code", text: "func (" }]);
    expect(parse("")).toEqual([]);
  });
});
