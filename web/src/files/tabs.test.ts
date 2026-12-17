import { describe, expect, it } from "vitest";
import { arrive, beside, keep, noTabs, passing, shut, use, type Tabs } from "./tabs";

const none = () => false;
const walk = (...paths: string[]) => paths.reduce((t, p) => arrive(t, p, none), noTabs);

describe("tabs", () => {
  it("leaves nothing behind when one only looks", () => {
    expect(walk("a.go", "b.go", "c.go").open).toEqual(["c.go"]);
  });
  it("stays when something was done in the file, in its place", () => {
    const t = arrive(arrive(use(walk("a.go"), "a.go"), "b.go", none), "c.go", none);
    expect(t.open).toEqual(["a.go", "c.go"]);
    expect(arrive(t, "a.go", none).open).toEqual(["a.go"]);
  });
  it("closes a reviewed file once one leaves it", () => {
    const done = (p: string) => p === "a.go";
    const t = use(walk("a.go"), "a.go");
    expect(arrive(t, "a.go", done).open).toEqual(["a.go"]);
    expect(arrive(t, "b.go", done).open).toEqual(["b.go"]);
  });
  it("stays in any case when it is kept", () => {
    expect(arrive(keep(walk("a.go"), "a.go"), "b.go", () => true).open).toEqual(["a.go", "b.go"]);
  });
  it("forgets a closed tab", () => {
    const t = shut(keep(use(walk("a.go"), "a.go"), "a.go"), "a.go");
    expect(t).toEqual(noTabs);
  });
  it("changes nothing for a file without a tab", () => {
    const t: Tabs = walk("a.go");
    expect(use(t, "b.go")).toBe(t);
    expect(keep(t, "b.go")).toBe(t);
  });
  it("knows which ones will close", () => {
    const t = use(walk("a.go"), "a.go");
    expect(passing(t, "a.go", none)).toBe(false);
    expect(passing(t, "a.go", () => true)).toBe(true);
    expect(passing(walk("b.go"), "b.go", none)).toBe(true);
  });
  it("opens a file beside the one on screen, and both stay", () => {
    const t = beside(walk("a.go"), "a.go", "b.go");
    expect(t.open).toEqual(["a.go", "b.go"]);
    expect(arrive(t, "b.go", none).open).toEqual(["a.go", "b.go"]);
    expect(arrive(arrive(t, "b.go", none), "c.go", none).open).toEqual(["a.go", "b.go", "c.go"]);
  });
  it("puts the new tab right after the one it came from", () => {
    const t = beside(keep(keep(walk("a.go"), "a.go"), "a.go"), "a.go", "c.go");
    expect(beside(arrive(keep(t, "c.go"), "x.go", none), "a.go", "b.go").open).toEqual(["a.go", "b.go", "c.go", "x.go"]);
  });
  it("leaves a tab that is open already in its place", () => {
    const t = keep(arrive(keep(walk("a.go"), "a.go"), "b.go", none), "b.go");
    expect(beside(t, "b.go", "a.go").open).toEqual(["a.go", "b.go"]);
  });
  it("opens beside nothing at the end", () => {
    expect(beside(noTabs, null, "a.go")).toEqual({ open: ["a.go"], used: [], kept: ["a.go"] });
  });
});
