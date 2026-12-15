import { describe, expect, it } from "vitest";
import { placeBar, scrollFor } from "./placeBar";

const at = { x: 300, top: 200, bottom: 220, end: 500, right: 1000, last: 220, widest: 500, begins: true, area: { top: 60, bottom: 700 } };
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
    expect(placeBar({ ...at, end: 900, top: 10, bottom: 30 }, { w: 200, h: 20 }, win, false)?.top).toBe(32);
  });
  it("opens the question below the code, or above at the bottom of the window", () => {
    expect(placeBar(at, { w: 440, h: 150 }, win, true)).toEqual({ left: 300, top: 224 });
    expect(placeBar({ ...at, top: 700, bottom: 720, last: 720 }, { w: 440, h: 150 }, win, true)).toEqual({ left: 300, top: 546 });
  });
  it("stays inside the window", () => {
    expect(placeBar({ ...at, x: 1200 }, { w: 440, h: 150 }, win, true)?.left).toBe(852);
  });

  it("stands nowhere while the first line is not on the screen", () => {
    expect(placeBar({ ...at, begins: false }, { w: 200, h: 20 }, win, false)).toBeNull();
  });
  const ask = { w: 440, h: 150 };
  it("opens the question below the last line of the piece", () => {
    expect(placeBar({ ...at, last: 400 }, ask, win, true)).toEqual({ left: 300, top: 404 });
  });
  it("opens the question above the first line when there is no room below the last", () => {
    expect(placeBar({ ...at, last: 690 }, ask, win, true)).toEqual({ left: 300, top: 46 });
  });
  it("opens the question beside a piece with no room below or above", () => {
    expect(placeBar({ ...at, top: 80, bottom: 100, last: 690 }, ask, win, true)).toEqual({ left: 512, top: 80 });
    expect(placeBar({ ...at, top: -300, bottom: -280, last: 690 }, ask, win, true), "starts above the screen").toEqual({ left: 512, top: 60 });
  });
  it("covers the end of a piece that fills the screen, not its beginning", () => {
    expect(placeBar({ ...at, top: 80, bottom: 100, last: 2000, widest: 900 }, ask, win, true)).toEqual({ left: 552, top: 646 });
  });
});

describe("scrollFor", () => {
  const ask = { w: 440, h: 150 };
  it("leaves the code where it is when all of it and the question are visible", () => {
    expect(scrollFor(at, ask, win)).toBe(0);
    expect(scrollFor({ ...at, last: 690 }, ask, win)).toBe(0);
  });
  it("brings the beginning of the piece back to the screen", () => {
    expect(scrollFor({ ...at, top: 20, bottom: 40, last: 300 }, ask, win)).toBe(-48);
  });
  it("makes room below the piece when there is none around it", () => {
    expect(scrollFor({ ...at, top: 120, bottom: 140, last: 680, widest: 900 }, ask, win)).toBe(38);
  });
  it("brings the end of the piece to the screen", () => {
    expect(scrollFor({ ...at, top: 400, bottom: 420, last: 760 }, ask, win)).toBe(118);
  });
  it("does not move a piece that does not fit", () => {
    expect(scrollFor({ ...at, top: -100, bottom: -80, last: 2000 }, ask, win)).toBe(0);
  });
});
