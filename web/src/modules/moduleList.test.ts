import { describe, expect, it } from "vitest";
import type { ModuleInfo } from "../types";
import { arrange, families, leadsText, offList, pendingCount, toggle } from "./moduleList";

const m = (id: string, total = 0, more: Partial<ModuleInfo> = {}): ModuleInfo => ({
  id, name: id, tag: id, description: "", libraries: [], looksFor: [], on: true, used: true, total, leads: 0, found: [], unseen: [], ...more,
});
const ids = (l: ModuleInfo[]) => l.map((x) => x.id);

describe("module list", () => {
  it("puts what this review uses on top, also among a hundred", () => {
    const many = Array.from({ length: 100 }, (_, i) => m(`x${i}`));
    const a = arrange([...many, m("http", 3), m("kafka", 12), m("wrapped", 0, { unseen: [{ kind: "", tag: "", label: "", site: { path: "", line: 1, col: 1 } }] })], "", "all", {});
    expect(ids(a.used)).toEqual(["kafka", "http", "wrapped"]);
    expect(a.rest).toHaveLength(100);
  });
  it("searches names, libraries and what is found", () => {
    const all = [m("one", 0, { libraries: ["github.com/IBM/sarama"] }), m("two", 1, { found: [{ kind: "two", tag: "", label: "consume orders.created", site: { path: "", line: 1, col: 1 }, handler: null, leads: false }] })];
    const find = (q: string) => { const a = arrange(all, q, "all", {}); return ids([...a.used, ...a.rest]); };
    expect(find("Sarama")).toEqual(["one"]);
    expect(find("orders consume")).toEqual(["two"]);
    expect(find("nothing")).toEqual([]);
  });
  it("filters by the switch as it is now", () => {
    const all = [m("a"), m("b", 0, { on: false, used: false })];
    expect(ids(arrange(all, "", "on", {}).rest)).toEqual(["a"]);
    expect(ids(arrange(all, "", "off", { a: false }).rest)).toEqual(["a", "b"]);
  });
  it("knows those of the user, also broken ones", () => {
    const own = { version: 1, by: "you", changedAt: "", code: "", previous: false };
    const all = [m("http"), m("cron", 0, { own, used: false }), m("old", 0, { own: { ...own, problem: "x" }, on: false, used: false })];
    expect(ids(arrange(all, "", "own", {}).rest)).toEqual(["cron", "old"]);
    expect(pendingCount(all, {})).toBe(1);
    expect(offList(all, {})).toEqual([]);
  });
  it("keeps the library and wrappers around it together", () => {
    const own = { version: 1, by: "Claude", changedAt: "", code: "", previous: false };
    const f = families([m("wrap", 5, { tag: "kafka", own }), m("http", 4), m("sarama", 1, { tag: "kafka" })]);
    expect(f.map((x) => [x.tag, ids(x.modules)])).toEqual([["kafka", ["sarama", "wrap"]], ["http", ["http"]]]);
    const a = arrange([m("wrap", 5, { tag: "kafka", own }), m("sarama", 0, { tag: "kafka" }), m("grpc")], "", "all", {});
    expect([ids(a.used), ids(a.rest)]).toEqual([["wrap", "sarama"], ["grpc"]]);
  });
  it("tells why something is not among the routes", () => {
    expect(leadsText(2, 0)).toBe("None of them leads to this change, so they are not in Routes. Routes shows only what leads to the changed code.");
    expect(leadsText(1, 0)).toContain("It does not lead to this change, so it is not in Routes.");
    expect(leadsText(3, 1)).toContain("1 of 3 leads to this change and is in Routes.");
    expect(leadsText(2, 2)).toBe("All of them lead to this change and are in Routes.");
    expect(leadsText(2, 2, true)).toBe("Once it is on, Routes will show all of them.");
    expect(leadsText(2, 0, true)).toContain("None of them leads");
    expect(leadsText(0, 0)).toBe("");
  });
  it("counts changes until they are applied; switching back is none", () => {
    const a = m("a");
    const once = toggle({}, a);
    expect(once).toEqual({ a: false });
    expect(toggle(once, a)).toEqual({});
    expect(pendingCount([a], once)).toBe(1);
    expect(pendingCount([m("saved", 0, { on: false })], {})).toBe(1);
    expect(offList([a, m("b", 0, { on: false })], once)).toEqual(["a", "b"]);
  });
});
