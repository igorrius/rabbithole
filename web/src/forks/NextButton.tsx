import { useEffect, useRef, useState } from "react";
import { keysOf } from "../keys";
import { baseName, symbolLabel } from "../nav/symbols";
import type { Location } from "../types";
import { stepText, whyText, type Fn, type Fork, type Step } from "./forks";

interface Props {
  next: Step | null;
  /** The function at the cursor, if the routes know it, and the ways down from it. */
  at: Fn | null;
  forks: Fork[];
  /** Changed functions nobody has opened. */
  left: Fn[];
  total: number;
  onNext: () => void;
  onDown: (f: Fn, site: Location) => void;
  onOpen: (f: Fn) => void;
}

const MOST = 30;

/** One button that leads through the change; what is left is listed only on request. */
export function NextButton({ next, at, forks, left, total, onNext, onDown, onOpen }: Props) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const onDownOutside = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      e.preventDefault();
      setOpen(false);
    };
    window.addEventListener("mousedown", onDownOutside, true);
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("mousedown", onDownOutside, true);
      window.removeEventListener("keydown", onKey, true);
    };
  }, [open]);
  if (!next || left.length === 0)
    return (
      <span className="next-done" title="You have opened or reviewed every changed function">
        ✓ all {total} opened
      </span>
    );

  const here = forks.filter((f) => f.left > 0);
  const others = left.filter((f) => f !== at && !here.some((x) => x.fn === f));
  const go = (what: () => void) => {
    setOpen(false);
    what();
  };
  return (
    <span className="next" ref={box}>
      <button className="next-go" onClick={() => go(onNext)} title={`${stepText(next)}\n${keysOf("deeper")} does the same`}>
        Next<span className="next-name">: {symbolLabel(next.to.symbol).replace(/^.*\./, "")}</span>
      </button>
      <button className="next-left" aria-expanded={open} aria-haspopup="menu" onClick={() => setOpen(!open)} title={`${left.length} of ${total} changed functions you have not opened yet`}>
        {left.length}
        <span className="next-word"> left</span> ▾
      </button>
      {open && (
        <div className="next-menu" role="menu">
          {at && here.length > 0 && (
            <>
              <div className="panel-title">Called from {at.symbol.name}</div>
              {here.map((f) => (
                <button key={f.fn.symbol.id} role="menuitem" onClick={() => go(() => onDown(f.fn, f.site))}>
                  <b>{f.fn.symbol.name}</b> <span className="ctx-dim">line {f.site.line}</span>
                  <span className="next-why">{whyText(f)}</span>
                </button>
              ))}
            </>
          )}
          {others.length > 0 && (
            <>
              <div className="panel-title">{here.length > 0 ? "Elsewhere in the change" : "Changed, and not opened yet"}</div>
              {others.slice(0, MOST).map((f) => (
                <button key={f.symbol.id} role="menuitem" onClick={() => go(() => onOpen(f))}>
                  <b>{f.symbol.name}</b> <span className="ctx-dim">{`${baseName(f.symbol.loc.path)}:${f.symbol.loc.line}`}</span>
                  <span className="next-why">{f.reasons.join(" · ") || "a small change"}</span>
                </button>
              ))}
              {others.length > MOST && <div className="ctx-dim next-more">and {others.length - MOST} more, see Start here</div>}
            </>
          )}
        </div>
      )}
    </span>
  );
}
