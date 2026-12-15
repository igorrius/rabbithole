import { useEffect, useMemo, useRef, useState } from "react";
import { hintsIn } from "../guide/hints";
import type { Frame } from "../nav/nav";
import { framesTo, nodeStatus } from "../routes/routeState";
import type { Hint, RouteTree } from "../types";
import { layout, NODE_HEIGHT, routeKey, routesWith, shortWhen, type FlowEdge } from "./flow";

interface Props {
  tree: RouteTree | null;
  /** The declaration at the cursor. */
  current: string | null;
  /** The beginning of the way the reviewer took, if it was a route. */
  entry: string | null;
  reviewed: Record<string, boolean>;
  hints: Hint[];
  onDive: (frames: Frame[]) => void;
}

const H = NODE_HEIGHT;

const curve = (x1: number, y1: number, x2: number, y2: number) => {
  const bend = Math.max(18, (x2 - x1) / 2);
  return `C${x1 + bend},${y1} ${x2 - bend},${y2} ${x2},${y2}`;
};

function line(e: FlowEdge, bottom: number): string {
  let [x, y] = [e.from.x + e.from.w, e.from.y + H / 2];
  const [tx, ty] = [e.to.x, e.to.y + H / 2];
  if (e.back) return `M${x},${y} C${x + 30},${bottom} ${tx - 30},${bottom} ${tx},${ty}`;
  let d = `M${x},${y} `;
  for (const p of e.through) {
    d += `${curve(x, y, p.x1, p.y)} L${p.x2},${p.y} `;
    [x, y] = [p.x2, p.y];
  }
  return d + curve(x, y, tx, ty);
}

/** The middle of the first stretch: there the conditions are written. */
function labelAt(e: FlowEdge): { x: number; y: number } {
  const next = e.through[0] ? { x: e.through[0].x1, y: e.through[0].y } : { x: e.to.x, y: e.to.y + H / 2 };
  return { x: (e.from.x + e.from.w + next.x) / 2, y: (e.from.y + H / 2 + next.y) / 2 - 4 };
}

/** The current route at a glance, with conditions on the arrows. Read-only; a click leads to the code. */
export function FlowPanel({ tree, current, entry, reviewed, hints, onDive }: Props) {
  const [chosen, setChosen] = useState("");
  const box = useRef<HTMLDivElement>(null);
  const all = useMemo(() => (tree ? [...tree.routes, ...tree.tests] : []), [tree]);
  const here = useMemo(() => {
    const l = routesWith(all, current);
    return l.length > 0 ? l : all;
  }, [all, current]);
  // The one that was chosen, then the one the reviewer came by, then the first that fits.
  const route = here.find((r) => routeKey(r) === chosen) ?? here.find((r) => r.entry.label === entry) ?? here[0];
  const flow = useMemo(() => route && layout(route), [route]);

  useEffect(() => {
    const at = flow?.nodes.find((n) => n.id === current);
    const b = box.current;
    if (!at || !b) return;
    if (at.x < b.scrollLeft || at.x + at.w > b.scrollLeft + b.clientWidth) b.scrollLeft = at.x - b.clientWidth / 3;
    if (at.y < b.scrollTop || at.y + H > b.scrollTop + b.clientHeight) b.scrollTop = at.y - b.clientHeight / 3;
  }, [flow, current]);

  if (!route || !flow) return <div className="empty">{tree ? "No routes lead to this change." : "The flow appears when the code is indexed."}</div>;
  const bottom = flow.height - 6;
  return (
    <div className="flow">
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
        {flow.hidden > 0 && <span className="ctx-dim">{flow.hidden} more declarations are not shown</span>}
      </div>
      <div className="flow-box" ref={box}>
        <svg width={flow.width} height={flow.height} role="img" aria-label={`Calls of ${route.entry.label}`}>
          <defs>
            <marker id="flow-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
              <path d="M0,0 L8,4 L0,8 z" className="flow-tip" />
            </marker>
          </defs>
          {flow.edges.map((e, i) => (
            <g key={i} className={`flow-edge${e.via && e.via !== "call" ? " loose" : ""}`} onClick={() => onDive([...framesTo(route, e.from.path).slice(0, -1), { path: e.site.path, line: e.site.line, col: e.site.col, label: e.from.label }])}>
              <title>{`${e.when || "always"}${e.via === "dynamic" ? "\nthrough an interface or function value" : ""}\n${e.site.path}:${e.site.line}`}</title>
              <path d={line(e, bottom)} className="flow-hit" />
              <path d={line(e, bottom)} className="flow-line" markerEnd="url(#flow-arrow)" />
              {e.when && !e.back && (
                <text {...labelAt(e)} textAnchor="middle">
                  {shortWhen(e.when)}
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
                <rect width={n.w} height={H} rx={4} />
                <text x={10} y={16}>
                  {n.label}
                </text>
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
