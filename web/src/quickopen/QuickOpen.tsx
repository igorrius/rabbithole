import { useEffect, useMemo, useRef, useState } from "react";
import { rank } from "./fuzzy";
import { byPath, parsePlace, type PastedPlace } from "./place";
import { mix, type Found } from "./mix";
import { testClass } from "../files/buildTree";
import { baseName, symbolLabel } from "../nav/symbols";
import type { CodeSymbol } from "../types";

interface Props {
  paths: string[];
  changed: Set<string>;
  /** With the line that was typed or pasted, 0 without one. */
  onPick: (path: string, at: PastedPlace) => void;
  /** Declarations of the repository by a part of their name; absent until the analysis is done. */
  findSymbols?: (query: string) => Promise<CodeSymbol[]>;
  onPickSymbol: (s: CodeSymbol) => void;
  onClose: () => void;
}

/** Whether what was typed may be the name of a function or a type, not a path or a place. */
export const nameLike = (at: PastedPlace) => at.line === 0 && at.path.length >= 2 && !/[/\\\s]/.test(at.path);

const WAIT = 120; // ms of no typing before the server is asked

/** Palette over the files of the project and the functions and types in them. Also takes a pasted path or link, with a line. */
export function QuickOpen({ paths, changed, onPick, findSymbols, onPickSymbol, onClose }: Props) {
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(0);
  const [symbols, setSymbols] = useState<{ query: string; list: CodeSymbol[] }>({ query: "", list: [] });
  const input = useRef<HTMLInputElement>(null);
  const at = useMemo(() => parsePlace(q), [q]);
  const asName = nameLike(at);
  useEffect(() => {
    if (!findSymbols || !asName) return;
    let stale = false;
    const t = setTimeout(() => {
      findSymbols(at.path).then(
        (list) => !stale && setSymbols({ query: at.path, list }),
        () => !stale && setSymbols({ query: at.path, list: [] }), // the files are still there
      );
    }, WAIT);
    return () => {
      stale = true;
      clearTimeout(t);
    };
  }, [findSymbols, asName, at.path]);
  const results = useMemo(() => {
    const files = [...new Set([...byPath(at.path, paths, changed), ...rank(at.path, paths, changed)])].slice(0, 50);
    return mix(at.path, files, asName && symbols.query === at.path ? symbols.list : []);
  }, [at, paths, changed, asName, symbols]);
  useEffect(() => input.current?.focus(), []);
  useEffect(() => setSel(0), [q]);
  useEffect(() => setSel((s) => Math.min(s, Math.max(results.length - 1, 0))), [results]);

  const pick = (r: Found) => (r.kind === "file" ? onPick(r.path, at) : onPickSymbol(r.symbol));

  return (
    <div className="qo-backdrop" onMouseDown={onClose}>
      <div className="qo" onMouseDown={(e) => e.stopPropagation()}>
        <input
          ref={input}
          value={q}
          placeholder="File, function or type name, or paste a path with a line or a link"
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setSel((s) => Math.min(s + 1, results.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setSel((s) => Math.max(s - 1, 0));
            } else if (e.key === "Enter" && results[sel]) {
              pick(results[sel]);
            } else if (e.key === "Escape") {
              e.stopPropagation(); // the same key goes one level up in the editor
              onClose();
            }
          }}
        />
        <div className="qo-list">
          {results.map((r, i) =>
            r.kind === "file" ? (
              <div key={`f:${r.path}`} className={`qo-row${testClass(r.path)}${i === sel ? " sel" : ""}`} onMouseEnter={() => setSel(i)} onClick={() => pick(r)}>
                <span className="qo-base">{r.path.split("/").pop()}{at.line > 0 && <span className="qo-line">:{at.line}</span>}</span> <span className="qo-dir">{r.path}</span>
                {changed.has(r.path) && <span className="qo-changed">changed</span>}
              </div>
            ) : (
              <div key={`s:${r.symbol.id}`} className={`qo-row qo-symbol${r.symbol.test ? " test-code" : ""}${i === sel ? " sel" : ""}`} onMouseEnter={() => setSel(i)} onClick={() => pick(r)} title={r.symbol.signature}>
                <span className="qo-kind">{r.symbol.kind}</span> <span className="qo-base">{symbolLabel(r.symbol)}</span>{" "}
                <span className="qo-at">{baseName(r.symbol.loc.path)}:{r.symbol.loc.line}</span>
                <span className="qo-dir">{r.symbol.loc.path.slice(0, -baseName(r.symbol.loc.path).length - 1)}</span>
                {changed.has(r.symbol.loc.path) && <span className="qo-changed">changed</span>}
              </div>
            ),
          )}
          {results.length === 0 && <div className="empty">No matches</div>}
          {!findSymbols && asName && <div className="qo-wait">Functions and types can be found once the analysis is done</div>}
        </div>
      </div>
    </div>
  );
}
