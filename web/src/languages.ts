/** A programming language, as the server describes it. */
export interface Language {
  id: string;
  name: string;
  /** Endings of file names; those of tests are in `tests`. */
  extensions: string[];
  tests: string[];
  /** Beginnings of the names of test files, and directories with tests only. */
  testStarts: string[] | null;
  testDirs: string[] | null;
  /** 1: what files declare; 2: also what names stand for, and calls; 3: also entry points and markers. */
  level: number;
  /** Not yet tried on a real repository. */
  experimental: boolean;
}

const LINKS = 2;

let known: Language[] = [];

/** Called once, when the review is loaded and before anything of it is shown. */
export function setLanguages(list: Language[]) {
  known = list;
}

export const allLanguages = () => known;

export const languageOf = (path: string) => known.find((l) => l.extensions.some((e) => path.endsWith(e)));

/** Whether it is known what a file declares. */
export const isCode = (path: string) => languageOf(path) !== undefined;

/** Whether the names in a file can be followed. */
export const hasLinks = (path: string) => (languageOf(path)?.level ?? 0) >= LINKS;

export function isTest(path: string): boolean {
  const l = languageOf(path);
  if (!l) return false;
  const name = path.slice(path.lastIndexOf("/") + 1);
  return l.tests.some((e) => path.endsWith(e)) || !!l.testStarts?.some((s) => name.startsWith(s)) || !!l.testDirs?.some((d) => `/${path}`.includes(`/${d}/`));
}

/** "Go", for people: languages in which names can be followed. */
export const languageNames = () => known.filter((l) => l.level >= LINKS).map((l) => l.name).join(" or ");

/** Why a name cannot be followed, or "". */
export function noLinks(path: string): string {
  const l = languageOf(path);
  if (l && l.level < LINKS) return `What names stand for is not known yet in ${l.name}`;
  return l ? "" : `Names are known in ${languageNames()} files only`;
}

/** What rabbithole can do with a language. */
export const levelText = (level: number) =>
  ["Diff only", "Colors, changed functions, similar code", "Also navigation and calls", "Also routes, behavior and markers"][level] ?? "";
