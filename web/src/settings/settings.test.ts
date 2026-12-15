import { describe, expect, it } from "vitest";
import type { ProviderInfo, ReviewSettings, SettingsInfo } from "../types";
import { changed, draftOf, languageName, payload, providerAdvice } from "./settings";

const defaults: ReviewSettings = { provider: "claude", model: "opus", fastModel: "", explainLanguage: "uk", reportLanguage: "en" };
const none: ReviewSettings = { provider: "", model: "", fastModel: "", explainLanguage: "", reportLanguage: "" };
const info = (review: Partial<ReviewSettings> = {}): SettingsInfo => {
  const r = { ...none, ...review };
  const effective = Object.fromEntries(Object.entries(defaults).map(([k, v]) => [k, r[k as keyof ReviewSettings] || v])) as unknown as ReviewSettings;
  return { review: r, defaults, effective, languages: ["uk", "en"] };
};

describe("draft", () => {
  it("starts from what applies now", () => {
    expect(draftOf(info({ model: "sonnet" }))).toEqual({ ...defaults, model: "sonnet" });
  });
  it("knows when there is something to save", () => {
    const i = info();
    expect(changed(draftOf(i), i)).toBe(false);
    expect(changed({ ...draftOf(i), model: "haiku" }, i)).toBe(true);
    expect(changed({ ...draftOf(i), model: " opus " }, i)).toBe(false);
  });
});

describe("payload", () => {
  it("leaves fields that equal the default empty, so they follow it later", () => {
    const i = info({ model: "sonnet" });
    expect(payload({ ...draftOf(i), reportLanguage: "pl" }, i, false)).toEqual({
      review: { ...none, model: "sonnet", reportLanguage: "pl" }, makeDefault: false,
    });
    expect(payload(draftOf(info()), info(), false).review).toEqual(none);
  });
  it("sends everything when it becomes the default", () => {
    const i = info({ model: "sonnet" });
    expect(payload(draftOf(i), i, true)).toEqual({ review: { ...defaults, model: "sonnet" }, makeDefault: true });
  });
  it("trims what was typed", () => {
    const i = info();
    expect(payload({ ...draftOf(i), model: " haiku " }, i, false).review.model).toBe("haiku");
  });
});

describe("languages", () => {
  it("shows names next to tags", () => {
    expect(languageName("uk")).toBe("Ukrainian (uk)");
    expect(languageName("pt-BR")).toBe("Brazilian Portuguese (pt-BR)");
    expect(languageName("not a tag")).toBe("not a tag");
  });
});

describe("providerAdvice", () => {
  const p = (problem: ProviderInfo["status"]["problem"], fix = ""): ProviderInfo => ({
    id: "claude", name: "Claude", models: [], status: { version: "2.1", problem, detail: "some detail", fix },
  });
  it("is silent when the provider is ready", () => {
    expect(providerAdvice(p(""))).toBeNull();
  });
  it("names the command that helps", () => {
    expect(providerAdvice(p("not-set-up", "rabbithole init"))?.command).toBe("rabbithole init");
    expect(providerAdvice(p("signed-out", "claude auth login"))?.command).toBe("claude auth login");
    expect(providerAdvice(p("not-installed"))?.text).toContain("Claude Code");
    expect(providerAdvice(p("unknown"))?.text).toContain("some detail");
  });
});
