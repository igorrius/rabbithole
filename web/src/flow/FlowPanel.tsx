import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { keysOf } from "../keys";
import { hintsIn } from "../guide/hints";
import type { Frame } from "../nav/nav";
import { framesTo, nodeStatus } from "../routes/routeState";
import type { Hint, RouteTree } from "../types";
import { bestLayout, fitScale, layout, placeLabels, routeKey, routesWith, shortWhen, type Flow, type FlowEdge, type Label } from "./flow";

interface Props {
  tree: RouteTree | null;
  /** The declaration at the cursor. */
  current: string | null;
  /** The beginning of the way the reviewer took, if it was a route. */
  entry: string | null;
  reviewed: Record<string, boolean>;
  hints: Hint[];
  onDive: (frames: Frame[]) => void;
  /** It has the whole editor area. */
  large?: boolean;
  /** Opens it large; absent if it is. */
  onLarge?: () => void;
}

/** A bend from one point to another that leaves and arrives along the direction of the picture. */
const curve = (x1: number, y1: number, x2: number, y2: number, down: boolean) => {
  if (down) {
    const bend = Math.max(14, (y2 - y1) / 2);
    return `C${x1},${y1 + bend} ${x2},${y2 - bend} ${x2},${y2}`;
  }
  const bend = Math.max(18, (x2 - x1) / 2);
  return `C${x1 + bend},${y1} ${x2 - bend},${y2} ${x2},${y2}`;
};

const start = (e: FlowEdge, down: boolean) => (down ? { x: e.from.x + e.from.w / 2, y: e.from.y + e.from.h } : { x: e.from.x + e.from.w, y: e.from.y + e.from.h / 2 });
const end = (e: FlowEdge, down: boolean) => (down ? { x: e.to.x + e.to.w / 2, y: e.to.y } : { x: e.to.x, y: e.to.y + e.to.h / 2 });

function line(e: FlowEdge, flow: Flow): string {
  let { x, y } = start(e, flow.down);
  const to = end(e, flow.down);
  if (e.back) {
    const far = flow.down ? flow.width - 6 : flow.height - 6;
    return flow.down ? `M${x},${y} C${far},${y + 30} ${far},${to.y - 30} ${to.x},${to.y}` : `M${x},${y} C${x + 30},${far} ${to.x - 30},${far} ${to.x},${to.y}`;
  }
  let d = `M${x},${y} `;
  for (const p of e.through) {
    d += `${curve(x, y, p.x1, p.y1, flow.down)} L${p.x2},${p.y2} `;
    [x, y] = [p.x2, p.y2];
  }
  return d + curve(x, y, to.x, to.y, flow.down);
}

/** The first stretch of an arrow: from its box to the next point it goes through. */
function stretch(e: FlowEdge, down: boolean) {
  const next = e.through[0] ? { x: e.through[0].x1, y: e.through[0].y1 } : end(e, down);
  return { from: start(e, down), to: next };
}

/** The conditions, each where it covers no other; shortened where there is no room. */
function labels(flow: Flow): (Label | null)[] {
  return placeLabels(flow.edges.map((e) => (e.when && !e.back ? { text: shortWhen(e.when), ...stretch(e, flow.down) } : null)), flow);
}

/** The current route at a glance, with conditions on the arrows. Read-only; a click leads to the code. */
export function FlowPanel({ tree, current, entry, reviewed, hints, onDive, large = false, onLarge }: Props) {
  const [chosen, setChosen] = useState("");
  const box = useRef<HTMLDivElement>(null);
  const all = useMemo(() => (tree ? [...tree.routes, ...tree.tests] : []), [tree]);
  const here = useMemo(() => {
    const l = routesWith(all, current);
    return l.length > 0 ? l : all;
  }, [all, current]);
  // The one that was chosen, then the one the reviewer came by, then the first that fits.
  const route = here.find((r) => routeKey(r) === chosen) ?? here.find((r) => r.entry.label === entry) ?? here[0];
  const [room, setRoom] = useState({ width: 1000, height: 700 });
  const flow = useMemo(() => route && (large ? bestLayout(route, room) : layout(route)), [route, large, room]);
  const [zoom, setZoom] = useState<number | null>(null); // null: as it fits
  const scale = large && flow ? (zoom ?? fitScale(flow, room)) : 1;
  const shown = !!flow;
  const whens = useMemo(() => (flow ? labels(flow) : []), [flow]);
  useLayoutEffect(() => {
    const b = box.current;
    if (!b || !shown || !large) return;
    // Without the scroll bars, or showing them would change the size that decides about them.
    const measure = () => setRoom((r) => (r.width === b.offsetWidth - 4 && r.height === b.offsetHeight - 4 ? r : { width: b.offsetWidth - 4, height: b.offsetHeight - 4 }));
    measure();
    const o = new ResizeObserver(measure);
    o.observe(b);
    return () => o.disconnect();
  }, [shown, large]);
  const zoomBy = (f: number) => setZoom(Math.min(2, Math.max(0.3, scale * f)));
  // React listens to the wheel passively, so the page would zoom too.
  const wheel = useRef(zoomBy);
  wheel.current = zoomBy;
  useEffect(() => {
    const b = box.current;
    if (!b || !large) return;
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      wheel.current(e.deltaY < 0 ? 1.12 : 1 / 1.12);
    };
    b.addEventListener("wheel", onWheel, { passive: false });
    return () => b.removeEventListener("wheel", onWheel);
  }, [large, shown]);
  /** Drags the picture; a short move is still a click. */
  const drag = useRef<{ x: number; y: number; left: number; top: number; moved: boolean } | null>(null);

  useEffect(() => {
    const at = flow?.nodes.find((n) => n.id === current);
    const b = box.current;
    if (!at || !b) return;
    const [x, y, w, h] = [at.x * scale, at.y * scale, at.w * scale, at.h * scale];
    if (x < b.scrollLeft || x + w > b.scrollLeft + b.clientWidth) b.scrollLeft = x - b.clientWidth / 3;
    if (y < b.scrollTop || y + h > b.scrollTop + b.clientHeight) b.scrollTop = y - b.clientHeight / 3;
  }, [flow, current, scale]);

  if (!route || !flow) return <div className="empty">{tree ? "No routes lead to this change." : "The flow appears when the code is indexed."}</div>;
  return (
    <div className={`flow${large ? " large" : ""}`}>
      <div className="flow-head">
        {here.length > 1 ? (
          <select value={routeKey(route)} onChange={(e) => setChosen(e.target.value)} aria-label="Route">
            {here.map((r) => (
              <option key={routeKey(r)} value={routeKey(r)}>
                {r.entry.label} ({r.entry.tag})
              </option>
            ))}
          </select>
        ) : (
          <b>{route.entry.label}</b>
        )}
        {current && !flow.nodes.some((n) => n.id === current) && <span className="ctx-dim">The code at the cursor is not on a way to the change</span>}
        {flow.hidden > 0 && <span className="ctx-dim">{flow.hidden} more declarations are not shown</span>}
        <span className="flow-tools">
          {large && (
            <>
              <button onClick={() => zoomBy(1 / 1.25)} title="Smaller (Ctrl+wheel)" aria-label="Smaller">
                −
              </button>
              <button onClick={() => setZoom(null)} title="As it fits">
                {Math.round(scale * 100)}%
              </button>
              <button onClick={() => zoomBy(1.25)} title="Larger (Ctrl+wheel)" aria-label="Larger">
                +
              </button>
            </>
          )}
          {onLarge && (
            <button onClick={onLarge} title={`Next to the files, with the whole editor area (${keysOf("flow")})`}>
              ⤢ Open large
            </button>
          )}
        </span>
      </div>
      <div
        className="flow-box"
        ref={box}
        // The browser would begin to select text, also outside of the flow.
        onMouseDown={(e) => e.target !== box.current && e.preventDefault()}
        onPointerDown={(e) => {
          const b = box.current;
          if (e.button === 0 && b && e.target !== b) drag.current = { x: e.clientX, y: e.clientY, left: b.scrollLeft, top: b.scrollTop, moved: false };
        }}
        onPointerMove={(e) => {
          const [d, b] = [drag.current, box.current];
          if (!d || !b) return;
          if (e.buttons === 0) return (drag.current = null), undefined;
          if (!d.moved) {
            if (Math.abs(e.clientX - d.x) + Math.abs(e.clientY - d.y) <= 4) return;
            d.moved = true;
            b.setPointerCapture(e.pointerId); // until the button is released, wherever the pointer goes
          }
          b.scrollLeft = d.left - (e.clientX - d.x);
          b.scrollTop = d.top - (e.clientY - d.y);
        }}
        onPointerUp={() => setTimeout(() => (drag.current = null))} // after the click, if there is one
        onPointerCancel={() => (drag.current = null)}
        onClickCapture={(e) => drag.current?.moved && e.stopPropagation()}
      >
        <svg width={flow.width * scale} height={flow.height * scale} viewBox={`0 0 ${flow.width} ${flow.height}`} role="img" aria-label={`Calls of ${route.entry.label}`}>
          <defs>
            <marker id="flow-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
              <path d="M0,0 L8,4 L0,8 z" className="flow-tip" />
            </marker>
          </defs>
          {flow.edges.map((e, i) => (
            <g key={i} className={`flow-edge${e.via && e.via !== "call" ? " loose" : ""}`} onClick={() => onDive([...framesTo(route, e.from.path).slice(0, -1), { path: e.site.path, line: e.site.line, col: e.site.col, label: e.from.label }])}>
              <title>{`${e.when || "always"}${e.via === "dynamic" ? "\nthrough an interface or function value" : ""}\n${e.site.path}:${e.site.line}`}</title>
              <path d={line(e, flow)} className="flow-hit" />
              <path d={line(e, flow)} className="flow-line" markerEnd="url(#flow-arrow)" />
              {whens[i] && (
                <text x={whens[i].x} y={whens[i].y} textAnchor="middle">
                  {whens[i].text}
                </text>
              )}
            </g>
          ))}
          {flow.nodes.map((n) => {
            const status = nodeStatus(n.node, reviewed);
            const hinted = hintsIn({ ...n.node, repeat: false }, hints).length > 0;
            return (
              <g key={n.id} className={`flow-node ${status}${n.id === current ? " current" : ""}`} transform={`translate(${n.x},${n.y})`} onClick={() => onDive(framesTo(route, n.path))}>
                <title>{`${n.node.symbol.signature}\n${n.node.symbol.loc.path}:${n.node.symbol.loc.line}`}</title>
                <rect width={n.w} height={n.h} rx={4} />
                <text x={10} y={16}>
                  {n.label}
                </text>
                {n.sub && (
                  <text x={10} y={32} className="flow-sub">
                    {n.sub}
                  </text>
                )}
                <text x={n.w - 8} y={16} textAnchor="end" className={hinted ? "flow-hint" : "flow-mark"}>
                  {hinted ? "⚠" : status === "reviewed" ? "✓" : status === "changed" ? "●" : ""}
                </text>
              </g>
            );
          })}
        </svg>
      </div>
    </div>
  );
}
