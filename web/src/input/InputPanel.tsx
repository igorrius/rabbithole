import { useState } from "react";
import { baseName, symbolLabel } from "../nav/symbols";
import type { BehaviorRoute, Input, InputStep, InputValue } from "../types";
import { endsOf, verdict, wayOf } from "./input";

type Entry = BehaviorRoute["entry"];

const ENDS_SHOWN = 2;
const CHECKS_SHOWN = 3;

interface Props {
  input: Input | null;
  /** Why there is nothing yet, or "". */
  waiting: string;
  onRoute: (e: Entry) => void;
  onStep: (e: Entry, s: InputStep) => void;
}

/** Where values from requests go, and what looks at them on the way. */
export function InputPanel({ input, waiting, onRoute, onStep }: Props) {
  if (!input) return <div className="empty">{waiting}</div>;
  if (!input.known) return <div className="empty">Values from requests are followed through the calls of the code. This change has no code whose calls are known, or its language is not followed yet.</div>;
  return (
    <div className="behavior">
      {input.partial && <div className="marker-missed">Some of the code does not compile on this computer, or some calls could not be followed, so some ways may be missing here.</div>}
      {input.routes.length === 0 && <div className="empty">No value from a request goes through the changed lines into SQL, as far as it can be followed.</div>}
      {input.routes.map((r) => (
        <div key={r.entries[0].symbol} className="behavior-group">
          <div className="behavior-routes">
            {r.entries.map((e) => (
              <button key={`${e.kind} ${e.label}`} className="behavior-route" onClick={() => onRoute(e)} title={`${e.tag}: ${e.label}`}>
                {e.label}
              </button>
            ))}
          </div>
          {r.values.map((v) => (
            <Value key={`${v.name} ${v.kind ?? ""}`} v={v} onStep={(s) => onStep(r.entries[0], s)} />
          ))}
        </div>
      ))}
      {input.routes.length > 0 && <div className="behavior-note ctx-dim">Only ways the change touches. A check is a comparison found in the code on the way; whether it is the right one is for you to say.</div>}
    </div>
  );
}

/** A place in the code; with an empty text only the line, for the next place in the same function. */
function Step({ s, text, onStep }: { s: InputStep; text?: string; onStep: (s: InputStep) => void }) {
  const place = `${baseName(s.symbol.loc.path)}:${s.line}`;
  return (
    <a onClick={() => onStep(s)} title={`${symbolLabel(s.symbol)}, ${s.symbol.loc.path}:${s.line}`}>
      {text ?? symbolLabel(s.symbol)}
      {text === "" ? place : <span className="ctx-dim"> {place}</span>}
    </a>
  );
}

function Value({ v, onStep }: { v: InputValue; onStep: (s: InputStep) => void }) {
  const [all, setAll] = useState(false);
  const ends = endsOf(v);
  const known = verdict(v);
  const shownEnds = all ? ends : ends.slice(0, ENDS_SHOWN);
  const checks = all ? v.checks : v.checks.slice(0, CHECKS_SHOWN);
  const more = ends.length - shownEnds.length + v.checks.length - checks.length;
  return (
    <div className="input-value">
      <span className="input-name">{v.name || "all that was sent"}</span>
      {known.text && <span className={`input-verdict ${known.tone}`}> {known.text}</span>}
      {shownEnds.map((e) => (
        <div key={`${e.sql} ${e.text ?? ""}`} className="effect">
          <span className="effect-sign">→</span> {e.text ? `in the text of: ${e.sql}` : e.sql} <span className="ctx-dim">through</span>{" "}
          {wayOf(e.steps).map((s, i, way) => (
            <span key={i}>
              {i > 0 && <span className="ctx-dim"> → </span>}
              <Step s={s} text={i > 0 && way[i - 1].symbol.id === s.symbol.id ? "" : undefined} onStep={onStep} />
            </span>
          ))}
        </div>
      ))}
      {checks.map((c, i) => (
        <div key={i} className="effect">
          <span className="effect-sign input-check">{c.weak ? "·" : "✓"}</span> <Step s={c} text={c.text} onStep={onStep} />
        </div>
      ))}
      {more > 0 && (
        <button className="guide-toggle effect-more" onClick={() => setAll(true)}>
          {more} more
        </button>
      )}
    </div>
  );
}
