import { useCallback, useEffect, useRef, useState } from "react";
import { StateField, type EditorState, type Extension, type Range } from "@codemirror/state";
import { Decoration, EditorView, type DecorationSet } from "@codemirror/view";
import { goLanguage } from "@codemirror/lang-go";
import { highlightCode } from "@lezer/highlight";
import { ReactWidget } from "../comments/editorComments";
import type { DiffDoc } from "../diff/diffDoc";
import { openLine, refresh } from "../diff/DiffView";
import { holdScroll } from "../diff/steady";
import { ideHighlight } from "../diff/highlight";
import type { Frame } from "../nav/nav";
import { baseName, symbolFrame, symbolLabel } from "../nav/symbols";
import type { CodeSymbol, FileContext } from "../types";
import { annotationsFor, foldsFor, type Annotation } from "./annotations";

const SHOWN_CALLERS = 3;

export interface ContextHandlers {
  loadBlock: (symbolId: string) => Promise<string>;
  dive: (frame: Frame) => void;
  showUsages: (symbol: CodeSymbol) => void;
}

/** Go source as highlighted spans, with the same colors as the editor. */
function Code({ text }: { text: string }) {
  const out: React.ReactNode[] = [];
  highlightCode(
    text,
    goLanguage.parser.parse(text),
    ideHighlight,
    (code, classes) => out.push(classes ? <span key={out.length} className={classes}>{code}</span> : code),
    () => out.push("\n"),
  );
  return <pre className="ctx-code">{out}</pre>;
}

function Callers({ a, h }: { a: Annotation; h: ContextHandlers }) {
  return (
    <div className="ctx-callers">
      ↳ {a.symbol.kind === "func" || a.symbol.kind === "method" ? "called from" : "used in"}{" "}
      {a.items.slice(0, SHOWN_CALLERS).map((c, i) => (
        <span key={i}>
          {i > 0 && " · "}
          <a
            title={c.kind === "dynamic" ? "through an interface or function value" : undefined}
            onClick={() => h.dive({ ...symbolFrame(c.symbol), path: c.site.path, line: c.site.line, col: c.site.col })}
          >
            {symbolLabel(c.symbol)} <span className="ctx-dim">{`${baseName(c.site.path)}:${c.site.line}`}</span>
          </a>
        </span>
      ))}
      {a.total > SHOWN_CALLERS && (
        <>
          {" · "}
          <a onClick={() => h.showUsages(a.symbol)}>+{a.total - SHOWN_CALLERS}</a>
        </>
      )}
    </div>
  );
}

function Block({ symbol, h, onResize }: { symbol: CodeSymbol; h: ContextHandlers; onResize: () => void }) {
  const [open, setOpen] = useState(false);
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(onResize); // the widget's height changed: let the editor measure again

  const toggle = () => {
    setOpen(!open);
    if (!open && text === null) {
      setError(null);
      h.loadBlock(symbol.id).then(setText, (e) => setError(String((e as Error).message ?? e)));
    }
  };
  const lines = (symbol.loc.endLine ?? symbol.loc.line) - (symbol.loc.startLine ?? symbol.loc.line) + 1;
  return (
    <div className="ctx-block">
      <div className="ctx-head">
        <button className="ctx-toggle" onClick={toggle} aria-expanded={open} title={open ? "Collapse" : "Show here"}>
          ┊ {open ? "▾" : "▸"}
        </button>
        <a onClick={() => h.dive(symbolFrame(symbol))} title={`Open ${symbol.loc.path}:${symbol.loc.line}`}>
          {symbolLabel(symbol)}
        </a>
        <span className="ctx-dim" onClick={toggle}>
          ({lines} {lines === 1 ? "line" : "lines"})
        </span>
      </div>
      {open && error && <div className="comment-err">{error}</div>}
      {open && !error && (text === null ? <div className="ctx-dim">Loading…</div> : <Code text={text} />)}
    </div>
  );
}

interface Live {
  context: FileContext | null;
  /** New-side lines with comments: never folded. */
  commented: Set<number>;
  h: ContextHandlers;
}

interface FieldState {
  opened: Set<number>;
  deco: DecorationSet;
}

function contextField(getDoc: () => DiffDoc, live: () => Live, measure: () => void): Extension {
  const build = (state: EditorState, opened: Set<number>): DecorationSet => {
    const doc = getDoc();
    const { context, commented, h } = live();
    const out: Range<Decoration>[] = [];
    const keep = new Set(commented);
    for (const s of context?.symbols ?? []) keep.add(s.symbol.loc.line);
    for (const f of foldsFor(doc, keep, opened)) {
      const n = f.to - f.from + 1;
      const first = doc.lineMeta[f.from].newNo;
      out.push(
        Decoration.replace({
          block: true,
          widget: new ReactWidget(
            `fold:${first}:${n}`,
            (view) => (
              <button className="ctx-fold" onClick={() => view.dispatch({ effects: openLine.of(first) })}>
                ┊ {n} unchanged lines
              </button>
            ),
            "cm-context-widget",
          ),
        }).range(state.doc.line(f.from + 1).from, state.doc.line(f.to + 1).to),
      );
    }
    for (const a of context ? annotationsFor(context, doc) : []) {
      const pos = state.doc.line(a.index + 1).to;
      const widget = (id: string, render: () => React.ReactNode, side: number) =>
        out.push(Decoration.widget({ block: true, side, widget: new ReactWidget(id, render, "cm-context-widget") }).range(pos));
      if (a.kind === "callers") widget(`callers:${a.symbol.id}:${a.total}`, () => <Callers a={a} h={live().h} />, 1);
      else a.items.forEach((c, i) => widget(`block:${a.index}:${c.symbol.id}`, () => <Block symbol={c.symbol} h={h} onResize={measure} />, 1 + i / 100));
    }
    return Decoration.set(out, true);
  };
  return StateField.define<FieldState>({
    create: (state) => ({ opened: new Set(), deco: build(state, new Set()) }),
    update(value, tr) {
      let { opened } = value;
      for (const e of tr.effects) if (e.is(openLine) && !opened.has(e.value)) opened = new Set([...opened, e.value]);
      if (opened !== value.opened || tr.docChanged || tr.effects.some((e) => e.is(refresh))) return { opened, deco: build(tr.state, opened) };
      return value;
    },
    provide: (f) => EditorView.decorations.from(f, (v) => v.deco),
  });
}

/** Grey folds, caller links and callee blocks for a DiffView; used like useEditorComments. */
export function useEditorContext(context: FileContext | null, commented: Set<number>, h: ContextHandlers) {
  const viewRef = useRef<EditorView | null>(null);
  const live = useRef<Live>({ context, commented, h });
  live.current = { context, commented, h };

  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    holdScroll(view, () => {
      view.dispatch({ effects: refresh.of(null) });
      return (pos) => pos;
    });
  }, [context, commented]);

  const extensions = useCallback(
    (getDoc: () => DiffDoc): Extension[] => [contextField(getDoc, () => live.current, () => viewRef.current?.requestMeasure())],
    [],
  );
  const onView = useCallback((v: EditorView | null) => {
    viewRef.current = v;
  }, []);
  return { extensions, onView };
}
