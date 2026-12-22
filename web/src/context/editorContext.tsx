import { useCallback, useEffect, useRef, useState, type RefObject } from "react";
import { StateField, type EditorState, type Extension, type Range } from "@codemirror/state";
import { Decoration, EditorView, type DecorationSet } from "@codemirror/view";
import { metaIndexFor } from "../comments/anchor";
import { ReactWidget } from "../comments/editorComments";
import type { DiffDoc } from "../diff/diffDoc";
import { openLine, refresh, type CursorTarget } from "../diff/DiffView";
import { scrollMarks } from "../diff/scrollMarks";
import { holdScroll } from "../diff/steady";
import type { Frame } from "../nav/nav";
import { baseName, symbolFrame, symbolLabel } from "../nav/symbols";
import type { Explained, HintAt } from "../nav/SymbolHint";
import type { OnPick } from "../pick/fragment";
import { MarkerLine, type MarkerActions } from "../markers/MarkerLine";
import type { CodeSymbol, EntryMark, FileContext, Marker } from "../types";
import { IfaceMarkWidget, ifaceMarks } from "./ifaceMarks";
import { ImplMarkWidget, implMarks } from "./implMarks";
import { annotationsFor, foldsFor, type Annotation } from "./annotations";
import { CodeBlock } from "./CodeBlock";
import { routeMarks, RouteMarkWidget } from "./routeMarks";

const SHOWN_CALLERS = 3;

/** What a key can ask about the name under the mouse. */
export type NameCommand = "definition" | "usages" | "implementations" | "ask";

export interface ContextHandlers {
  loadBlock: (symbolId: string) => Promise<string>;
  /** Which blocks are open, by key: kept here so that they still are after coming back to the file. */
  blocks: { get: (id: string) => boolean; set: (id: string, open: boolean) => void };
  /** In all of these "from" is the new-side line of the diff to come back to. */
  dive: (frame: Frame, from: number) => void;
  showUsages: (symbol: CodeSymbol, from: number) => void;
  definition: (t: CursorTarget, from: number) => void;
  usages: (t: CursorTarget, from: number) => void;
  implementations: (t: CursorTarget, from: number) => void;
  /** Leads to what implements a symbol, at a line. */
  showImplementations: (symbol: CodeSymbol, at: { x: number; y: number }, from: number) => void;
  explain: (p: { path: string; line: number; col: number }, qualifier?: number) => Promise<Explained | null>;
  onPick: OnPick;
  /** held: Ctrl/Cmd is down. */
  onHint: (e: Explained | null, at?: HintAt, held?: boolean) => void;
  /** Shows an entry point in the routes, or its other end if it does not lead to the change. */
  openRoute: (e: EntryMark) => void;
  /** What can be done with a marker, and the name of its kind. */
  markers: MarkerActions;
  markerName: (kind: string) => string;
  /** Set while the mouse is over a block: navigation keys then mean the name under it. */
  underMouse: RefObject<((what: NameCommand) => boolean) | null>;
}

function Callers({ a, h, from }: { a: Annotation; h: () => ContextHandlers; from: number }) {
  return (
    <div className="ctx-callers">
      ↳ {a.symbol.kind === "func" || a.symbol.kind === "method" ? "called from" : "used in"}{" "}
      {a.items.slice(0, SHOWN_CALLERS).map((c, i) => (
        <span key={i}>
          {i > 0 && " · "}
          <a
            title={c.kind === "dynamic" ? "through an interface or function value" : undefined}
            onClick={() => h().dive({ ...symbolFrame(c.symbol), path: c.site.path, line: c.site.line, col: c.site.col }, from)}
          >
            {symbolLabel(c.symbol)}{" "}
            {c.site.path === a.symbol.loc.path ? (
              <span className="ctx-here" title={`In this file, ${c.site.path}`}>{`this file:${c.site.line}`}</span>
            ) : (
              <span className="ctx-dim">{`${baseName(c.site.path)}:${c.site.line}`}</span>
            )}
          </a>
        </span>
      ))}
      {a.total > SHOWN_CALLERS && (
        <>
          {" · "}
          <a onClick={() => h().showUsages(a.symbol, from)}>+{a.total - SHOWN_CALLERS}</a>
        </>
      )}
    </div>
  );
}

/** Points to code that may do the same already. */
function Alike({ a, h, from }: { a: Annotation; h: () => ContextHandlers; from: number }) {
  return (
    <div className="ctx-callers" title="Found by structure, literals and names. Compare them before you decide.">
      ≈ looks like{" "}
      {(a.similar ?? []).map(({ symbol, score }, i) => (
        <span key={symbol.id}>
          {i > 0 && " · "}
          <a onClick={() => h().dive(symbolFrame(symbol), from)}>
            {symbolLabel(symbol)} <span className="ctx-dim">{`${baseName(symbol.loc.path)}:${symbol.loc.line} · ${Math.round(score * 100)}%`}</span>
          </a>
        </span>
      ))}
    </div>
  );
}

interface BlockProps {
  /** Identifies the block among all blocks of the review. */
  id: string;
  symbol: CodeSymbol;
  h: () => ContextHandlers;
  from: number;
  onResize: () => void;
}

function Block({ id, symbol, h, from, onResize }: BlockProps) {
  const [open, setOpen] = useState(() => h().blocks.get(id));
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(onResize); // the widget's height changed: let the editor measure again

  useEffect(() => {
    if (!open || text !== null) return;
    setError(null);
    h()
      .loadBlock(symbol.id)
      .then(setText, (e) => setError(String((e as Error).message ?? e)));
  }, [h, open, text, symbol.id]);

  const toggle = () => {
    setOpen(!open);
    h().blocks.set(id, !open);
  };
  const lines = (symbol.loc.endLine ?? symbol.loc.line) - (symbol.loc.startLine ?? symbol.loc.line) + 1;
  return (
    <div className="ctx-block">
      <div className="ctx-head">
        <button className="ctx-toggle" onClick={toggle} aria-expanded={open} title={open ? "Collapse" : "Show here"}>
          ┊ {open ? "▾" : "▸"}
        </button>
        <a onClick={() => h().dive(symbolFrame(symbol), from)} title={`Open ${symbol.loc.path}:${symbol.loc.line}`}>
          {symbolLabel(symbol)}
        </a>
        <span className="ctx-dim" onClick={toggle}>
          ({lines} {lines === 1 ? "line" : "lines"})
        </span>
      </div>
      {open && error && <div className="comment-err">{error}</div>}
      {open && !error && (text === null ? <div className="ctx-dim">Loading…</div> : <CodeBlock text={text} path={symbol.loc.path} firstLine={symbol.loc.startLine ?? symbol.loc.line} h={h} from={from} />)}
    </div>
  );
}

interface Live {
  context: FileContext | null;
  markers: Marker[];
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
    const { context, commented, markers } = live();
    const h = () => live().h;
    const out: Range<Decoration>[] = [];
    const keep = new Set(commented);
    for (const s of context?.symbols ?? []) keep.add(s.symbol.loc.line);
    for (const m of markers) keep.add(m.line);
    const marks = routeMarks(context?.entries ?? [], doc);
    for (const m of marks) {
      keep.add(m.line);
      const at = state.doc.line(m.index + 1);
      out.push(Decoration.line({ class: "cm-route-line" }).range(at.from), Decoration.widget({ side: 0.5, widget: new RouteMarkWidget(m, (e) => h().openRoute(e)) }).range(at.to));
    }
    for (const m of ifaceMarks(context?.implements ?? [], doc)) {
      out.push(Decoration.widget({ side: 0.6, widget: new IfaceMarkWidget(m) }).range(state.doc.line(m.index + 1).to));
    }
    for (const { index, mark } of implMarks(context?.implemented ?? [], doc)) {
      out.push(Decoration.widget({ side: 0.6, widget: new ImplMarkWidget(mark, (at) => h().showImplementations(mark.symbol, at, mark.symbol.loc.line)) }).range(state.doc.line(index + 1).to));
    }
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
      const from = doc.lineMeta[a.index].newNo;
      const widget = (id: string, render: () => React.ReactNode, side: number) =>
        out.push(Decoration.widget({ block: true, side, widget: new ReactWidget(id, render, "cm-context-widget") }).range(pos));
      if (a.kind === "callers") widget(`callers:${a.symbol.id}:${a.total}`, () => <Callers a={a} h={h} from={from} />, 1);
      else if (a.kind === "similar") widget(`similar:${a.symbol.id}`, () => <Alike a={a} h={h} from={from} />, 1.5);
      else a.items.forEach((c, i) => widget(`block:${a.index}:${c.symbol.id}`, () => <Block id={`${a.symbol.id}>${c.symbol.id}`} symbol={c.symbol} h={h} from={from} onResize={measure} />, 1 + i / 100));
    }
    for (const m of markers) {
      const index = metaIndexFor(doc.lineMeta, "new", m.line);
      if (index < 0) continue;
      out.push(
        Decoration.widget({
          block: true,
          side: 1.7, // below the notes about the whole declaration
          widget: new ReactWidget(`marker:${m.id}:${!!h().markers.ask}`, () => <MarkerLine marker={m} name={h().markerName(m.kind)} actions={() => h().markers} onResize={measure} />, "cm-context-widget"),
        }).range(state.doc.line(index + 1).to),
      );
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
export function useEditorContext(context: FileContext | null, markers: Marker[], commented: Set<number>, h: ContextHandlers) {
  const viewRef = useRef<EditorView | null>(null);
  const live = useRef<Live>({ context, markers, commented, h });
  live.current = { context, markers, commented, h };

  const canAsk = !!h.markers.ask;
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    holdScroll(view, () => {
      view.dispatch({ effects: refresh.of(null) });
      return (pos) => pos;
    });
  }, [context, markers, commented, canAsk]);

  const extensions = useCallback(
    (getDoc: () => DiffDoc): Extension[] => [
      contextField(getDoc, () => live.current, () => viewRef.current?.requestMeasure()),
      scrollMarks(
        "cm-marker-marks",
        (state) => live.current.markers.map((m) => metaIndexFor(getDoc().lineMeta, "new", m.line)).filter((i) => i >= 0 && i < state.doc.lines).map((i) => ({ pos: state.doc.line(i + 1).from })),
        (u) => u.docChanged || u.transactions.some((t) => t.effects.some((e) => e.is(refresh))),
      ),
    ],
    [],
  );
  const onView = useCallback((v: EditorView | null) => {
    viewRef.current = v;
  }, []);
  return { extensions, onView };
}
