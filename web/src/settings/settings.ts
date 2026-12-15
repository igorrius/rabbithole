import type { ProviderInfo, ReviewSettings, SettingsInfo } from "../types";

const FIELDS = ["provider", "model", "fastModel", "explainLanguage", "reportLanguage"] as const;

/** The fast model that follows the thorough one; said outright, because an empty value follows the default. */
export const SAME = "same";

const shown = (s: ReviewSettings): ReviewSettings => ({ ...s, fastModel: s.fastModel || SAME });

/** What the form shows at first: the values that apply now. */
export const draftOf = (s: SettingsInfo): ReviewSettings => shown(s.effective);

export const differs = (draft: ReviewSettings, from: ReviewSettings): boolean => FIELDS.some((f) => draft[f].trim() !== shown(from)[f]);

export const changed = (draft: ReviewSettings, s: SettingsInfo): boolean => differs(draft, s.effective);

/**
 * The request for a draft. Fields equal to the default stay empty, so a later change of the default reaches this review.
 * The default models are those of the default provider: for another one they are always sent.
 */
export function payload(draft: ReviewSettings, s: SettingsInfo, makeDefault: boolean): { review: ReviewSettings; makeDefault: boolean } {
  const review = { ...draft };
  const another = draft.provider !== s.defaults.provider;
  for (const f of FIELDS) {
    const v = draft[f].trim();
    const follows = !makeDefault && !(another && (f === "model" || f === "fastModel"));
    review[f] = follows && v === shown(s.defaults)[f] ? "" : v;
  }
  return { review, makeDefault };
}

/** "Ukrainian (uk)", or the tag itself when it is unknown. */
/** "English" for "en". */
export const plainLanguage = (tag: string) => languageName(tag).replace(/ \(.*\)$/, "");

export function languageName(tag: string): string {
  try {
    const name = new Intl.DisplayNames(["en"], { type: "language", fallback: "none" }).of(tag);
    return name ? `${name} (${tag})` : tag;
  } catch {
    return tag; // not a valid tag
  }
}

/** What to do about a provider that cannot be used, or null when it can. */
export function providerAdvice(p: ProviderInfo): { text: string; command?: string } | null {
  const command = p.status.fix || undefined;
  switch (p.status.problem) {
    case "":
      return null;
    case "not-set-up":
      return { text: `${p.name} is not set up yet. Run this in a terminal:`, command };
    case "signed-out":
      return { text: `${p.name} is signed out. Sign in again in a terminal:`, command };
    case "not-installed":
      return { text: command ? `${p.status.detail} Then run:` : p.status.detail, command };
    default:
      return { text: `${p.name} cannot be used now: ${p.status.detail}` };
  }
}
