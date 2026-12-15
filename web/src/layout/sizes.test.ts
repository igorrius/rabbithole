import { describe, expect, it } from "vitest";
import { leftWidth, parseSizes, routesShare, sizesCookie } from "./sizes";

describe("leftWidth", () => {
  it("follows the pointer within the limits", () => {
    expect(leftWidth(400, 1600)).toBe(400);
  });
  it("keeps the sidebar usable", () => {
    expect(leftWidth(20, 1600)).toBe(180);
  });
  it("leaves room for the editor next to the guide", () => {
    expect(leftWidth(1500, 1600)).toBe(960);
  });
  it("prefers the minimum width in a tiny window", () => {
    expect(leftWidth(400, 600)).toBe(180);
  });
});

describe("routesShare", () => {
  it("is a share of the sidebar, so it survives a window resize", () => {
    expect(routesShare(300, 1000)).toBe(0.3);
  });
  it("leaves both lists visible", () => {
    expect(routesShare(0, 1000)).toBe(0.08);
    expect(routesShare(1000, 1000)).toBe(0.88);
  });
});

describe("saved sizes", () => {
  const roundTrip = (cookie: string) => parseSizes(`other=1; ${cookie.split(";")[0]}; more=2`);

  it("come back as saved", () => {
    expect(roundTrip(sizesCookie({ left: 412, routes: 0.3 }))).toEqual({ left: 412, routes: 0.3 });
  });
  it("keep a default size as default", () => {
    expect(roundTrip(sizesCookie({ left: 412 }))).toEqual({ left: 412 });
    expect(roundTrip(sizesCookie({}))).toEqual({});
  });
  it("outlive the browser session and stay on this site", () => {
    expect(sizesCookie({ left: 412 })).toMatch(/max-age=\d{7,}/);
    expect(sizesCookie({ left: 412 })).toContain("samesite=strict");
  });
  it("fall back to defaults when missing or broken", () => {
    expect(parseSizes("")).toEqual({});
    expect(parseSizes("rabbithole.layout=abc_7")).toEqual({});
    expect(parseSizes("rabbithole.layout=-5_NaN")).toEqual({});
  });
});
