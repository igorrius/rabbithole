/** A language whose code is analyzed, as the server describes it. */
export interface Language {
  id: string;
  name: string;
  /** Endings of file names; those of tests are in `tests`. */
  extensions: string[];
  tests: string[];
}

let known: Language[] = [];

/** Called once, when the review is loaded and before anything of it is shown. */
export function setLanguages(list: Language[]) {
  known = list;
}

export const languageOf = (path: string) => known.find((l) => l.extensions.some((e) => path.endsWith(e)));

/** Whether the names in a file can be followed. */
export const isCode = (path: string) => languageOf(path) !== undefined;

export const isTest = (path: string) => known.some((l) => l.tests.some((e) => path.endsWith(e)));

/** "Go", for people. */
export const languageNames = () => known.map((l) => l.name).join(" or ");
