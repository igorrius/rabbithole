import { useEffect, useState } from "react";
import { CommentBox } from "../comments/CommentBox";
import { draftOf } from "../comments/drafts";
import { baseName, symbolFrame, symbolLabel } from "../nav/symbols";
import type { Frame } from "../nav/nav";
import type { CommentKind, Marker } from "../types";
import { placesAre } from "./markers";

const SHOWN_PLACES = 3;

export interface MarkerActions {
  /** Missing while nobody can answer. */
  ask?: (m: Marker) => void;
  comment: (m: Marker, kind: CommentKind, body: string) => Promise<void>;
  dismiss: (m: Marker) => void;
  dive: (frame: Frame, from: number) => void;
}

interface Props {
  marker: Marker;
  name: string;
  actions: () => MarkerActions;
  onResize: () => void;
}

/** Something the rules have found, as a quiet line under its code. */
export function MarkerLine({ marker: m, name, actions, onResize }: Props) {
  const at = { key: `marker:${m.id}`, path: m.path, line: m.line, side: "new" as const };
  const [writing, setWriting] = useState(() => !!draftOf(at.key));
  const [all, setAll] = useState(false);
  useEffect(onResize);
  if (writing) return <CommentBox at={at} initialBody={m.text} onSave={(kind, body) => actions().comment(m, kind, body)} onCancel={() => setWriting(false)} />;

  const places = all ? m.places : m.places.slice(0, SHOWN_PLACES);
  const more = m.total - places.length;
  return (
    <div className="marker-line" onMouseDown={(e) => e.stopPropagation()}>
      <span className="marker-text">
        <span className="marker-name" title="Found by rules, not by a model. Look at the code before you decide.">
          ⚑ {name}
        </span>{" "}
        {m.text}
        {places.length > 0 && (
          <>
            {" "}
            <span className="ctx-dim">· {placesAre(m)}</span>{" "}
            {places.map((p, i) => (
              <span key={i}>
                {i > 0 && " · "}
                <a onClick={() => actions().dive({ ...symbolFrame(p.symbol), path: p.site.path, line: p.site.line, col: p.site.col }, m.line)}>
                  {symbolLabel(p.symbol)} <span className="ctx-dim">{`${baseName(p.site.path)}:${p.site.line}`}</span>
                </a>
              </span>
            ))}
            {more > 0 && (all ? ` and ${more} more` : <> · <a onClick={() => setAll(true)}>+{more}</a></>)}
          </>
        )}
      </span>
      <span className="marker-tools">
        {actions().ask && (
          <button onClick={() => actions().ask?.(m)} title="Let the guide check whether it is a real problem">
            Ask
          </button>
        )}
        <button onClick={() => setWriting(true)} title="Make it your comment">
          Comment
        </button>
        <button onClick={() => actions().dismiss(m)} title="Not a problem here: it stays away until this code changes">
          Dismiss
        </button>
      </span>
    </div>
  );
}
