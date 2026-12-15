// Names from the code in the guide's answers. The analyzer knows what they stand for, not the model.
import type { Definition } from "../types";
import { inline, parse } from "./markdown";

/** What the text is about: names are looked for there first. */
export interface Near {
  symbol?: string;
  path?: string;
  line?: number;
}
export type Found = Record<string, Definition[]>;

export interface CodeLinks {
  resolve: (names: string[], near: Near) => Promise<Found>;
  open: (name: string, symbols: Definition[], at: { x: number; y: number }) => void;
}

/** The fragments marked as code, without places, which are links already. */
export function codeNames(text: string): string[] {
  const out = new Set<string>();
  for (const b of parse(text)) {
    if (b.kind === "code") continue;
    for (const line of b.kind === "list" ? b.items : [b.text]) for (const t of inline(line)) if (t.kind === "code") out.add(t.text);
  }
  return [...out];
}

/** A line about the whole change is about the first place it mentions. */
export function nearLine(text: string, near: Near): Near {
  if (near.symbol || near.path) return near;
  const t = inline(text).find((t) => t.kind === "link");
  return t?.kind === "link" ? { path: t.path, line: t.line } : near;
}

/** Asks about every name once per context; failures are not remembered. */
export function createNames(ask: (names: string[], near: Near) => Promise<Found>): CodeLinks["resolve"] {
  const known = new Map<string, Promise<Definition[]>>();
  return async (names, near) => {
    const key = (n: string) => JSON.stringify([near.symbol, near.path, near.line, n]);
    const fresh = names.filter((n) => !known.has(key(n)));
    if (fresh.length) {
      const all = ask(fresh, near);
      for (const n of fresh) {
        known.set(
          key(n),
          all.then(
            (f) => (Object.hasOwn(f, n) ? f[n] : []),
            () => {
              known.delete(key(n));
              return [];
            },
          ),
        );
      }
    }
    const found = await Promise.all(names.map(async (n) => [n, await known.get(key(n))!] as const));
    return Object.fromEntries(found.filter(([, s]) => s.length > 0));
  };
}
