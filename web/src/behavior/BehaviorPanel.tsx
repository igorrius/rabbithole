import { useMemo, useState } from "react";
import { baseName, symbolLabel } from "../nav/symbols";
import type { Behavior, BehaviorRoute, Effect } from "../types";
import { groupsOf, shortened, type Group } from "./behavior";

const ROUTES_SHOWN = 3;

interface Props {
  behavior: Behavior | null;
  /** Why there is nothing yet, or "". */
  waiting: string;
  onRoute: (r: BehaviorRoute) => void;
  /** To the place in the new code where something is done. */
  onEffect: (r: BehaviorRoute, e: Effect) => void;
}

/** What entry points do outside of the program that they did not do before, and the other way round. */
export function BehaviorPanel({ behavior, waiting, onRoute, onEffect }: Props) {
  const groups = useMemo(() => groupsOf(behavior?.routes ?? []), [behavior]);
  if (!behavior) return <div className="empty">{waiting}</div>;
  if (!behavior.compared) return <div className="empty">Entry points are compared by the calls they lead to. This change has no code whose calls are known.</div>;
  return (
    <div className="behavior">
      {behavior.partial && <div className="marker-missed">Some of the code does not compile on this computer, or some calls could not be followed, so something may be missing here.</div>}
      {groups.length === 0 && <div className="empty">No entry point reads, writes or calls anything else than before. What it does with the data may still be different.</div>}
      {groups.map((g) => (
        <GroupRow key={`${g.status} ${g.routes[0].entry.kind} ${g.routes[0].entry.label}`} g={g} onRoute={onRoute} onEffect={onEffect} />
      ))}
      {groups.length > 0 && <div className="behavior-note ctx-dim">Found by following the calls in both versions. Calls into libraries are named but not followed.</div>}
    </div>
  );
}

function GroupRow({ g, onRoute, onEffect }: { g: Group } & Pick<Props, "onRoute" | "onEffect">) {
  const [all, setAll] = useState(false);
  const routes = all ? g.routes : g.routes.slice(0, ROUTES_SHOWN);
  return (
    <div className="behavior-group">
      <div className="behavior-routes">
        {g.status !== "changed" && <span className={`behavior-status ${g.status}`}>{g.status}</span>}
        {routes.map((r) =>
          g.status === "gone" ? (
            <span key={r.entry.label} className="behavior-route gone">
              {r.entry.label}
            </span>
          ) : (
            <button key={r.entry.label} className="behavior-route" onClick={() => onRoute(r)} title={`${r.entry.tag}: ${r.entry.label}`}>
              {r.entry.label}
            </button>
          ),
        )}
        {g.routes.length > routes.length && (
          <button className="behavior-route" onClick={() => setAll(true)}>
            +{g.routes.length - routes.length} with the same difference
          </button>
        )}
      </div>
      <Effects list={g.gained} sign="+" onOpen={(e) => onEffect(g.routes[0], e)} />
      <Effects list={g.lost} sign="−" />
      {g.gained.length + g.lost.length === 0 && <div className="effect ctx-dim">nothing outside of the program that could be seen</div>}
    </div>
  );
}

function Effects({ list, sign, onOpen }: { list: Effect[]; sign: "+" | "−"; onOpen?: (e: Effect) => void }) {
  const [all, setAll] = useState(false);
  const { shown, more } = all ? { shown: list, more: 0 } : shortened(list);
  return (
    <>
      {shown.map((e) => (
        <div key={`${e.kind} ${e.text}`} className={`effect ${sign === "+" ? "gained" : "lost"}`}>
          <span className="effect-sign">{sign}</span> {e.text}{" "}
          <span className="ctx-dim">
            in{" "}
            {onOpen ? (
              <a onClick={() => onOpen(e)} title={`${e.at.loc.path}:${e.line}`}>
                {symbolLabel(e.at)} {`${baseName(e.at.loc.path)}:${e.line}`}
              </a>
            ) : (
              <span title={`In the base: ${e.at.loc.path}:${e.line}`}>{symbolLabel(e.at)}, before the change</span>
            )}
          </span>
        </div>
      ))}
      {more > 0 && (
        <button className="guide-toggle effect-more" onClick={() => setAll(true)}>
          and reads {more} more
        </button>
      )}
    </>
  );
}
