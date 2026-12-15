import { memo, useEffect, useMemo, useState } from "react";
import { symbolPlace } from "../nav/symbols";
import type { Definition } from "../types";
import { inline, parse } from "./markdown";
import { codeNames, type CodeLinks, type Found, type Near } from "./names";

interface Props {
  text: string;
  onOpen: (path: string, line: number) => void;
  links: CodeLinks;
  near: Near;
}

/** What the names in a text stand for, as far as it is known. */
function useFound(text: string, links: CodeLinks, { symbol, path, line }: Near): Found {
  const [found, setFound] = useState<Found>({});
  const names = useMemo(() => codeNames(text), [text]);
  const key = names.join("\n"); // a growing answer brings the same names again and again
  useEffect(() => {
    let late = false;
    void links.resolve(key ? key.split("\n") : [], { symbol, path, line }).then((f) => late || setFound(f));
    return () => {
      late = true;
    };
  }, [key, links, symbol, path, line]);
  return found;
}

const title = (s: Definition[]) => (s.length > 1 ? `${s.length} declarations with this name` : `${s[0].signature}\n${symbolPlace(s[0])}`);

function Line({ text, found, links, onOpen }: { text: string; found: Found; links: CodeLinks; onOpen: Props["onOpen"] }) {
  return inline(text).map((t, i) => {
    switch (t.kind) {
      case "link":
        return (
          <button key={i} type="button" className="guide-link" title="Open" onClick={() => onOpen(t.path, t.line)}>
            {t.text}
          </button>
        );
      case "bold":
        return <b key={i}>{t.text}</b>;
      case "code": {
        const to = Object.hasOwn(found, t.text) ? found[t.text] : null;
        if (!to) return <code key={i}>{t.text}</code>;
        return (
          <button key={i} type="button" className="guide-link guide-name" title={title(to)} onClick={(e) => links.open(t.text, to, { x: e.clientX, y: e.clientY })}>
            {t.text}
          </button>
        );
      }
      default:
        return t.text;
    }
  });
}

/** One line of the guide without links, for places that are links themselves. */
export function Short({ text }: { text: string }) {
  return inline(text).map((t, i) => (t.kind === "bold" ? <b key={i}>{t.text}</b> : t.kind === "text" ? t.text : <code key={i}>{t.text}</code>));
}

/** One line of the guide with links. */
export function Linked({ text, onOpen, links, near }: Props) {
  return <Line text={text} found={useFound(text, links, near)} links={links} onOpen={onOpen} />;
}

/** An answer of the guide. Text only: nothing in it can become markup. */
export const Rendered = memo(function Rendered({ text, onOpen, links, near }: Props) {
  const found = useFound(text, links, near);
  const line = (s: string) => <Line text={s} found={found} links={links} onOpen={onOpen} />;
  return parse(text).map((b, i) => {
    if (b.kind === "list")
      return (
        <ul key={i}>
          {b.items.map((item, j) => (
            <li key={j}>{line(item)}</li>
          ))}
        </ul>
      );
    if (b.kind === "code") return <pre key={i}>{b.text}</pre>;
    return <p key={i}>{line(b.text)}</p>;
  });
});
