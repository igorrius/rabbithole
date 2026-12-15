import { useEffect, useMemo, useRef, useState } from "react";
import { goLanguage } from "@codemirror/lang-go";
import { highlightCode } from "@lezer/highlight";
import { ideHighlight } from "../diff/highlight";
import { identifiers, qualifierOf } from "../diff/identifier";
import { byteCol } from "../nav/columns";
import { Hover } from "../nav/hover";
import type { Explained } from "../nav/SymbolHint";
import type { ContextHandlers } from "./editorContext";

interface Props {
  text: string;
  path: string;
  /** Line of the file the text starts at. */
  firstLine: number;
  h: () => ContextHandlers;
  /** New-side line of the diff this block hangs under: the place to come back to. */
  from: number;
}

interface Piece {
  text: string;
  className?: string;
  /** Set on identifiers. */
  word?: { line: number; col: number; qualifier?: number };
}

/** Splits Go source into colored pieces where every identifier knows its place in the file. */
function pieces(text: string, firstLine: number): Piece[] {
  const lines = text.split("\n");
  const out: Piece[] = [];
  let row = 0;
  let at = 0;
  highlightCode(
    text,
    goLanguage.parser.parse(text),
    ideHighlight,
    (code, classes) => {
      const className = classes || undefined;
      let done = 0;
      for (const { from, to } of identifiers(code)) {
        if (from > done) out.push({ text: code.slice(done, from), className });
        const q = qualifierOf(lines[row], at + from);
        out.push({
          text: code.slice(from, to),
          className,
          word: { line: firstLine + row, col: byteCol(lines[row], at + from), ...(q ? { qualifier: byteCol(lines[row], q.from) } : {}) },
        });
        done = to;
      }
      if (done < code.length) out.push({ text: code.slice(done), className });
      at += code.length;
    },
    () => {
      out.push({ text: "\n" });
      row++;
      at = 0;
    },
  );
  return out;
}

/** Go source inside the diff, with the same colors and the same navigation as the editor. */
export function CodeBlock({ text, path, firstLine, h, from }: Props) {
  const parts = useMemo(() => pieces(text, firstLine), [text, firstLine]);
  const [link, setLink] = useState(-1);
  const pre = useRef<HTMLPreElement>(null);

  const elementOf = (i: number) => pre.current?.querySelector(`[data-i="${i}"]`);
  const go = (what: "definition" | "usages", i: number) => {
    const { word } = parts[i];
    const r = elementOf(i)?.getBoundingClientRect();
    if (word) h()[what]({ path, line: word.line, col: word.col, x: r?.left ?? 0, y: r?.bottom ?? 0 }, from);
  };
  const live = useRef({ go, parts });
  live.current = { go, parts };

  const [hover] = useState(
    () =>
      new Hover<number, Explained>({
        same: (a, b) => a === b,
        find: (i) => {
          const { word } = live.current.parts[i];
          return word ? h().explain({ path, line: word.line, col: word.col }, word.qualifier) : Promise.resolve(null);
        },
        show: (i, found, held) => {
          setLink(held ? i : -1);
          const r = elementOf(i)?.getBoundingClientRect();
          if (r) h().onHint(found, { x: r.left, top: r.top, bottom: r.bottom });
        },
        hide: () => {
          setLink(-1);
          h().onHint(null);
        },
      }),
  );

  const run = useRef((what: "definition" | "usages") => {
    if (hover.word === null || !live.current.parts[hover.word].word) return false;
    live.current.go(what, hover.word);
    return true;
  });
  const left = () => {
    hover.over(null, false);
    const { underMouse } = h();
    if (underMouse.current === run.current) underMouse.current = null;
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Control" || e.key === "Meta") hover.hold(e.type === "keydown");
    };
    const leave = () => hover.over(null, false);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("keyup", onKey, true);
    window.addEventListener("blur", leave);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("keyup", onKey, true);
      window.removeEventListener("blur", leave);
      hover.stop();
      const { underMouse } = h();
      if (underMouse.current === run.current) underMouse.current = null;
    };
  }, [hover, h]);

  const wordAt = (e: React.MouseEvent) => {
    const i = (e.target as Element).closest<HTMLElement>("[data-i]")?.dataset.i;
    return i === undefined ? null : Number(i);
  };
  return (
    <pre
      className="ctx-code"
      ref={pre}
      onMouseMove={(e) => hover.over(wordAt(e), e.ctrlKey || e.metaKey)}
      onMouseEnter={() => (h().underMouse.current = run.current)}
      onMouseLeave={left}
      onScroll={() => hover.over(null, false)}
      onMouseDown={(e) => {
        const i = wordAt(e);
        hover.over(null, false);
        if (i === null || e.button !== 0 || !(e.ctrlKey || e.metaKey)) return;
        e.preventDefault();
        go("definition", i);
      }}
    >
      {parts.map((p, i) =>
        p.word || p.className ? (
          <span key={i} data-i={p.word ? i : undefined} className={`${p.className ?? ""}${i === link ? " cm-link" : ""}` || undefined}>
            {p.text}
          </span>
        ) : (
          p.text
        ),
      )}
    </pre>
  );
}
