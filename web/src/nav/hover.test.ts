import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { HOVER_DELAY, Hover } from "./hover";

const setup = (answers: Record<string, string | null> = { a: "A", b: "B" }) => {
  const log: string[] = [];
  const hover = new Hover<string, string>({
    same: (x, y) => x === y,
    find: (w) => Promise.resolve(answers[w] ?? null),
    show: (w, t, held) => log.push(`show ${w}=${t}${held ? " link" : ""}`),
    hide: () => log.push("hide"),
  });
  return { hover, log, wait: (ms: number) => vi.advanceTimersByTimeAsync(ms) };
};

describe("Hover", () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  it("explains a word after the mouse rests on it", async () => {
    const { hover, log, wait } = setup();
    hover.over("a", false);
    await wait(HOVER_DELAY - 1);
    expect(log).toEqual([]);
    hover.over("a", false); // moving within the word does not start over
    await wait(1);
    expect(log).toEqual(["show a=A"]);
  });
  it("answers at once while Ctrl is held", async () => {
    const { hover, log, wait } = setup();
    hover.over("a", true);
    await wait(0);
    expect(log).toEqual(["show a=A link"]);
  });
  it("turns a shown hint into a link and back with Ctrl", async () => {
    const { hover, log, wait } = setup();
    hover.over("a", false);
    await wait(HOVER_DELAY);
    hover.hold(true);
    await wait(0);
    hover.hold(false);
    await wait(0);
    expect(log).toEqual(["show a=A", "show a=A link", "show a=A"]);
  });
  it("hides when the mouse leaves the word", async () => {
    const { hover, log, wait } = setup();
    hover.over("a", true);
    await wait(0);
    hover.over("b", true);
    await wait(0);
    hover.over(null, true);
    await wait(HOVER_DELAY);
    expect(log).toEqual(["show a=A link", "hide", "show b=B link", "hide"]);
  });
  it("drops an answer that comes after the mouse has left", async () => {
    const { hover, log, wait } = setup();
    hover.over("a", true);
    hover.over(null, true);
    await wait(HOVER_DELAY);
    expect(log).toEqual([]);
  });
  it("shows nothing for an unknown word", async () => {
    const { hover, log, wait } = setup({ a: null });
    hover.over("a", true);
    await wait(HOVER_DELAY);
    hover.over(null, false);
    expect(log).toEqual([]);
  });
  it("stop forgets the word without calling back", async () => {
    const { hover, log, wait } = setup();
    hover.over("a", false);
    hover.stop();
    await wait(HOVER_DELAY);
    expect(log).toEqual([]);
  });
});
