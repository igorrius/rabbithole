import { expect, it } from "vitest";
import { setColors } from "./colors";

it("switches only the rules about light and dark, any number of times", () => {
  const theme = { mediaText: "(prefers-color-scheme: light)" };
  const narrow = { mediaText: "(max-width: 600px)" };
  const sheets = [{ cssRules: [{ media: theme }, { media: narrow }, {}] }] as unknown as CSSStyleSheet[];
  setColors(false, sheets);
  expect([theme.mediaText, narrow.mediaText]).toEqual(["not all", "(max-width: 600px)"]);
  setColors(true, sheets);
  expect(theme.mediaText).toBe("all");
});
