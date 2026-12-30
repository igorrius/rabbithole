import { describe, expect, it } from "vitest";
import { noticeOf } from "./newsText";

const next = { head: "b", commits: ["Fix it", "Try"], total: 2, files: false, ready: false };

describe("noticeOf", () => {
  it("is silent without news", () => {
    expect(noticeOf(null, "a")).toBeNull();
    expect(noticeOf({ head: "a", next: null }, "a")).toBeNull();
  });
  it("names the newest commit and waits until the version is ready", () => {
    expect(noticeOf({ head: "a", next }, "a")).toEqual({ text: "2 new commits: Fix it", detail: "Fix it\nTry", head: null, reload: false });
    expect(noticeOf({ head: "a", next: { ...next, ready: true, total: 9 } }, "a")).toMatchObject({ head: "b", detail: "Fix it\nTry\n… and 7 more" });
  });
  it("knows that commits can also disappear", () => {
    expect(noticeOf({ head: "a", next: { ...next, commits: [], total: 0 } }, "a")?.text).toBe("The branch has changed");
  });
  it("knows files that are not committed", () => {
    expect(noticeOf({ head: "a", next: { ...next, commits: [], total: 0, files: true } }, "a")?.text).toBe("Your files have changed");
  });
  it("asks to load the page again after a switch elsewhere", () => {
    expect(noticeOf({ head: "b", next: null }, "a")?.reload).toBe(true);
  });
});
