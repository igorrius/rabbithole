import { useState } from "react";
import { baseName } from "../nav/symbols";
import type { Hint } from "../types";
import { hintMark } from "./hints";
import { Short } from "./Rendered";

/** Notes of the guide as a list that leads to their lines. */
export function HintList({ title, hints, onOpen }: { title?: string; hints: Hint[]; onOpen: (path: string, line: number) => void }) {
  if (hints.length === 0) return null;
  return (
    <div className="guide-hints">
      {title && <b>{title}</b>}
      {hints.map((h) => (
        <button key={h.id} className={`hint-${h.kind}`} onClick={() => onOpen(h.path, h.line)} title={`${h.path}:${h.line}`}>
          <span className="hint-mark">{hintMark[h.kind]}</span> <span className="guide-place">{`${baseName(h.path)}:${h.line}`}</span> <Short text={h.text} />
        </button>
      ))}
    </div>
  );
}

/** Notes the reviewer has dismissed, folded: they stay away until their code changes, unless brought back. */
export function DismissedList({ hints, onOpen, onRestore }: { hints: Hint[]; onOpen: (path: string, line: number) => void; onRestore: (h: Hint) => void }) {
  const [open, setOpen] = useState(false);
  if (hints.length === 0) return null;
  return (
    <div className="dismissed">
      <button className="guide-toggle" onClick={() => setOpen(!open)} aria-expanded={open} title="They stay away until the code at their lines changes">
        {open ? "▾" : "▸"} Dismissed ({hints.length})
      </button>
      {open &&
        hints.map((h) => (
          <div key={h.id} className="dismissed-row">
            <HintList hints={[h]} onOpen={onOpen} />
            <button className="guide-small" onClick={() => onRestore(h)}>
              Bring back
            </button>
          </div>
        ))}
    </div>
  );
}
