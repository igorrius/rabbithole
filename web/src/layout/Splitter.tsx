import { useRef } from "react";

interface Props {
  /** "x" moves left and right, "y" up and down. */
  axis: "x" | "y";
  label: string;
  /** The resized panel comes after the splitter, so moving forward makes it smaller. */
  after?: boolean;
  className?: string;
  /** Current size in pixels of the resized panel. */
  measure: () => number;
  onResize: (px: number) => void;
  onReset: () => void;
}

const KEY_STEP = 16;

/** A border between panels that can be dragged or moved with the arrow keys. */
export function Splitter({ axis, label, after = false, className = "", measure, onResize, onReset }: Props) {
  const drag = useRef<{ from: number; size: number } | null>(null);
  const at = (e: React.PointerEvent) => (axis === "x" ? e.clientX : e.clientY);
  const sign = after ? -1 : 1;
  const stop = () => (drag.current = null);

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.altKey || e.ctrlKey || e.metaKey) return;
    const [less, more] = axis === "x" ? ["ArrowLeft", "ArrowRight"] : ["ArrowUp", "ArrowDown"];
    if (e.key === less) onResize(measure() - sign * KEY_STEP);
    else if (e.key === more) onResize(measure() + sign * KEY_STEP);
    else return;
    e.preventDefault();
  };

  return (
    <div
      className={`splitter splitter-${axis} ${className}`}
      role="separator"
      aria-label={label}
      aria-orientation={axis === "x" ? "vertical" : "horizontal"}
      title="Drag to resize, double-click to reset"
      tabIndex={0}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        drag.current = { from: at(e), size: measure() };
      }}
      onPointerMove={(e) => drag.current && onResize(drag.current.size + sign * (at(e) - drag.current.from))}
      onPointerUp={stop}
      onLostPointerCapture={stop}
      onDoubleClick={onReset}
      onKeyDown={onKeyDown}
    />
  );
}
