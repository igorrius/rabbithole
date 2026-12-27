import { useEffect, useMemo, useRef, useState } from "react";
import { Hover } from "../nav/hover";
import type { Explained } from "../nav/SymbolHint";
import type { ContextHandlers, NameCommand } from "./editorContext";
import { betweenPoints, blockSurface, onText, selectionIn, type Point } from "../pick/blockSurface";
import { pieces } from "./pieces";

interface Props {
  text: string;
  path: string;
  /** Line of the file the text starts at. */
  firstLine: number;
  h: () => ContextHandlers;
  /** New-side line of the diff this block hangs under: the place to come back to. */
  from: number;
}

/** Source inside the diff, with the same colors and the same navigation as the editor. */
export function CodeBlock({ text, path, firstLine, h, from }: Props) {
  const parts = useMemo(() => pieces(text, firstLine, path), [text, firstLine, path]);
  const [link, setLink] = useState(-1);
  const pre = useRef<HTMLPreElement>(null);

  const elementOf = (i: number) => pre.current?.querySelector(`[data-i="${i}"]`);
  const go = (what: "definition" | "usages" | "implementations", i: number, beside = false) => {
    const { word } = parts[i];
    const r = elementOf(i)?.getBoundingClientRect();
    if (word) h()[what]({ path, line: word.line, col: word.col, x: r?.left ?? 0, y: r?.bottom ?? 0, beside }, from);
  };
  const surface = () => blockSurface(pre.current!, text, path, firstLine, from);
  const live = useRef({ go, parts, surface });
  live.current = { go, parts, surface };
  const pick = (hit: boolean, down: Point, up: Point) => {
    if (!pre.current) return;
    const at = selectionIn(pre.current, text, firstLine);
    if (at && (hit || !window.getSelection()?.isCollapsed)) h().onPick(surface(), ...at);
    const taken = !at && hit ? betweenPoints(pre.current, text, firstLine, down, up) : null;
    if (taken) h().onPick(surface(), ...taken);
  };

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
          if (r) h().onHint(found, { x: r.left, top: r.top, bottom: r.bottom }, held);
        },
        hide: () => {
          setLink(-1);
          h().onHint(null);
        },
      }),
  );

  const run = useRef((what: NameCommand) => {
    const word = hover.word === null ? undefined : live.current.parts[hover.word].word;
    if (hover.word === null || !word) return false;
    if (what === "ask") {
      const at = { line: word.line, col: word.col };
      h().onPick(live.current.surface(), at, at, true);
      return true;
    }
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
        if (e.button === 0 && !e.ctrlKey && !e.metaKey) {
          const hit = onText(e.currentTarget, e);
          const down = { x: e.clientX, y: e.clientY };
          window.addEventListener("mouseup", (u) => setTimeout(() => pick(hit, down, { x: u.clientX, y: u.clientY })), { once: true });
        }
        if (i === null || e.button !== 0 || !(e.ctrlKey || e.metaKey)) return;
        e.preventDefault();
        go("definition", i, e.shiftKey);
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
