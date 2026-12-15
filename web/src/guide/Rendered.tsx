import { memo } from "react";
import { inline, parse } from "./markdown";

interface Props {
  text: string;
  onOpen: (path: string, line: number) => void;
}

function Line({ text, onOpen }: Props) {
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
      case "code":
        return <code key={i}>{t.text}</code>;
      default:
        return t.text;
    }
  });
}

/** One line of the guide without links, for places that are links themselves. */
export function Short({ text }: { text: string }) {
  return inline(text).map((t, i) => (t.kind === "bold" ? <b key={i}>{t.text}</b> : t.kind === "text" ? t.text : <code key={i}>{t.text}</code>));
}

/** An answer of the guide. Text only: nothing in it can become markup. */
export const Rendered = memo(function Rendered({ text, onOpen }: Props) {
  return parse(text).map((b, i) => {
    if (b.kind === "list")
      return (
        <ul key={i}>
          {b.items.map((item, j) => (
            <li key={j}>
              <Line text={item} onOpen={onOpen} />
            </li>
          ))}
        </ul>
      );
    if (b.kind === "code") return <pre key={i}>{b.text}</pre>;
    return (
      <p key={i}>
        <Line text={b.text} onOpen={onOpen} />
      </p>
    );
  });
});
