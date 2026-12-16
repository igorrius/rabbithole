import { useState } from "react";
import { PathText } from "../nav/PathText";
import type { Marker } from "../types";
import { countByKind, dismissedMarkers, kindName, placesCount, type Markers } from "./markers";

interface Props {
  all: Markers;
  /** Those to look at. */
  open: Marker[];
  /** Why there is nothing yet, or "". */
  waiting: string;
  /** What the rules could not look at, or "". */
  missed: string;
  onJump: (m: Marker) => void;
  onToggle: (kind: string) => void;
  onDismiss: (m: Marker) => void;
  onRestore: (m: Marker) => void;
  /** Opens the rules of the user; drafts wait for a decision there. */
  onRules: () => void;
  drafts: number;
}

/** Everything the rules have found in the change, by file, and which kinds to show. */
export function MarkersPanel({ all, open, waiting, missed, onJump, onToggle, onDismiss, onRestore, onRules, drafts }: Props) {
  const [showDismissed, setShowDismissed] = useState(false);
  if (waiting) return <div className="empty">{waiting}</div>;
  const counts = countByKind(all);
  const dismissed = dismissedMarkers(all);
  const list = (markers: Marker[], tool: string, onTool: (m: Marker) => void) => {
    const byFile = new Map<string, Marker[]>();
    for (const m of markers) byFile.set(m.path, [...(byFile.get(m.path) ?? []), m]);
    return [...byFile].map(([path, ms]) => (
      <div key={path} className="cp-file">
        <PathText path={path} className="cp-path" />
        {ms.map((m) => (
          <div key={m.id} className="cp-row marker-row" onClick={() => onJump(m)}>
            <span className="kind-badge">{kindName(all.kinds, m.kind)}</span>
            <span className="cp-line">{m.line}</span>
            <span className="cp-body">
              {m.text}
              {m.total > 0 && <span className="ctx-dim"> · {placesCount(m)}</span>}
            </span>
            <span className="cp-tools" onClick={(e) => e.stopPropagation()}>
              <button onClick={() => onTool(m)}>{tool}</button>
            </span>
          </div>
        ))}
      </div>
    ));
  };
  return (
    <div className="comments-panel">
      <div className="marker-kinds" role="group" aria-label="What to show">
        {all.kinds.map((k) => (
          <button key={k.id} className={`${k.on ? "on" : ""}${k.failed ? " failed" : ""}`} aria-pressed={k.on} onClick={() => onToggle(k.id)} title={`${k.failed ? `It did not finish here: ${k.failed}\n` : ""}${k.about}\n${k.on ? "Click to hide these, in all reviews" : "Click to show these"}`}>
            {k.name} {counts.get(k.id) ?? 0}
          </button>
        ))}
        <button className="marker-rules" onClick={onRules} title="Agreements of your team that are checked in every change">
          {drafts > 0 ? `${drafts === 1 ? "A rule is" : `${drafts} rules are`} waiting for your decision` : "Rules of your own…"}
        </button>
      </div>
      {missed && <div className="marker-missed">{missed}</div>}
      {open.length === 0 && <div className="empty">{all.markers.length === 0 ? (missed ? "Nothing was found in the rest." : "The rules have looked at this change and found nothing. That does not mean that it is right.") : "Nothing is left to look at here."}</div>}
      {list(open, "Dismiss", onDismiss)}
      {dismissed.length > 0 && (
        <>
          <button className="guide-toggle panel-title" onClick={() => setShowDismissed(!showDismissed)} aria-expanded={showDismissed}>
            {showDismissed ? "▾" : "▸"} Dismissed ({dismissed.length})
          </button>
          {showDismissed && <div className="outdated">{list(dismissed, "Bring back", onRestore)}</div>}
        </>
      )}
    </div>
  );
}
