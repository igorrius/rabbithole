import { useState } from "react";
import { keysOf } from "../keys";
import { symbolLabel } from "../nav/symbols";
import type { Location } from "../types";
import type { Fn, Fork, Step } from "./forks";

const SHOWN = 3;

interface Props {
  /** The function at the cursor, if the routes know it. */
  at: Fn | null;
  forks: Fork[];
  next: Step | null;
  opened: number;
  total: number;
  onDown: (fn: Fn, site: Location) => void;
  onNext: () => void;
}

function nextText(s: Step): string {
  if (s.kind === "deeper") return `Deeper: ${symbolLabel(s.to.symbol)}`;
  if (s.kind === "back") return `Back to ${symbolLabel(s.from.symbol)}, then ${symbolLabel(s.to.symbol)}`;
  return `Go on with ${symbolLabel(s.to.symbol)}`;
}

/** Where to go from here: the ways down from the function at the cursor, and one step that leads through all of them. */
export function ForkBar({ at, forks, next, opened, total, onDown, onNext }: Props) {
  const [all, setAll] = useState<string | null>(null);
  const whole = !!at && all === at.symbol.id;
  const shown = whole ? forks : forks.slice(0, SHOWN);
  return (
    <div className="forks" role="navigation" aria-label="Where to go from here">
      <span className={`fork-list${whole ? " whole" : ""}`}>
        {at && forks.length > 0 && <span className="ctx-dim">Deeper from here</span>}
        {at && forks.length === 0 && <span className="ctx-dim">The bottom of this way: {symbolLabel(at.symbol)} leads no deeper into the change</span>}
        {shown.map((f) => (
          <button
            key={f.fn.symbol.id}
            className={`fork level-${f.fn.level}${f.left ? "" : " done"}`}
            onClick={() => onDown(f.fn, f.site)}
            title={[f.fn.symbol.signature || symbolLabel(f.fn.symbol), f.when, ...f.why, f.left ? `${f.left} changed ${f.left === 1 ? "function" : "functions"} not opened yet this way` : "Everything this way was opened"].filter(Boolean).join("\n")}
          >
            <span className="fork-mark">{f.left ? (f.fn.change ? "●" : "→") : "✓"}</span> {symbolLabel(f.fn.symbol)}
            {f.why[0] && f.left > 0 && <span className="ctx-dim"> {f.why[0]}</span>}
          </button>
        ))}
        {!whole && forks.length > SHOWN && at && (
          <button className="fork" onClick={() => setAll(at.symbol.id)} title="Show all ways down">
            +{forks.length - SHOWN}
          </button>
        )}
      </span>
      <span className="ctx-dim fork-count" title="Changed functions you have opened or reviewed">
        {opened}/{total}
      </span>
      {next ? (
        <button className="fork-next" onClick={onNext} title={`${nextText(next)} (${keysOf("deeper")})`}>
          {nextText(next)}
        </button>
      ) : (
        <span className="fork-end">✓ You have been everywhere</span>
      )}
    </div>
  );
}
