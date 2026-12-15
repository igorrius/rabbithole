/** Files outside the repository have paths like "lib:github.com/x/y@v1.2.0/z.go" and "lib:std/net/http/server.go". */
const PREFIX = "lib:";

export const isLibrary = (path: string | null): boolean => path?.startsWith(PREFIX) ?? false;

/** The path as people read it. */
export const shownPath = (path: string): string => (isLibrary(path) ? path.slice(PREFIX.length) : path);

export const libraryKind = (path: string): string => (path.startsWith(`${PREFIX}std/`) ? "standard library" : "library");

/** The beginning of a comment, as much as fits into a hint. */
export function docStart(doc: string, lines = 6): string {
  const all = doc.split("\n");
  return all.length > lines ? `${all.slice(0, lines).join("\n").trimEnd()} …` : doc;
}
