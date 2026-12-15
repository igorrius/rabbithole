import { useEffect, useRef, useState } from "react";
import type { CodeSymbol, Usages } from "../types";
import { symbolLabel } from "./symbols";

interface Props {
  symbol: CodeSymbol;
  usages: Usages;
  onPick: (u: Usages["locations"][number]) => void;
  onClose: () => void;
}

/** The list of usages. Arrows select, Enter dives, Esc closes. */
export function UsagesPopup({ symbol, usages, onPick, onClose }: Props) {
  const [sel, setSel] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current?.focus();
  }, []);
  // Braces matter: browsers may return a promise here, and React would take it for a cleanup.
  useEffect(() => {
    box.current?.querySelector(".sel")?.scrollIntoView({ block: "nearest" });
  }, [sel]);
  const list = usages.locations;

  return (
    <div className="qo-backdrop" onMouseDown={onClose}>
      <div
        className="qo usages"
        ref={box}
        tabIndex={-1}
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "ArrowDown") setSel((s) => Math.min(s + 1, list.length - 1));
          else if (e.key === "ArrowUp") setSel((s) => Math.max(s - 1, 0));
          else if (e.key === "Enter" && list[sel]) onPick(list[sel]);
          else if (e.key === "Escape") onClose();
          else return;
          e.preventDefault();
        }}
      >
        <div className="panel-title">
          Usages of {symbolLabel(symbol)} ({list.length < usages.total ? `${list.length} of ${usages.total}` : usages.total})
        </div>
        <div className="qo-list">
          {list.map((u, i) => (
            <div key={`${u.path}:${u.line}`} className={`qo-row${i === sel ? " sel" : ""}`} onMouseEnter={() => setSel(i)} onClick={() => onPick(u)}>
              <span className="usage-text">{u.text}</span>
              <span className="qo-dir">
                {u.path}:{u.line}
              </span>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
