import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Composer } from "../guide/Composer";
import { keysOf } from "../keys";
import type { Fragment, FragmentInfo, Surface } from "./fragment";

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
  onLevel: (level: number) => void;
  /** A popup is open above: Esc belongs to it. */
  covered: boolean;
  onClose: () => void;
}

const READY = ["What does it do?", "Why is it needed here?", "What can go wrong here?"];

/** Actions for the picked piece of code, above its first line. */
export function PickBar({ picked, canAsk, onAsking, onAsk, onDefinition, onUsages, onLevel, covered, onClose }: Props) {
  const { surface, levels, level, asking } = picked;
  const f = levels[level];
  const box = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);

  useLayoutEffect(() => {
    const put = () => {
      const at = surface.rect(f);
      const b = box.current?.getBoundingClientRect();
      if (!at || !b) return setPlace(null);
      const above = at.top - b.height - 4;
      setPlace({ left: Math.max(4, Math.min(at.x, window.innerWidth - b.width - 8)), top: above >= 4 ? above : at.bottom + 4 });
    };
    put();
    window.addEventListener("scroll", put, true);
    window.addEventListener("resize", put);
    return () => {
      window.removeEventListener("scroll", put, true);
      window.removeEventListener("resize", put);
    };
  }, [surface, f, asking, canAsk]);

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
  return (
    <div className="pick-bar" ref={box} style={place ?? { left: 0, top: 0, visibility: "hidden" }} role="toolbar" aria-label="Actions for the picked code">
      <div className="pick-actions">
        {canAsk && !asking && (
          <button onClick={onAsking} title={`Ask the guide (${keysOf("ask")})`}>
            Ask
          </button>
        )}
        {named && (
          <>
            <button onClick={() => onDefinition(f, at())} title="Go to definition">
              Definition
            </button>
            <button onClick={() => onUsages(f, at())} title="Find usages">
              Usages
            </button>
          </>
        )}
        <button disabled={level + 1 >= levels.length} onClick={() => onLevel(level + 1)} title={`Take in more code (${keysOf("wider")})`} aria-label="Take in more code">
          ⤢
        </button>
        {level > 0 && (
          <button onClick={() => onLevel(level - 1)} title={`Take in less code (${keysOf("narrower")})`} aria-label="Take in less code">
            ⤡
          </button>
        )}
        <span className="ctx-dim">{f.kind}</span>
      </div>
      {asking && (
        <>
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
