import type { CodeSymbol } from "../types";

export type Found = { kind: "file"; path: string } | { kind: "symbol"; symbol: CodeSymbol };

/**
 * Files and declarations in one list, as close to what was typed as they are: a file of
 * that name, a function or type of that name, files whose name holds it, declarations
 * that begin with it, files that only hold its letters, the other declarations. Both
 * lists come in their own order already, which stays within each step.
 */
export function mix(query: string, files: string[], symbols: CodeSymbol[]): Found[] {
  const q = query.trim().toLowerCase();
  const fileStep = (path: string) => {
    const base = path.slice(path.lastIndexOf("/") + 1).toLowerCase();
    const dot = base.lastIndexOf(".");
    if (base === q || (dot > 0 && base.slice(0, dot) === q)) return 0;
    return base.includes(q) ? 2 : 4;
  };
  const symbolStep = (s: CodeSymbol) => {
    const name = s.name.slice(s.name.lastIndexOf(".") + 1).toLowerCase();
    if (name === q) return 1;
    return name.startsWith(q) ? 3 : 5;
  };
  const rows = [
    ...files.map((path) => ({ found: { kind: "file", path } as Found, step: fileStep(path) })),
    ...symbols.map((symbol) => ({ found: { kind: "symbol", symbol } as Found, step: symbolStep(symbol) })),
  ];
  return rows.sort((a, b) => a.step - b.step).map((r) => r.found);
}
