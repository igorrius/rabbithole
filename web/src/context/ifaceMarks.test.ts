import { describe, expect, it } from "vitest";
import { diffDoc } from "../diff/diffDoc";
import type { FileDiff, Implements } from "../types";
import { ifaceMarks } from "./ifaceMarks";

const lines = ["type Oops struct{}", "", "type Buf struct{}"];
const fd: FileDiff = {
  path: "a.go", oldPath: "a.go", newPath: "a.go", status: "added", added: 3, deleted: 0, large: false,
  hunks: [{ id: "h", header: "@@", oldStart: 0, oldLines: 0, newStart: 1, newLines: 3, lines: lines.map((text, i) => ({ kind: "add", oldNo: 0, newNo: i + 1, text })) }],
};
const impl = (line: number, iface: string): Implements => ({ line, type: "T", interface: iface, methods: "M()" });

describe("ifaceMarks", () => {
  it("joins the interfaces of one type and skips lines out of the diff", () => {
    const got = ifaceMarks([impl(1, "error"), impl(1, "fmt.Stringer"), impl(3, "io.Reader"), impl(40, "io.Closer")], diffDoc(fd));
    expect(got.map((m) => `${m.line}: ${m.items.map((x) => x.interface).join(" · ")}`)).toEqual(["1: error · fmt.Stringer", "3: io.Reader"]);
  });
});
