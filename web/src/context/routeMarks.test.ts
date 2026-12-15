import { describe, expect, it } from "vitest";
import { diffDoc } from "../diff/diffDoc";
import type { CodeSymbol, EntryMark, FileDiff } from "../types";
import { routeMarks } from "./routeMarks";

const lines = ['mux.HandleFunc("POST /orders", h.Create)', 'r.Get("/users", h.List)', "pb.RegisterOrdersServer(s, api)", "func Create() {"];
const fd: FileDiff = {
  path: "a.go", oldPath: "a.go", newPath: "a.go", status: "added", added: 4, deleted: 0, large: false,
  hunks: [{ id: "h", header: "@@", oldStart: 0, oldLines: 0, newStart: 1, newLines: 4, lines: lines.map((text, i) => ({ kind: "add", oldNo: 0, newNo: i + 1, text })) }],
};
const symbol = { id: "m.F", name: "F" } as CodeSymbol;
const mark = (line: number, label: string, at: EntryMark["at"] = "site", tag = "http"): EntryMark => ({ kind: tag, tag, label, line, at, symbol });
const show = (entries: EntryMark[]) => routeMarks(entries, diffDoc(fd)).map((m) => `${m.line} ${m.tag}: ${m.text}`);

describe("routeMarks", () => {
  it("does not repeat what the line says itself", () => {
    expect(show([mark(1, "POST /orders")])).toEqual(["1 http: route"]);
  });
  it("shows the whole route when the line has only a part of it", () => {
    expect(show([mark(2, "GET /api/v1/users")])).toEqual(["2 http: GET /api/v1/users"]);
  });
  it("counts many routes of one line", () => {
    expect(show([mark(3, "/o.Orders/Create", "site", "grpc"), mark(3, "/o.Orders/List", "site", "grpc")])).toEqual(["3 grpc: 2 routes"]);
  });
  it("says what a handler serves", () => {
    expect(show([mark(4, "POST /orders", "handler")])).toEqual(["4 http: POST /orders"]);
  });
  it("leaves out lines that are not on the screen", () => {
    expect(show([mark(99, "GET /x")])).toEqual([]);
  });
});
