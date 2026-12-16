import { describe, expect, it } from "vitest";
import type { ProviderInfo, ReviewSettings, SettingsInfo } from "../types";
import { SAME, atDefault, changed, complete, draftOf, languageName, payload, providerAdvice, plainLanguage, providerState } from "./settings";

const defaults: ReviewSettings = { provider: "claude", model: "opus", fastProvider: "", fastModel: "", explainLanguage: "uk", reportLanguage: "en" };
const none: ReviewSettings = { provider: "", model: "", fastProvider: "", fastModel: "", explainLanguage: "", reportLanguage: "" };
const info = (review: Partial<ReviewSettings> = {}): SettingsInfo => {
  const r = { ...none, ...review };
  const effective = Object.fromEntries(Object.entries(defaults).map(([k, v]) => [k, r[k as keyof ReviewSettings] || v])) as unknown as ReviewSettings;
  return { review: r, defaults, effective, languages: ["uk", "en"], recent: [] };
};

describe("plainLanguage", () => {
  it("is a name for a tab", () => {
    expect(plainLanguage("en")).toBe("English");
    expect(plainLanguage("??")).toBe("??");
  });
});

describe("draft", () => {
  it("starts from what applies now", () => {
    expect(draftOf(info({ model: "sonnet" }))).toEqual({ ...defaults, model: "sonnet", fastModel: SAME });
  });
  it("knows when there is something to save", () => {
    const i = info();
    expect(changed(draftOf(i), i)).toBe(false);
    expect(changed({ ...draftOf(i), model: "haiku" }, i)).toBe(true);
    expect(changed({ ...draftOf(i), model: " opus " }, i)).toBe(false);
  });
});

describe("atDefault", () => {
  it("tells whether new reviews use the same already", () => {
    const i = info({ model: "sonnet" });
    expect(atDefault(draftOf(i), i)).toBe(false);
    expect(atDefault({ ...draftOf(i), model: "opus" }, i)).toBe(true);
  });
  it("is never so while no default model is chosen", () => {
    const i = { ...info(), defaults: { ...defaults, model: "" }, effective: { ...defaults, model: "" } };
    expect(atDefault(draftOf(i), i)).toBe(false);
  });
});

describe("payload", () => {
  it("leaves fields that equal the default empty, so they follow it later", () => {
    const i = info({ model: "sonnet" });
    expect(payload({ ...draftOf(i), reportLanguage: "pl" }, i, false)).toEqual({
      review: { ...none, provider: "claude", model: "sonnet", reportLanguage: "pl" }, makeDefault: false,
    });
    expect(payload(draftOf(info()), info(), false).review).toEqual(none);
  });
  it("sends everything when it becomes the default", () => {
    const i = info({ model: "sonnet" });
    expect(payload(draftOf(i), i, true)).toEqual({ review: { ...defaults, model: "sonnet", fastModel: SAME }, makeDefault: true });
  });
  it("trims what was typed", () => {
    const i = info();
    expect(payload({ ...draftOf(i), model: " haiku " }, i, false).review.model).toBe("haiku");
  });
});

describe("another provider", () => {
  it("is sent with its models, also when they have the name of a default one", () => {
    const i = info();
    i.defaults = { ...defaults, fastProvider: "claude", fastModel: "haiku" };
    const draft = { ...draftOf(i), provider: "other", model: "opus", fastProvider: "claude", fastModel: "haiku" };
    expect(payload(draft, i, false).review).toEqual({ ...none, provider: "other", model: "opus", fastProvider: "claude", fastModel: "haiku" });
  });
  it("can answer questions only", () => {
    const i = info();
    const draft = { ...draftOf(i), fastProvider: "other", fastModel: "small" };
    expect(changed(draft, i)).toBe(true);
    expect(payload(draft, i, false).review).toEqual({ ...none, fastProvider: "other", fastModel: "small" });
  });
  it("may have a model of the same name", () => {
    const i = info({ fastProvider: "claude", fastModel: "m" });
    expect(changed({ ...draftOf(i), fastProvider: "other" }, i)).toBe(true);
  });
});

describe("complete", () => {
  it("is not, while the name of a model is still to be typed", () => {
    const i = info();
    expect(complete(draftOf(i), i)).toBe(true);
    expect(complete({ ...draftOf(i), model: " " }, i)).toBe(false);
    expect(complete({ ...draftOf(i), fastProvider: "claude", fastModel: "" }, i)).toBe(false);
  });
  it("is without a model if there has never been one", () => {
    const i = info();
    i.effective = i.defaults = { ...none, reportLanguage: "en" };
    expect(complete(draftOf(i), i)).toBe(true);
  });
});

describe("the same model for questions", () => {
  it("can be chosen against another default", () => {
    const i = info();
    i.defaults = { ...defaults, fastProvider: "claude", fastModel: "haiku" };
    i.effective = { ...i.effective, fastProvider: "claude", fastModel: "haiku" };
    const draft = { ...draftOf(i), fastProvider: "", fastModel: SAME };
    expect(changed(draft, i)).toBe(true);
    expect(payload(draft, i, false).review.fastModel).toBe(SAME);
    expect(payload(draftOf(i), i, false).review.fastModel).toBe("");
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
    id: "claude", name: "Claude", models: [], status: { program: "", version: "2.1", problem, detail: "some detail.", fix },
  });
  it("is silent when the provider is ready", () => {
    expect(providerAdvice(p(""))).toBeNull();
    expect(providerState(p(""))).toBe("ready");
  });
  it("comes with the state in two words", () => {
    expect((["not-set-up", "signed-out", "not-installed", "unknown"] as const).map((x) => providerState(p(x)))).toEqual(["not set up", "signed out", "not installed", "does not work"]);
  });
  it("names the command that helps", () => {
    expect(providerAdvice(p("signed-out", "claude auth login"))?.command).toBe("claude auth login");
    expect(providerAdvice(p("not-installed", "rabbithole init"))).toEqual({ text: "some detail. Then run:", command: "rabbithole init" });
    expect(providerAdvice(p("not-installed"))?.text).toBe("some detail.");
    expect(providerAdvice(p("unknown"))?.text).toContain("some detail");
  });
});
