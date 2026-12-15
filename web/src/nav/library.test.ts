import { describe, expect, it } from "vitest";
import { docStart, isLibrary, libraryKind, shownPath } from "./library";

describe("library paths", () => {
  it("are told apart from files of the repository", () => {
    expect([isLibrary("lib:std/os/file.go"), isLibrary("lib/os/file.go"), isLibrary(null)]).toEqual([true, false, false]);
  });
  it("are shown without the prefix", () => {
    expect(shownPath("lib:e.com/x@v1.2.0/a.go")).toBe("e.com/x@v1.2.0/a.go");
    expect(shownPath("lib/a.go")).toBe("lib/a.go");
  });
  it("say whose library it is", () => {
    expect([libraryKind("lib:std/os/file.go"), libraryKind("lib:e.com/x/a.go")]).toEqual(["standard library", "library"]);
  });
});

describe("docStart", () => {
  it("cuts a long comment", () => {
    expect(docStart("a\nb", 2)).toBe("a\nb");
    expect(docStart("a\n\nb\nc", 2)).toBe("a …");
  });
});
