import { useState } from "react";
import { symbolLabel } from "../nav/symbols";
import type { FoundEntry } from "../types";
import { leadsText } from "./moduleList";

const FEW = 10;

interface Props {
  found: FoundEntry[];
  total: number;
  leads: number;
  /** The module is not on yet. */
  draft?: boolean;
  onOpen: (path: string, line: number, label: string) => void;
}

/** What a module finds: the label, the code that runs, and whether there is a route to the change. */
export function FoundList({ found, total, leads, draft, onOpen }: Props) {
  const [more, setMore] = useState(false);
  const sorted = [...found].sort((a, b) => Number(b.leads) - Number(a.leads));
  const shown = more ? sorted : sorted.slice(0, FEW);
  return (
    <>
      <div className="panel-title">Found in this code · {total}</div>
      {total > 0 && <div className="found-why">{leadsText(total, leads, draft)}</div>}
      {shown.map((e, i) => (
        <div key={i} className={`found${e.leads ? "" : " aside"}`}>
          <div>
            <b>{e.label}</b>
            {e.leads && !draft && <span className="found-route" title="This change is reached from it">in Routes</span>}
          </div>
          <div className="found-links">
            {e.handler && (
              <button className="guide-link" onClick={() => onOpen(e.handler!.loc.path, e.handler!.loc.line, symbolLabel(e.handler!))} title={e.handler.signature}>
                runs {symbolLabel(e.handler)}
              </button>
            )}
            <button className="guide-link found-site" onClick={() => onOpen(e.site.path, e.site.line, e.label)}>{`${e.site.path}:${e.site.line}`}</button>
          </div>
        </div>
      ))}
      {sorted.length > shown.length && (
        <button className="guide-link" onClick={() => setMore(true)}>
          Show {sorted.length - shown.length} more
        </button>
      )}
    </>
  );
}
