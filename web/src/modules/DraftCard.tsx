import { useState } from "react";
import type { ModuleDraft } from "../types";
import { FoundList } from "./FoundList";

interface Props {
  d: ModuleDraft;
  busy: boolean;
  onOpen: (path: string, line: number, label: string) => void;
  onAccept: () => void;
  onDiscard: () => void;
}

/** A module the guide has written: what it finds comes first, the code on request. */
export function DraftCard({ d, busy, onOpen, onAccept, onDiscard }: Props) {
  const [showCode, setShowCode] = useState(false);
  const { info, places, total, leads, unseen } = d.found;
  return (
    <div className="module-detail">
      <h3>{info.name}</h3>
      <div className="ctx-dim">
        Draft written by {d.by}
        {d.module && `, a new version of ${d.was || d.module}`}. It is not used yet.
      </div>
      <p>{info.description}</p>
      <FoundList found={places} total={total} leads={leads} draft onOpen={onOpen} />
      {unseen.length > 0 && <div className="ctx-dim">{`In ${unseen.length} more ${unseen.length === 1 ? "place" : "places"} it is not certain what runs.`}</div>}
      <div className="panel-title">Can do</div>
      <div>Only point at places in the code. No files, no network.</div>
      <div className="comment-actions module-actions">
        <button className="primary" onClick={onAccept} disabled={busy} title="Keeps the module for all reviews and updates the routes">
          {busy ? "Updating the routes…" : "Turn on"}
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
