import { go, goLanguage } from "@codemirror/lang-go";
import type { Extension } from "@codemirror/state";
import type { Parser } from "@lezer/common";
import { languageOf } from "../languages";

/** What the editor needs for a language, by the ID the server gives it. */
const support: Record<string, { editor: () => Extension; parser: Parser }> = {
  go: { editor: go, parser: goLanguage.parser },
};

const of = (path: string) => support[languageOf(path)?.id ?? ""];

/** Colors and indentation for the editor. */
export const editorLanguage = (path: string): Extension => of(path)?.editor() ?? [];

/** Parser for code outside of the editor, if there is one. */
export const parserOf = (path: string): Parser | undefined => of(path)?.parser;
