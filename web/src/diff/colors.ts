import { go, goLanguage } from "@codemirror/lang-go";
import { java, javaLanguage } from "@codemirror/lang-java";
import { javascript, jsxLanguage, tsxLanguage, typescriptLanguage } from "@codemirror/lang-javascript";
import { php } from "@codemirror/lang-php";
import { python, pythonLanguage } from "@codemirror/lang-python";
import { rust, rustLanguage } from "@codemirror/lang-rust";
import { StandardSQL, sql } from "@codemirror/lang-sql";
import { StreamLanguage } from "@codemirror/language";
import { csharp } from "@codemirror/legacy-modes/mode/clike";
import type { Extension } from "@codemirror/state";
import type { Parser } from "@lezer/common";
import { languageOf } from "../languages";

interface Support {
  editor: (path: string) => Extension;
  parser: (path: string) => Parser;
}

const cs = StreamLanguage.define(csharp);

const isTyped = (path: string) => /\.[cm]?tsx?$/.test(path);
/** "<T>x" is a conversion in TypeScript and an element everywhere else. */
const hasElements = (path: string) => !/\.[cm]?ts$/.test(path);

/** What the editor needs for a language, by the ID the server gives it. */
const support: Record<string, Support> = {
  go: { editor: go, parser: () => goLanguage.parser },
  ts: {
    editor: (p) => javascript({ typescript: isTyped(p), jsx: hasElements(p) }),
    parser: (p) => (!hasElements(p) ? typescriptLanguage : isTyped(p) ? tsxLanguage : jsxLanguage).parser,
  },
  py: { editor: python, parser: () => pythonLanguage.parser },
  rs: { editor: rust, parser: () => rustLanguage.parser },
  java: { editor: java, parser: () => javaLanguage.parser },
  cs: { editor: () => cs, parser: () => cs.parser },
  // A piece of a file does not begin with "<?php".
  php: { editor: () => php(), parser: () => php({ plain: true }).language.parser },
};

/** Files that no language of the server reads, colored by the ending of their name only. */
const plain: [RegExp, Support][] = [[/\.sql$/i, { editor: () => sql(), parser: () => StandardSQL.language.parser }]];

const of = (path: string) => support[languageOf(path)?.id ?? ""] ?? plain.find(([e]) => e.test(path))?.[1];

/** Whether the page can color a language. */
export const hasColors = (id: string) => id in support;

/** Colors and indentation for the editor. */
export const editorLanguage = (path: string): Extension => of(path)?.editor(path) ?? [];

/** Parser for code outside of the editor, if there is one. */
export const parserOf = (path: string): Parser | undefined => of(path)?.parser(path);
