import { describe, expect, it } from "vitest";
import { placeBar } from "./placeBar";

const at = { x: 300, top: 200, bottom: 220, end: 500, right: 1000 };
const win = { w: 1300, h: 800 };

describe("placeBar", () => {
  it("stands beside the code, in the same line", () => {
    expect(placeBar(at, { w: 200, h: 20 }, win, false)).toEqual({ left: 512, top: 200 });
  });
  it("is centered on the line when it is higher", () => {
    expect(placeBar(at, { w: 200, h: 24 }, win, false)).toEqual({ left: 512, top: 198 });
  });
  it("goes above the line, to the right end, when there is no room beside", () => {
    expect(placeBar({ ...at, end: 900 }, { w: 200, h: 20 }, win, false)).toEqual({ left: 792, top: 178 });
  });
  it("goes below the first line of the screen", () => {
    expect(placeBar({ ...at, end: 900, top: 10, bottom: 30 }, { w: 200, h: 20 }, win, false).top).toBe(32);
  });
  it("opens the question below the code, or above at the bottom of the window", () => {
    expect(placeBar(at, { w: 440, h: 150 }, win, true)).toEqual({ left: 300, top: 224 });
    expect(placeBar({ ...at, top: 700, bottom: 720 }, { w: 440, h: 150 }, win, true)).toEqual({ left: 300, top: 546 });
  });
  it("stays inside the window", () => {
    expect(placeBar({ ...at, x: 1200 }, { w: 440, h: 150 }, win, true).left).toBe(852);
  });
});
