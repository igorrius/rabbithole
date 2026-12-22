import { describe, expect, it } from "vitest";
import type { UpdateState } from "../types";
import { checked, updateNotice } from "./updateText";

const state: UpdateState = { version: "v1.0.0", latest: "v1.1.0", stage: "", percent: 0 };

describe("updateNotice", () => {
  it("is silent without a newer release", () => {
    expect(updateNotice(null, "v1.0.0")).toBeNull();
    expect(updateNotice({ ...state, latest: "" }, "v1.0.0")).toBeNull();
  });
  it("offers the release and follows the update", () => {
    expect(updateNotice(state, "v1.0.0")).toEqual({ text: "rabbithole v1.1.0 is out", action: "update", release: "v1.1.0" });
    expect(updateNotice({ ...state, stage: "installing", percent: 40 }, "v1.0.0")).toMatchObject({ text: "Downloading v1.1.0: 40%", action: null, part: 0.4 });
    expect(updateNotice({ ...state, stage: "installing", percent: 100 }, "v1.0.0")?.text).toBe("Installing v1.1.0…");
    expect(updateNotice({ ...state, stage: "restarting" }, "v1.0.0")).toMatchObject({ action: null, part: 1 });
    expect(updateNotice(state, "v1.0.0")?.part).toBeUndefined();
  });
  it("tells why it has failed and lets one try again", () => {
    expect(updateNotice({ ...state, error: "permission denied" }, "v1.0.0")).toMatchObject({ text: "Not updated: permission denied", action: "update" });
  });
  it("asks to load the page again when another version answers", () => {
    expect(updateNotice({ ...state, version: "v1.1.0", latest: "" }, "v1.0.0")?.action).toBe("reload");
  });
});

describe("checked", () => {
  it("says that nothing is newer, and nothing when the notice tells more", () => {
    expect(checked({ ...state, latest: "" }, "v1.0.0")).toBe("rabbithole v1.0.0 is the latest version");
    expect(checked(state, "v1.0.0")).toBe("");
    expect(checked({ ...state, latest: "", version: "v1.1.0" }, "v1.0.0")).toBe("");
    expect(checked({ ...state, latest: "", stage: "installing" }, "v1.0.0")).toBe("");
  });
});
