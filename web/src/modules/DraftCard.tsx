import { useState } from "react";
import type { ModuleDraft } from "../types";

interface Props {
  d: ModuleDraft;
  busy: boolean;
  onOpen: (path: string, line: number, label: string) => void;
  onAccept: () => void;
  onDiscard: () => void;
}

const FEW = 12;

/** A module the guide has written: what it finds comes first, the code on request. */
export function DraftCard({ d, busy, onOpen, onAccept, onDiscard }: Props) {
  const [showCode, setShowCode] = useState(false);
  const [more, setMore] = useState(false);
  const { info, places, total, unseen } = d.found;
  return (
    <div className="module-detail">
      <h3>{info.name}</h3>
      <div className="ctx-dim">
        Draft written by {d.by}
        {d.module && `, a new version of ${d.was || d.module}`}. It is not used yet.
      </div>
      <p>{info.description}</p>
      <div className="panel-title">
        Finds in this review · {total}
      </div>
      {(more ? places : places.slice(0, FEW)).map((e, i) => (
        <button key={i} className="module-found" onClick={() => onOpen(e.site.path, e.site.line, e.label)}>
          <span>{e.label}</span>
          <span className="ctx-dim">{`${e.site.path}:${e.site.line}`}</span>
        </button>
      ))}
      {!more && places.length > FEW && (
        <button className="guide-link" onClick={() => setMore(true)}>
          Show {places.length - FEW} more
        </button>
      )}
      {unseen.length > 0 && <div className="ctx-dim">{`In ${unseen.length} more ${unseen.length === 1 ? "place" : "places"} it is not certain what runs.`}</div>}
      <div className="panel-title">Can do</div>
      <div>Only point at places in the code. No files, no network.</div>
      <div className="comment-actions module-actions">
        <button onClick={onAccept} disabled={busy}>
          Turn on
        </button>
        <button onClick={onDiscard} disabled={busy}>
          Discard
        </button>
        <button onClick={() => setShowCode(!showCode)}>{showCode ? "Hide code" : "Show code"}</button>
      </div>
      {showCode && <pre className="module-code">{d.code}</pre>}
    </div>
  );
}
