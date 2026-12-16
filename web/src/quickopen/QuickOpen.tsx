import { useEffect, useMemo, useRef, useState } from "react";
import { rank } from "./fuzzy";
import { byPath, parsePlace, type PastedPlace } from "./place";
import { testClass } from "../files/buildTree";

interface Props {
  paths: string[];
  changed: Set<string>;
  /** With the line that was typed or pasted, 0 without one. */
  onPick: (path: string, at: PastedPlace) => void;
  onClose: () => void;
}

/** Palette over the files of the project. Also takes a pasted path or link, with a line. */
export function QuickOpen({ paths, changed, onPick, onClose }: Props) {
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const at = useMemo(() => parsePlace(q), [q]);
  const results = useMemo(() => [...new Set([...byPath(at.path, paths, changed), ...rank(at.path, paths, changed)])].slice(0, 50), [at, paths, changed]);
  useEffect(() => input.current?.focus(), []);
  useEffect(() => setSel(0), [q]);

  return (
    <div className="qo-backdrop" onMouseDown={onClose}>
      <div className="qo" onMouseDown={(e) => e.stopPropagation()}>
        <input
          ref={input}
          value={q}
          placeholder="File name, or paste a path with a line or a link"
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setSel((s) => Math.min(s + 1, results.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setSel((s) => Math.max(s - 1, 0));
            } else if (e.key === "Enter" && results[sel]) {
              onPick(results[sel], at);
            } else if (e.key === "Escape") {
              e.stopPropagation(); // the same key goes one level up in the editor
              onClose();
            }
          }}
        />
        <div className="qo-list">
          {results.map((p, i) => (
            <div key={p} className={`qo-row${testClass(p)}${i === sel ? " sel" : ""}`} onMouseEnter={() => setSel(i)} onClick={() => onPick(p, at)}>
              <span className="qo-base">{p.split("/").pop()}{at.line > 0 && <span className="qo-line">:{at.line}</span>}</span> <span className="qo-dir">{p}</span>
              {changed.has(p) && <span className="qo-changed">changed</span>}
            </div>
          ))}
          {results.length === 0 && <div className="empty">No matches</div>}
        </div>
      </div>
    </div>
  );
}
