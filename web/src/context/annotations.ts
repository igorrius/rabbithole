import type { DiffDoc } from "../diff/diffDoc";
import type { CodeSymbol, FileContext, LinkedSymbol, SymbolContext } from "../types";

export interface Annotation {
  /** 0-based document line the annotation is placed under. */
  index: number;
  kind: "callers" | "block" | "similar";
  /** The changed symbol the annotation belongs to. */
  symbol: CodeSymbol;
  items: LinkedSymbol[];
  total: number;
  similar?: SymbolContext["similar"];
}

/** Callers from the file itself come first: they are the nearest to read. */
function hereFirst(callers: LinkedSymbol[], path: string): LinkedSymbol[] {
  return [...callers.filter((c) => c.site.path === path), ...callers.filter((c) => c.site.path !== path)];
}

/** Caller links under signatures; expandable callees and type definitions under added lines. */
export function annotationsFor(ctx: FileContext, doc: DiffDoc): Annotation[] {
  const byLine = new Map<number, number>();
  doc.lineMeta.forEach((m, i) => m.newNo > 0 && byLine.set(m.newNo, i));
  const out: Annotation[] = [];
  for (const s of ctx.symbols) {
    const sig = byLine.get(s.symbol.loc.line);
    if (sig !== undefined && s.callers.length > 0) out.push({ index: sig, kind: "callers", symbol: s.symbol, items: hereFirst(s.callers, s.symbol.loc.path), total: s.callersTotal });
    if (sig !== undefined && s.similar.length > 0) out.push({ index: sig, kind: "similar", symbol: s.symbol, items: [], total: 0, similar: s.similar });

    const calls = new Map<number, LinkedSymbol[]>();
    const types = new Set<string>();
    const isType = (c: LinkedSymbol) => c.kind === "use" && c.symbol.kind === "type";
    for (const c of [...s.calls.filter((c) => c.kind !== "use"), ...s.calls.filter(isType)]) {
      const i = byLine.get(c.site.line);
      if (i === undefined || doc.lineMeta[i].kind !== "add" || c.site.path !== s.symbol.loc.path) continue;
      if (c.symbol.id === s.symbol.id || types.has(c.symbol.id)) continue;
      if (isType(c)) types.add(c.symbol.id);
      const items = calls.get(i) ?? [];
      if (!items.some((x) => x.symbol.id === c.symbol.id)) calls.set(i, [...items, c]);
    }
    for (const [index, items] of calls) out.push({ index, kind: "block", symbol: s.symbol, items, total: items.length });
  }
  return out.sort((a, b) => a.index - b.index);
}

export interface Fold {
  /** First and last folded document lines, 0-based. */
  from: number;
  to: number;
}

const FOLD_OVER = 12; // longer unchanged runs are folded
const FOLD_MIN = 4; // shorter leftovers are not worth a click
const NEAR_HUNK = 3;

/** Unchanged runs to fold. Lines in keep stay visible; a fold with an opened line stays open. */
export function foldsFor(doc: DiffDoc, keep: Set<number>, opened: Set<number>): Fold[] {
  if (doc.whole || doc.hunkStarts.length === 0) return [];
  const out: Fold[] = [];
  const meta = doc.lineMeta;
  const isCode = (i: number) => i >= 0 && i < meta.length && meta[i].kind !== "grey" && meta[i].kind !== "gap";
  for (let i = 0; i < meta.length; i++) {
    if (meta[i].kind !== "grey") continue;
    let end = i;
    while (end + 1 < meta.length && meta[end + 1].kind === "grey") end++;
    if (end - i + 1 > FOLD_OVER) {
      const first = isCode(i - 1) ? i + NEAR_HUNK : i;
      const last = isCode(end + 1) ? end - NEAR_HUNK : end;
      let start = first;
      for (let j = first; j <= last + 1; j++) {
        if (j <= last && !keep.has(meta[j].newNo)) continue;
        const piece = { from: start, to: j - 1 };
        const isOpen = meta.slice(piece.from, piece.to + 1).some((m) => opened.has(m.newNo));
        if (piece.to - piece.from + 1 >= FOLD_MIN && !isOpen) out.push(piece);
        start = j + 1;
      }
    }
    i = end;
  }
  return out;
}
