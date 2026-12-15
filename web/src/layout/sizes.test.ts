import { describe, expect, it } from "vitest";
import { bottomHeight, copyWidth, copyWidthCookie, panelWidth, parseCopyWidth, parseSizes, routesShare, sizesCookie } from "./sizes";

describe("panelWidth", () => {
  it("follows the pointer within the limits", () => {
    expect(panelWidth(400, 1600, 320)).toBe(400);
  });
  it("keeps the panel usable", () => {
    expect(panelWidth(20, 1600, 320)).toBe(180);
  });
  it("leaves room for the editor next to the panel on the other side", () => {
    expect(panelWidth(1500, 1600, 320)).toBe(960);
    expect(panelWidth(1500, 1600, 500)).toBe(780);
  });
  it("prefers the minimum width in a tiny window", () => {
    expect(panelWidth(400, 600, 320)).toBe(180);
  });
});

describe("bottomHeight", () => {
  it("follows the pointer within the limits", () => {
    expect(bottomHeight(300, 1000)).toBe(300);
  });
  it("keeps the tabs in sight and leaves room for the editor", () => {
    expect(bottomHeight(0, 1000)).toBe(30);
    expect(bottomHeight(990, 1000)).toBe(808);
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
    const all = { left: 412, routes: 0.3, right: 250, bottom: 99 };
    expect(roundTrip(sizesCookie(all))).toEqual(all);
  });
  it("keep a default size as default", () => {
    expect(roundTrip(sizesCookie({ bottom: 300 }))).toEqual({ bottom: 300 });
    expect(roundTrip(sizesCookie({}))).toEqual({});
  });
  it("are read from the cookie of v0.2, which had only the sidebar", () => {
    expect(parseSizes("rabbithole.layout=451_0.6544")).toEqual({ left: 451, routes: 0.6544 });
  });
  it("outlive the browser session and stay on this site", () => {
    expect(sizesCookie({ left: 412 })).toMatch(/max-age=\d{7,}/);
    expect(sizesCookie({ left: 412 })).toContain("samesite=strict");
  });
  it("fall back to defaults when missing or broken", () => {
    expect(parseSizes("")).toEqual({});
    expect(parseSizes("rabbithole.layout=abc_7")).toEqual({});
    expect(parseSizes("rabbithole.layout=-5_NaN_x_-1")).toEqual({});
  });
});

describe("copyWidth", () => {
  it("follows the pointer and leaves both parts of the report readable", () => {
    expect(copyWidth(300, 1000)).toBe(300);
    expect(copyWidth(10, 1000)).toBe(220);
    expect(copyWidth(900, 1000)).toBe(740);
  });
  it("comes back as saved, next to the other sizes", () => {
    const cookies = `${sizesCookie({ left: 300 }).split(";")[0]}; ${copyWidthCookie(333).split(";")[0]}`;
    expect(parseCopyWidth(cookies)).toBe(333);
    expect(parseSizes(cookies)).toEqual({ left: 300 });
    expect(parseCopyWidth(copyWidthCookie(undefined).split(";")[0])).toBeUndefined();
    expect(parseCopyWidth("")).toBeUndefined();
  });
});
