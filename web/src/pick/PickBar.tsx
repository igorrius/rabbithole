import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Composer } from "../guide/Composer";
import { keysOf } from "../keys";
import type { Fragment, FragmentInfo, Surface } from "./fragment";
import { placeBar, scrollFor } from "./placeBar";

export interface Picked extends FragmentInfo {
  surface: Surface;
  /** Index of the chosen level. */
  level: number;
  asking: boolean;
}

interface Props {
  picked: Picked;
  /** Whether the guide can answer. */
  canAsk: boolean;
  onAsking: () => void;
  onAsk: (text: string) => void;
  onDefinition: (f: Fragment, at: { x: number; y: number }) => void;
  onUsages: (f: Fragment, at: { x: number; y: number }) => void;
  /** Set if something implements what the name stands for. */
  onImplementations?: (f: Fragment, at: { x: number; y: number }) => void;
  onLevel: (level: number) => void;
  /** A popup is open above: Esc belongs to it. */
  covered: boolean;
  onClose: () => void;
}

const READY = ["What does it do?", "Why is it needed here?", "What can go wrong here?"];

/** Actions for the picked piece of code, beside its first line; the question stands clear of the whole piece. */
export function PickBar({ picked, canAsk, onAsking, onAsk, onDefinition, onUsages, onImplementations, onLevel, covered, onClose }: Props) {
  const { surface, levels, level, asking } = picked;
  const f = levels[level];
  const implemented = !!onImplementations;
  const box = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);

  useLayoutEffect(() => {
    const measure = () => {
      const at = surface.rect(f);
      const b = box.current?.getBoundingClientRect();
      return at && b ? ([at, { w: b.width, h: b.height }, { w: window.innerWidth, h: window.innerHeight }] as const) : null;
    };
    const put = () => {
      const m = measure();
      setPlace(m && placeBar(...m, asking));
    };
    const m = asking ? measure() : null;
    const dy = m ? scrollFor(...m) : 0;
    if (dy) surface.scrollBy(dy);
    put();
    window.addEventListener("scroll", put, true);
    window.addEventListener("resize", put);
    return () => {
      window.removeEventListener("scroll", put, true);
      window.removeEventListener("resize", put);
    };
  }, [surface, f, asking, canAsk, implemented]);

  const live = useRef({ covered, onClose });
  live.current = { covered, onClose };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || live.current.covered) return;
      e.preventDefault();
      e.stopPropagation();
      live.current.onClose();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);

  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (asking) field.current?.focus({ preventScroll: true });
  }, [asking]);

  const at = () => ({ x: place?.left ?? 0, y: place?.top ?? 0 });
  const named = f.name.line > 0;
  if (!asking && !canAsk && !named) return null; // only highlighted: there is nothing to do with it
  return (
    <div className={`pick-bar${asking ? " asking" : ""}`} ref={box} style={place ?? { left: 0, top: 0, visibility: "hidden" }} role="toolbar" aria-label="Actions for the picked code">
      {!asking && (
        <div className="pick-actions">
          {canAsk && (
            <button onClick={onAsking} title={`Ask the guide about this code (${keysOf("ask")})`}>
              Ask
            </button>
          )}
          {named && (
            <>
              {!f.declared && (
                <button onClick={() => onDefinition(f, at())} title="Go to definition">
                  Definition
                </button>
              )}
              <button onClick={() => onUsages(f, at())} title="Find usages">
                Usages
              </button>
              {onImplementations && (
                <button onClick={() => onImplementations(f, at())} title={`Go to what implements it (${keysOf("implementations")})`}>
                  Implementations
                </button>
              )}
            </>
          )}
        </div>
      )}
      {asking && (
        <>
          <div className="pick-about">
            <span>
              About the highlighted <b>{f.kind}</b>
            </span>
            {level > 0 && (
              <button onClick={() => onLevel(level - 1)} title={`Highlight less code (${keysOf("narrower")})`}>
                Less code
              </button>
            )}
            {level + 1 < levels.length && (
              <button onClick={() => onLevel(level + 1)} title={`Highlight the code around it too (${keysOf("wider")})`}>
                More code
              </button>
            )}
          </div>
          <div className="pick-ready">
            {READY.map((q) => (
              <button key={q} onClick={() => onAsk(q)}>
                {q}
              </button>
            ))}
          </div>
          <Composer ref={field} rows={2} placeholder="Ask about the highlighted code" onSend={onAsk} />
        </>
      )}
    </div>
  );
}
