/** A place in the code as people paste it: from an editor, a terminal, a stack trace, a link. */
export interface PastedPlace {
  /** With forward slashes; may begin anywhere, not only at the root of the repository. */
  path: string;
  /** 0 without a line. */
  line: number;
  col?: number;
}

const WRAPPED = /^(?:`(.*)`|"(.*)"|'(.*)'|\((.*)\)|<(.*)>)$/;
const COLON = /^(.+?):(\d+)(?::(\d+))?(?:[-:,\s].*)?$/; // a.go:12, a.go:12:5: message, a.go:12 +0x1d
const HASH = /^(.+?)#L(\d+)(?:C(\d+))?(?:-.*)?$/; // a.go#L12-L20

/** Reads a path with or without a line. Text that is no path comes back as it is. */
export function parsePlace(text: string): PastedPlace {
  let s = text.trim();
  s = WRAPPED.exec(s)?.slice(1).find((x) => x !== undefined) ?? s;
  if (/^[a-z][\w+.-]*:\/\//i.test(s)) s = fromLink(s);
  s = s.replace(/^@/, "").replaceAll("\\", "/");
  const m = HASH.exec(s) ?? COLON.exec(s);
  if (!m) return { path: s.replace(/(?::|#L?)$/, ""), line: 0 };
  const col = Number(m[3] ?? 0);
  return { path: m[1], line: Number(m[2]), ...(col ? { col } : {}) };
}

/** Keeps the path and the line of a link; the branch in it goes, as everything before the path in the repository. */
function fromLink(link: string): string {
  const [, rest, hash] = /^[^:]+:\/\/[^/?#]*([^?#]*)(?:\?[^#]*)?(#.*)?$/.exec(link)!;
  try {
    return decodeURIComponent(rest) + (hash ?? "");
  } catch {
    return rest + (hash ?? "");
  }
}

const segments = (path: string) => path.split("/").filter((s) => s && s !== "." && s !== "..");

/**
 * Files whose path ends like the given one, the longest match first: the folder of
 * the repository is another one on every computer. At least the name must be the same.
 */
export function byPath(given: string, paths: string[], changed: Set<string> = new Set()): string[] {
  const want = segments(given).reverse();
  if (want.length === 0) return [];
  return paths
    .filter((p) => p.endsWith(want[0]))
    .map((p) => {
      const have = p.split("/").reverse();
      let same = 0;
      while (same < have.length && have[same] === want[same]) same++;
      return { p, same, whole: same === have.length };
    })
    .filter((x) => x.same > 0)
    .sort((a, b) => b.same - a.same || Number(b.whole) - Number(a.whole) || Number(changed.has(b.p)) - Number(changed.has(a.p)))
    .map((x) => x.p);
}
