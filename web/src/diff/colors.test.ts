import { describe, expect, it } from "vitest";
import { editorLanguage, parserOf } from "./colors";

describe("colors of files no language reads", () => {
  it("colors SQL by the ending of the name", () => {
    const tree = parserOf("db/migrations/001_users.sql")!.parse("SELECT id FROM users WHERE name = 'a';");
    const names = new Set<string>();
    tree.iterate({ enter: (n) => void names.add(n.name) });
    expect(names).toContain("Keyword");
    expect(names).toContain("String");
    expect(editorLanguage("schema.SQL")).not.toEqual([]);
  });

  it("leaves other files plain", () => {
    expect(parserOf("notes.txt")).toBeUndefined();
    expect(editorLanguage("notes.txt")).toEqual([]);
  });
});
