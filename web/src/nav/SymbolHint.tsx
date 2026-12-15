import type { Definition } from "../types";
import { symbolLabel } from "./symbols";

/** What is known about a name in the code. */
export interface Explained {
  symbol: Definition;
  /** The import the name is qualified with, if the file gives the package another name. */
  renamed?: Definition;
}

export interface HintAt {
  x: number;
  top: number;
  bottom: number;
}

const place = (s: Definition | NonNullable<Definition["alias"]>) => (s.loc.external ? s.pkg || "built in" : `${s.loc.path}:${s.loc.line}`);

/** A short explanation of the name under the mouse. */
export function SymbolHint({ symbol, renamed, at }: Explained & { at: HintAt }) {
  const below = at.bottom < window.innerHeight - 140;
  return (
    <div
      className="symbol-hint"
      style={{ left: Math.max(4, Math.min(at.x, window.innerWidth - 600)), ...(below ? { top: at.bottom + 4 } : { bottom: window.innerHeight - at.top + 4 }) }}
    >
      <div>{symbol.signature}</div>
      {symbol.alias && (
        <div>
          <span className="hint-alias">alias of</span> {symbolLabel(symbol.alias)} <span className="ctx-dim">{place(symbol.alias)}</span>
        </div>
      )}
      {renamed && (
        <div>
          <span className="hint-alias">{renamed.name} is</span> {renamed.pkg}
        </div>
      )}
      <div className="ctx-dim">{place(symbol)}</div>
    </div>
  );
}
