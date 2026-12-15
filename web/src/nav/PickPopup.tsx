import { useEffect, useRef, useState, type ReactNode } from "react";

interface Props {
  title: ReactNode;
  rows: { text: string; place: string }[];
  onPick: (index: number) => void;
  onClose: () => void;
}

/** A list of places to choose from. Arrows select, Enter picks, Esc closes. */
export function PickPopup({ title, rows, onPick, onClose }: Props) {
  const [sel, setSel] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current?.focus();
  }, []);
  // Braces matter: browsers may return a promise here, and React would take it for a cleanup.
  useEffect(() => {
    box.current?.querySelector(".sel")?.scrollIntoView({ block: "nearest" });
  }, [sel]);

  return (
    <div className="qo-backdrop" onMouseDown={onClose}>
      <div
        className="qo usages"
        ref={box}
        tabIndex={-1}
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "ArrowDown") setSel((s) => Math.min(s + 1, rows.length - 1));
          else if (e.key === "ArrowUp") setSel((s) => Math.max(s - 1, 0));
          else if (e.key === "Enter" && rows[sel]) onPick(sel);
          else if (e.key === "Escape") onClose();
          else return;
          e.preventDefault();
        }}
      >
        <div className="panel-title">{title}</div>
        <div className="qo-list">
          {rows.map((r, i) => (
            <div key={i} className={`qo-row${i === sel ? " sel" : ""}`} onMouseEnter={() => setSel(i)} onClick={() => onPick(i)}>
              <span className="usage-text">{r.text}</span>
              <span className="qo-dir">{r.place}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
