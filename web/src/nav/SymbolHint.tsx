import { useEffect, useMemo, useState } from "react";
import { pieces } from "../context/pieces";
import type { Block, CodeSymbol, Definition } from "../types";
import { docStart } from "./library";
import { peek } from "./peek";
import { symbolLabel, symbolPlace } from "./symbols";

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

interface Props extends Explained {
  at: HintAt;
  /** Ctrl/Cmd is held: show the code too. */
  held: boolean;
  loadBlock: (symbolId: string) => Promise<Block>;
}

const ROOM = 360; // enough below the name for the longest peek

const inLibrary = (s: CodeSymbol) => !!s.loc.external && !!s.loc.path;

const hasCode = (s: CodeSymbol) => (inLibrary(s) || !s.loc.external) && s.kind !== "local" && s.kind !== "field" && s.kind !== "package";

/** A short explanation of the name under the mouse; with Ctrl/Cmd, its comment and code as well. */
export function SymbolHint({ symbol, renamed, at, held, loadBlock }: Props) {
  // An alias says little, the type behind it is what one wants to see.
  const shown = symbol.alias && hasCode(symbol.alias) ? symbol.alias : symbol;
  // What a library says about itself is of use without a key.
  const id = (held && hasCode(shown)) || inLibrary(shown) ? shown.id : null;
  const [loaded, setLoaded] = useState<{ id: string; text: string; doc?: string } | null>(null);
  useEffect(() => {
    if (id === null) return;
    let current = true;
    loadBlock(id).then(
      ({ text, doc }) => current && setLoaded({ id, text, doc }),
      () => {}, // the hint is still useful without code
    );
    return () => {
      current = false;
    };
  }, [id, loadBlock]);
  const code = useMemo(() => {
    if (!held || !hasCode(shown) || !loaded || loaded.id !== id) return null;
    const { text, more } = peek(loaded.text);
    return { parts: pieces(text, 1, shown.loc.path), more };
  }, [loaded, id, held, shown]);
  const doc = !code && loaded?.id === id ? loaded?.doc : undefined;

  const roomBelow = window.innerHeight - at.bottom;
  const below = roomBelow >= ROOM || roomBelow >= at.top;
  return (
    <div
      className="symbol-hint"
      style={{
        left: Math.max(4, Math.min(at.x, window.innerWidth - 730)),
        maxHeight: (below ? roomBelow : at.top) - 12,
        ...(below ? { top: at.bottom + 4 } : { bottom: window.innerHeight - at.top + 4 }),
      }}
    >
      {(!code || shown !== symbol) && <div>{symbol.signature}</div>}
      {symbol.alias && (
        <div>
          <span className="hint-alias">alias of</span> {symbolLabel(symbol.alias)}
          {!code && <span className="ctx-dim"> {symbolPlace(symbol.alias)}</span>}
        </div>
      )}
      {renamed && (
        <div>
          <span className="hint-alias">{renamed.name} is</span> {renamed.pkg}
        </div>
      )}
      {doc && <div className="hint-doc">{docStart(doc)}</div>}
      {code && (
        <pre className="hint-code">
          {code.parts.map((p, i) => (p.className ? <span key={i} className={p.className}>{p.text}</span> : p.text))}
        </pre>
      )}
      <div className="ctx-dim">
        {code && code.more > 0 && `${code.more} more lines · `}
        {symbolPlace(code ? shown : symbol)}
      </div>
    </div>
  );
}
