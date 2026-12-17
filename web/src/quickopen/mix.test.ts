import { describe, expect, it } from "vitest";
import { mix } from "./mix";
import type { CodeSymbol } from "../types";

const sym = (name: string, path = "svc/x.go"): CodeSymbol => ({ id: `m.${name}`, name, pkg: "m", signature: "", kind: "func", loc: { path, line: 3, col: 1 } });
const names = (rows: ReturnType<typeof mix>) => rows.map((r) => (r.kind === "file" ? r.path : `#${r.symbol.name}`));

describe("mix", () => {
  it("puts a function of exactly that name before files that only contain the letters", () => {
    expect(names(mix("total", ["cmd/tools/all.go", "web/totally.ts"], [sym("Total"), sym("subtotal")]))).toEqual([
      "#Total", "web/totally.ts", "cmd/tools/all.go", "#subtotal",
    ]);
  });
  it("keeps files named like the query first", () => {
    expect(names(mix("create", ["svc/create.go"], [sym("Create")]))).toEqual(["svc/create.go", "#Create"]);
  });
  it("sees the name of a method after its type", () => {
    expect(names(mix("close", ["a/b.go"], [sym("Conn.Close"), sym("closeAll")]))).toEqual(["#Conn.Close", "#closeAll", "a/b.go"]);
  });
  it("lists files alone while there are no symbols", () => {
    expect(names(mix("a", ["a.go", "b/a.go"], []))).toEqual(["a.go", "b/a.go"]);
  });
});
