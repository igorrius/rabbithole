import { describe, expect, it } from "vitest";
import { Turns, type Weight } from "./turns";

const tick = () => new Promise((ok) => setTimeout(ok));

function setup() {
  const turns = new Turns(3, 2);
  const started: string[] = [];
  const end = new Map<string, (fail?: boolean) => void>();
  const add = (name: string, weight: Weight, signal?: AbortSignal) =>
    turns.take(weight, () => new Promise<string>((ok, bad) => (started.push(name), end.set(name, (fail) => (fail ? bad(new Error(name)) : ok(name))))), signal);
  return { started, end, add };
}

describe("questions at once", () => {
  it("are limited, and long ones leave a place for a short one", async () => {
    const { started, end, add } = setup();
    void add("l1", "long");
    void add("l2", "long");
    void add("l3", "long");
    await tick();
    expect(started).toEqual(["l1", "l2"]);
    const s1 = add("s1", "short");
    void add("s2", "short");
    await tick();
    expect(started).toEqual(["l1", "l2", "s1"]);
    end.get("s1")!();
    expect(await s1).toBe("s1");
    await tick();
    expect(started).toEqual(["l1", "l2", "s1", "s2"]);
    end.get("l1")!();
    await tick();
    expect(started[4]).toBe("l3");
  });
  it("go on after one has failed or was given up", async () => {
    const { started, end, add } = setup();
    const all = [add("a", "short"), add("b", "short"), add("c", "short")];
    const ctl = new AbortController();
    const gone = add("gone", "short", ctl.signal);
    void add("d", "short");
    ctl.abort();
    await expect(gone).rejects.toThrow();
    await tick();
    end.get("a")!(true);
    await expect(all[0]).rejects.toThrow("a");
    await tick();
    expect(started).toEqual(["a", "b", "c", "d"]);
    await expect(add("late", "short", ctl.signal)).rejects.toThrow();
  });
});
