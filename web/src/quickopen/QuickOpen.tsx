import { useEffect, useMemo, useRef, useState } from "react";
import { rank } from "./fuzzy";
import { testClass } from "../files/buildTree";

interface Props {
  paths: string[];
  changed: Set<string>;
  onPick: (path: string) => void;
  onClose: () => void;
}

/** Palette over the files of the project. */
export function QuickOpen({ paths, changed, onPick, onClose }: Props) {
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const results = useMemo(() => rank(q, paths, changed).slice(0, 50), [q, paths, changed]);
  useEffect(() => input.current?.focus(), []);
  useEffect(() => setSel(0), [q]);

  return (
    <div className="qo-backdrop" onMouseDown={onClose}>
      <div className="qo" onMouseDown={(e) => e.stopPropagation()}>
        <input
          ref={input}
          value={q}
          placeholder="Go to file…"
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setSel((s) => Math.min(s + 1, results.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setSel((s) => Math.max(s - 1, 0));
            } else if (e.key === "Enter" && results[sel]) {
              onPick(results[sel]);
            } else if (e.key === "Escape") {
              e.stopPropagation(); // the same key goes one level up in the editor
              onClose();
            }
          }}
        />
        <div className="qo-list">
          {results.map((p, i) => (
            <div key={p} className={`qo-row${testClass(p)}${i === sel ? " sel" : ""}`} onMouseEnter={() => setSel(i)} onClick={() => onPick(p)}>
              <span className="qo-base">{p.split("/").pop()}</span> <span className="qo-dir">{p}</span>
              {changed.has(p) && <span className="qo-changed">changed</span>}
            </div>
          ))}
          {results.length === 0 && <div className="empty">No matches</div>}
        </div>
      </div>
    </div>
  );
}
