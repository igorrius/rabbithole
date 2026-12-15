import { describe, expect, it } from "vitest";
import { filterRows } from "./filterRows";

const rows = [
  { text: "svc.Auth(ctx)", place: "internal/orders/create.go:10" },
  { text: "return New()", place: "internal/auth/grant.go:4" },
  { text: "x := New()", place: "cmd/main.go:7" },
  { text: "y := New()", place: "internal/auth/cache_test.go:9" },
];
const places = (q: string) => filterRows(rows, q).map((i) => rows[i].place);

describe("filterRows", () => {
  it("keeps everything in order without a query", () => {
    expect(filterRows(rows, "  ")).toEqual([0, 1, 2, 3]);
  });
  it("finds by package and by the text of the line, matches in the path first", () => {
    expect(places("auth")).toEqual(["internal/auth/grant.go:4", "internal/auth/cache_test.go:9", "internal/orders/create.go:10"]);
  });
  it("needs every word, in any order", () => {
    expect(places("test auth")).toEqual(["internal/auth/cache_test.go:9"]);
    expect(places("main x")).toEqual(["cmd/main.go:7"]);
  });
  it("ignores case", () => {
    expect(places("GRANT")).toEqual(["internal/auth/grant.go:4"]);
  });
  it("understands Latin words typed in the Ukrainian layout", () => {
    expect(places("фгер")).toEqual(places("auth"));
  });
  it("still finds Cyrillic text as it is", () => {
    expect(filterRows([{ text: "// фгер", place: "a.go:1" }], "фгер")).toEqual([0]);
  });
  it("finds by what is not shown, too", () => {
    expect(filterRows([{ text: "Opus", place: "Claude" }, { text: "Large", place: "Other", find: "vendor/large-1" }], "vendor")).toEqual([1]);
  });
  it("finds nothing when nothing matches", () => {
    expect(places("zzz")).toEqual([]);
  });
});
