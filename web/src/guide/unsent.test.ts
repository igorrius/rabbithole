import { beforeEach, describe, expect, it, vi } from "vitest";
import { NEW, onUnsent, restoreUnsent, setUnsent, unsent, unsentText } from "./unsent";

beforeEach(() => Object.keys(unsent()).forEach((k) => setUnsent(k, "")));

describe("questions that are not sent", () => {
  it("are kept by their thread until they are sent or cleared", () => {
    const told = vi.fn();
    const stop = onUnsent(told);
    setUnsent(NEW, "Why");
    setUnsent("t1", "And");
    setUnsent("t1", "And");
    expect(told).toHaveBeenCalledTimes(2);
    stop();
    expect(unsent()).toEqual({ new: "Why", t1: "And" });
    setUnsent("t1", "");
    setUnsent(NEW, "  ");
    expect(unsent()).toEqual({});
    setUnsent(NEW, "");
  });
  it("come back after the page was closed, unless something new is written there", () => {
    setUnsent(NEW, "newer");
    restoreUnsent({ new: "older", t1: "And?", t2: 5 });
    expect([unsentText(NEW), unsentText("t1"), unsentText("t2")]).toEqual(["newer", "And?", ""]);
    for (const bad of [null, undefined, "x", 3]) restoreUnsent(bad);
  });
});
