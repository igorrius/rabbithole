import { describe, expect, it } from "vitest";
import { DoubleShift } from "./doubleShift";

type Mods = Partial<Record<"ctrlKey" | "metaKey" | "altKey" | "repeat", boolean>>;
const event = (type: "keydown" | "keyup", key: string, timeStamp: number, mods: Mods = {}) => ({
  type, key, timeStamp, ctrlKey: false, metaKey: false, altKey: false, repeat: false, ...mods,
});
const down = (at: number, mods?: Mods) => event("keydown", "Shift", at, mods);
const up = (at: number, mods?: Mods) => event("keyup", "Shift", at, mods);

/** What every event answered. */
const feed = (...events: ReturnType<typeof event>[]) => {
  const d = new DoubleShift();
  return events.map((e) => d.key(e));
};

describe("DoubleShift", () => {
  it("answers when Shift is released for the second time", () => {
    expect(feed(down(0), up(80), down(200), up(280))).toEqual([false, false, false, true]);
  });
  it("needs two more taps for the next time", () => {
    expect(feed(down(0), up(80), down(200), up(280), down(400), up(480), down(600), up(680)).filter(Boolean)).toHaveLength(2);
  });
  it("ignores two slow taps", () => {
    expect(feed(down(0), up(80), down(900), up(980))).not.toContain(true);
  });
  it("counts a late tap as the first of the next two", () => {
    expect(feed(down(0), up(80), down(900), up(980), down(1100), up(1180)).at(-1)).toBe(true);
  });
  it("ignores Shift that is held", () => {
    expect(feed(down(0), up(80), down(200), up(900))).not.toContain(true);
    expect(feed(down(0), down(250, { repeat: true }), down(280, { repeat: true }), up(300), down(400), up(480))).not.toContain(true);
  });
  it("ignores Shift that makes a capital letter or another shortcut", () => {
    expect(feed(down(0), event("keydown", "R", 40), event("keyup", "R", 60), up(80), down(200), up(280))).not.toContain(true);
    expect(feed(down(0), up(80), down(200), event("keydown", "R", 240), up(280))).not.toContain(true);
    expect(feed(down(0), up(80), event("keydown", "a", 120), down(200), up(280))).not.toContain(true);
  });
  it("ignores Shift with Ctrl, Alt or Cmd, which changes the keyboard layout", () => {
    for (const mod of ["ctrlKey", "altKey", "metaKey"]) {
      expect(feed(down(0, { [mod]: true }), up(80, { [mod]: true }), down(200, { [mod]: true }), up(280, { [mod]: true })), mod).not.toContain(true);
    }
  });
  it("ignores both Shift keys pressed together", () => {
    expect(feed(down(0), down(40), up(80), up(120))).not.toContain(true);
  });
  it("starts over after a click between the taps", () => {
    const d = new DoubleShift();
    [down(0), up(80)].forEach((e) => d.key(e));
    d.reset();
    expect([down(200), up(280)].map((e) => d.key(e))).toEqual([false, false]);
  });
});
