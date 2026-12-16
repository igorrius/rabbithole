import type { ProviderInfo, ReviewSettings, SettingsInfo } from "../types";

const FIELDS = ["provider", "model", "fastProvider", "fastModel", "explainLanguage", "reportLanguage"] as const;

/** The fast model that follows the thorough one; said outright, because an empty value follows the default. */
export const SAME = "same";

const shown = (s: ReviewSettings): ReviewSettings => (s.fastModel && s.fastModel !== SAME ? s : { ...s, fastProvider: "", fastModel: SAME });

/** What the form shows at first: the values that apply now. */
export const draftOf = (s: SettingsInfo): ReviewSettings => shown(s.effective);

export const differs = (draft: ReviewSettings, from: ReviewSettings): boolean => FIELDS.some((f) => draft[f].trim() !== shown(from)[f]);

export const changed = (draft: ReviewSettings, s: SettingsInfo): boolean => differs(draft, s.effective);

/** Whether new reviews use the values of a draft already, so there is nothing to keep for them. */
export const atDefault = (draft: ReviewSettings, s: SettingsInfo): boolean => !!s.defaults.model && !differs(draft, s.defaults);

/** Whether a draft can be saved: the name of a model may still have to be typed. */
export const complete = (draft: ReviewSettings, s: SettingsInfo): boolean => !!draft.fastModel.trim() && (!!draft.model.trim() || !s.effective.model);

/**
 * The request for a draft. What equals the default stays empty, so a later change of the default reaches this review.
 * A model and its provider go together. The default fast model belongs to the default provider: with another one it is always sent.
 */
export function payload(draft: ReviewSettings, s: SettingsInfo, makeDefault: boolean): { review: ReviewSettings; makeDefault: boolean } {
  const review = { ...draft };
  for (const f of FIELDS) review[f] = draft[f].trim();
  if (makeDefault) return { review, makeDefault };
  const usual = shown(s.defaults);
  const follows = (...fields: (typeof FIELDS)[number][]) => fields.every((f) => draft[f].trim() === usual[f]);
  const clear: (typeof FIELDS)[number][] = [];
  if (follows("provider", "model")) clear.push("provider", "model");
  if (follows("provider", "fastProvider", "fastModel")) clear.push("fastProvider", "fastModel");
  for (const f of ["explainLanguage", "reportLanguage"] as const) if (follows(f)) clear.push(f);
  for (const f of clear) review[f] = "";
  return { review, makeDefault };
}

/** "English" for "en". */
export const plainLanguage = (tag: string) => languageName(tag).replace(/ \(.*\)$/, "");

/** "Ukrainian (uk)", or the tag itself when it is unknown. */
export function languageName(tag: string): string {
  try {
    const name = new Intl.DisplayNames(["en"], { type: "language", fallback: "none" }).of(tag);
    return name ? `${name} (${tag})` : tag;
  } catch {
    return tag; // not a valid tag
  }
}

const STATES = { "": "ready", "not-set-up": "not set up", "signed-out": "signed out", "not-installed": "not installed", unknown: "does not work" };

/** The state of a provider in two words. */
export const providerState = (p: ProviderInfo): string => STATES[p.status.problem];

/** What to do about a connected provider that cannot be used, or null when it can. */
export function providerAdvice(p: ProviderInfo): { text: string; command?: string } | null {
  const command = p.status.fix || undefined;
  switch (p.status.problem) {
    case "":
      return null;
    case "signed-out":
      return { text: "Sign in again in a terminal:", command };
    case "not-installed":
      return { text: command ? `${p.status.detail} Then run:` : p.status.detail, command };
    default:
      return { text: p.status.detail };
  }
}
