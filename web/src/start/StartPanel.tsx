import { useState } from "react";
import { baseName, symbolLabel } from "../nav/symbols";
import type { RatedFunction } from "../types";
import { isReviewed, nextToRead } from "./start";
import type { Start } from "./useStart";

const SHOWN = 8;

interface Props {
  start: Start;
  reviewed: Record<string, boolean>;
  /** How many entry points do something else than before. */
  differently: number;
  onBehavior: () => void;
  /** Why there is no list of functions, if not only because it is loading. */
  message: string | null;
  onRead: (f: RatedFunction) => void;
  onFile: (path: string) => void;
}

/** The way into a change: what to read first and why, and what may be missing in it. */
export function StartPanel({ start: { functions, companions }, reviewed, differently, onBehavior, message, onRead, onFile }: Props) {
  const [all, setAll] = useState(false);
  const next = functions ? nextToRead(functions, reviewed) : undefined;
  const done = functions?.filter((f) => isReviewed(f, reviewed)).length ?? 0;
  const shown = all ? functions : functions?.slice(0, SHOWN);
  return (
    <div className="start">
      <div className="start-head">
        <span className="panel-title">Start here</span>
        {functions && functions.length > 0 && (
          <span className="ctx-dim">
            {done} of {functions.length} read
          </span>
        )}
        {next && (
          <button className="start-next" onClick={() => onRead(next)} title="Opens the first function in the list that is not reviewed yet">
            {done ? "Go on" : "Begin"} with {symbolLabel(next)}
          </button>
        )}
      </div>
      {differently > 0 && (
        <button className="start-row start-behavior" onClick={onBehavior}>
          <span className="start-name">⇄ {differently === 1 ? "1 entry point does" : `${differently} entry points do`} something else than before</span>
          <span className="start-why">what they read, write and call now</span>
        </button>
      )}
      {!functions && <div className="empty">{message ?? "Looking for the best place to begin…"}</div>}
      {functions?.length === 0 && <div className="empty">This change has no functions to put in an order.</div>}
      {shown?.map((f) => (
        <button key={f.id} className={`start-row level-${f.level}${isReviewed(f, reviewed) ? " done" : ""}`} onClick={() => onRead(f)} title={`${f.signature}\n${f.loc.path}:${f.loc.line}`}>
          <span className="start-name">
            {isReviewed(f, reviewed) && "✓ "}
            {symbolLabel(f)} <span className="ctx-dim">{`${baseName(f.loc.path)}:${f.loc.line}`}</span>
          </span>
          <span className="start-why">{f.reasons.join(" · ") || "a small change"}</span>
        </button>
      ))}
      {functions && functions.length > SHOWN && (
        <button className="guide-toggle start-more" onClick={() => setAll(!all)}>
          {all ? "Show less" : `Show all ${functions.length}`}
        </button>
      )}
      {companions.length > 0 && (
        <>
          <div className="panel-title">Usually changed together, but not this time</div>
          {companions.map((c) => (
            <button key={c.path} className="start-row" onClick={() => onFile(c.path)} title={`${c.path}\nFound in the history of the base branch. It may well be right to leave it as it is.`}>
              <span className="start-name">{c.path}</span>
              <span className="start-why">
                changed in {c.together} of the {c.of} earlier changes of {baseName(c.with)}
              </span>
            </button>
          ))}
        </>
      )}
    </div>
  );
}
