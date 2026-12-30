import { useEffect, useLayoutEffect, useRef, type RefObject } from "react";
import { EditorState, RangeSetBuilder, StateEffect, type Extension } from "@codemirror/state";
import {
  Decoration, EditorView, GutterMarker, ViewPlugin, drawSelection, gutter, highlightActiveLine, keymap,
  type DecorationSet, type ViewUpdate,
} from "@codemirror/view";
import { syntaxHighlighting } from "@codemirror/language";
import { hasLinks } from "../languages";
import { editorLanguage } from "./colors";
import type { NameSpan } from "../types";
import { sameNames } from "./sameNames";
import { commentHover } from "./commentHover";
import { ideHighlight } from "./highlight";
import { standardKeymap } from "@codemirror/commands";
import { byteCol, utf16Col } from "../nav/columns";
import type { CommandId } from "../keys";
import type { DiffDoc, LineMeta } from "./diffDoc";
import { docEdits, sameLine } from "./expand";
import { qualifierOf } from "./identifier";
import { linkHover } from "./linkHover";
import type { Explained, HintAt } from "../nav/SymbolHint";
import { editorPick, pickHere } from "../pick/editorPick";
import type { OnPick } from "../pick/fragment";
import { Hold, holdOnlySame, type Place } from "./onlySame";
import { holdScroll, releaseScroll } from "./steady";

class NumMarker extends GutterMarker {
  constructor(readonly n: number) {
    super();
  }
  eq(o: NumMarker) {
    return o.n === this.n;
  }
  toDOM() {
    return document.createTextNode(this.n ? String(this.n) : "");
  }
}

function numberGutter(getDoc: () => DiffDoc, side: "old" | "new"): Extension {
  return gutter({
    class: `cm-num-${side}`,
    lineMarker(view, line) {
      const m = getDoc().lineMeta[view.state.doc.lineAt(line.from).number - 1];
      return m ? new NumMarker(side === "old" ? m.oldNo : m.newNo) : null;
    },
    initialSpacer: () => new NumMarker(99999),
  });
}

/** Dispatched to make decorations re-read external state (reviewed marks, comments). */
export const refresh = StateEffect.define<null>();

/** Asks folds to show the given new-side line. */
export const openLine = StateEffect.define<number>();

function lineClasses(getDoc: () => DiffDoc, reviewed: () => Record<string, boolean>): Extension {
  const build = (view: EditorView): DecorationSet => {
    const b = new RangeSetBuilder<Decoration>();
    const { lineMeta, hunkStarts, whole } = getDoc();
    const heads = new Set(whole ? hunkStarts : []); // without separators the first line of a change says that it is reviewed
    for (const { from, to } of view.visibleRanges) {
      for (let pos = from; pos <= to; ) {
        const line = view.state.doc.lineAt(pos);
        const m = lineMeta[line.number - 1];
        if (m) {
          const cls = `cm-l-${m.kind}${(m.kind === "hunk" || heads.has(line.number - 1)) && reviewed()[m.hunkId] ? " cm-l-reviewed" : ""}`;
          b.add(line.from, line.from, Decoration.line({ class: cls }));
        }
        pos = line.to + 1;
      }
    }
    return b.finish();
  };
  return ViewPlugin.fromClass(
    class {
      decorations: DecorationSet;
      constructor(view: EditorView) {
        this.decorations = build(view);
      }
      update(u: ViewUpdate) {
        if (u.docChanged || u.viewportChanged || u.transactions.some((t) => t.effects.some((e) => e.is(refresh))))
          this.decorations = build(u.view);
      }
    },
    { decorations: (v) => v.decorations },
  );
}

/** Moves the cursor to the next (dir=1) or previous (dir=-1) hunk start. */
export function jumpHunk(view: EditorView, doc: DiffDoc, dir: 1 | -1): boolean {
  if (doc.hunkStarts.length === 0) return false;
  const cur = view.state.doc.lineAt(view.state.selection.main.head).number - 1;
  const starts = doc.hunkStarts;
  const target =
    dir === 1 ? starts.find((s) => s > cur) ?? starts[0] : [...starts].reverse().find((s) => s < cur) ?? starts[starts.length - 1];
  const line = view.state.doc.line(target + 1);
  view.dispatch({ selection: { anchor: line.from }, effects: EditorView.scrollIntoView(line.from, { y: "start", yMargin: doc.whole ? 100 : 40 }) });
  return true;
}

/** A file may arrive while a window is open over the code: the keys stay with the window. */
function focusCode(view: EditorView) {
  if (!document.querySelector(".qo-backdrop")) view.focus();
}

export interface CursorTarget {
  path: string;
  /** New-side line, or 0 on a deleted line. */
  line: number;
  /** 1-based byte column. */
  col: number;
  /** Screen position for a message near the cursor. */
  x: number;
  y: number;
  /** The place opens in a new tab beside the file on screen. */
  beside?: boolean;
}

/** A request to put the cursor on a line; a new object means a new request. */
export interface Reveal {
  side: "old" | "new";
  line: number;
  /** 1-based byte column. */
  col?: number;
  /** The code is scrolled as it was, instead of to the line; line 0 leaves the cursor alone. */
  view?: Scrolled;
}

/** How code is scrolled: a line, and how far below the top of the editor it is. */
export interface Scrolled {
  side: "old" | "new";
  line: number;
  top: number;
}

export interface DiffViewProps {
  path: string;
  doc: DiffDoc;
  reviewed: Record<string, boolean>;
  /** Extra CodeMirror extensions supplied by the parent; must be stable for the view's lifetime. */
  extensions: ((getDoc: () => DiffDoc) => Extension[])[];
  onView: (view: EditorView | null) => void;
  /** Code from outside the repository, which looks different. */
  library: boolean;
  reveal: Reveal | null;
  onDefinition: (t: CursorTarget) => void;
  onUsages: (t: CursorTarget) => void;
  onImplementations: (t: CursorTarget) => void;
  /** Receives the function that runs editor commands, while the editor exists. */
  commands: RefObject<((id: CommandId, byMouse?: boolean) => void) | null>;
  /** Whether the file is squeezed to the highlighted name. */
  onOnly: (on: boolean) => void;
  /** Explains the name at a new-side place (line 0 = deleted line); qualifier is the column of the name before its dot. */
  explain: (p: { path: string; line: number; col: number }, qualifier?: number) => Promise<Explained | null>;
  /** All places of the file that name the same thing. */
  same: (path: string, line: number, col: number) => Promise<NameSpan[]>;
  /** All of the file that is known, the way it is shown now: with the change in it, or as the new version alone. */
  whole: () => DiffDoc | null;
  /** Leads to a line of this file that may not be in the document yet. */
  onGo: (p: Place) => void;
  /** Says something near the cursor. */
  onNotice: (text: string, x: number, y: number) => void;
  /** A piece of code was clicked, selected, or asked for with a key. */
  onPick: OnPick;
  /** held: Ctrl/Cmd is down. */
  onHint: (e: Explained | null, at?: HintAt, held?: boolean) => void;
  /** New-side place of the cursor (or the closest line above it). */
  onCursor: (line: number, col: number) => void;
  /** The file is left: where the reader was. */
  onLeave: (path: string, at: Reveal) => void;
}

/** The line of the file a line of the document shows. */
function numbered(m: LineMeta | undefined): Pick<Scrolled, "side" | "line"> | null {
  if (!m || m.kind === "hunk" || m.kind === "gap") return null;
  return m.kind === "del" ? { side: "old", line: m.oldNo } : { side: "new", line: m.newNo };
}

const indexOf = (doc: DiffDoc, at: Pick<Scrolled, "side" | "line">) =>
  doc.lineMeta.findIndex((m) => {
    const n = numbered(m);
    return n?.line === at.line && n.side === at.side;
  });

/** Where the reader is: the cursor and what is on screen. */
function whereIs(view: EditorView, doc: DiffDoc): Reveal {
  const { state } = view;
  const at = state.doc.lineAt(state.selection.main.head);
  const [line, col] = cursorPlace(state, doc);
  const cursor = numbered(doc.lineMeta[at.number - 1]);
  const place = cursor?.side === "old" ? { ...cursor, col: byteCol(at.text, state.selection.main.head - at.from) } : { side: "new" as const, line, col };
  const box = view.scrollDOM.getBoundingClientRect();
  const topOf = (pos: number) => (view.coordsAtPos(pos)?.top ?? view.documentTop + view.lineBlockAt(pos).top) - box.top;
  // The line of the cursor if it is in sight, else the first one that is.
  const y = topOf(at.from);
  let i = cursor && y >= 0 && y < box.height ? at.number - 1 : state.doc.lineAt(view.lineBlockAtHeight(box.top - view.documentTop).from).number - 1;
  while (i < doc.lineMeta.length && !numbered(doc.lineMeta[i])) i++;
  const first = numbered(doc.lineMeta[i]);
  return first ? { ...place, view: { ...first, top: topOf(state.doc.line(i + 1).from) } } : place;
}

function targetAt(view: EditorView, path: string, doc: DiffDoc, pos: number): CursorTarget {
  const line = view.state.doc.lineAt(pos);
  const c = view.coordsAtPos(pos);
  return { path, line: doc.lineMeta[line.number - 1]?.newNo ?? 0, col: byteCol(line.text, pos - line.from), x: c?.left ?? 0, y: c?.bottom ?? 0 };
}

function cursorPlace(state: EditorState, doc: DiffDoc): [line: number, col: number] {
  const head = state.selection.main.head;
  const at = state.doc.lineAt(head);
  for (let i = at.number - 1; i >= 0; i--) {
    const n = doc.lineMeta[i]?.newNo;
    if (n) return [n, i === at.number - 1 ? byteCol(at.text, head - at.from) : 1];
  }
  return [0, 1];
}

/**
 * Read-only editor for one file. When the document grows (more context became
 * visible), it is edited in place, so the cursor, the scroll position and open
 * comment boxes stay where they are. Use key={path} to switch files.
 */
export function DiffView(props: DiffViewProps) {
  const { path, doc, reviewed, extensions, onView, reveal } = props;
  const host = useRef<HTMLDivElement>(null);
  const viewRef = useRef<EditorView | null>(null);
  const live = useRef(props);
  live.current = props;
  const shown = useRef(doc);
  const pending = useRef<Reveal | null>(null);

  useEffect(() => {
    if (!host.current) return;
    shown.current = live.current.doc;
    const getDoc = () => shown.current;
    /** What the code looks like, here and where the file is squeezed. */
    const look = (of: () => DiffDoc) => [
      numberGutter(of, "old"),
      numberGutter(of, "new"),
      lineClasses(of, () => live.current.reviewed),
      editorLanguage(path),
      syntaxHighlighting(ideHighlight),
    ];
    const names = hasLinks(path) ? sameNames(getDoc, (line, col) => live.current.same(path, line, col)) : null;
    const hold = new Hold((on) => live.current.onOnly(on));
    const view = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: shown.current.text,
        extensions: [
          // Read-only but "editable" so the caret and keyboard navigation work like in an IDE.
          EditorState.readOnly.of(true),
          EditorState.lineSeparator.of("\n"), // a stray \r must not shift lines against lineMeta
          highlightActiveLine(),
          drawSelection(),
          look(getDoc),
          commentHover,
          EditorView.lineWrapping,
          ...live.current.extensions.map((f) => f(getDoc)),
          keymap.of(standardKeymap),
          linkHover({
            explain: (v, pos) => {
              const at = v.state.doc.lineAt(pos);
              const q = qualifierOf(at.text, pos - at.from);
              const line = getDoc().lineMeta[at.number - 1]?.newNo ?? 0;
              return live.current.explain({ path, line, col: byteCol(at.text, pos - at.from) }, q ? byteCol(at.text, q.from) : undefined);
            },
            onHint: (e, at, held) => live.current.onHint(e, at, held),
          }),
          names?.extension ?? [],
          editorPick(path, getDoc, (...a) => live.current.onPick(...a)),
          EditorView.domEventHandlers({
            mousedown(e, v) {
              if (e.button !== 0 || !(e.ctrlKey || e.metaKey)) return false;
              const pos = v.posAtCoords({ x: e.clientX, y: e.clientY });
              if (pos === null) return false;
              v.dispatch({ selection: { anchor: pos } });
              live.current.onDefinition({ ...targetAt(v, path, getDoc(), pos), beside: e.shiftKey });
              return true;
            },
          }),
          EditorView.updateListener.of((u) => {
            if (u.selectionSet || u.docChanged) live.current.onCursor(...cursorPlace(u.state, getDoc()));
          }),
        ],
      }),
    });
    viewRef.current = view;
    onView(view);
    focusCode(view);
    const { commands } = live.current;
    commands.current = (id, byMouse = false) => {
      const here = () => targetAt(view, path, getDoc(), view.state.selection.main.head);
      if (id === "next" || id === "previous") jumpHunk(view, getDoc(), id === "next" ? 1 : -1);
      else if (id === "definition") live.current.onDefinition(here());
      else if (id === "usages") live.current.onUsages(here());
      else if (id === "implementations") live.current.onImplementations(here());
      else if (id === "only") {
        const squeeze = () => {
          const places = names?.places(view.state) ?? [];
          const { line, x, y } = here();
          if (places.length > 1) return holdOnlySame({ over: view, doc: live.current.whole() ?? getDoc(), places, line, look, onGo: (p) => (hold.left(), live.current.onGo(p)) });
          live.current.onNotice(places.length ? "This is its only place in the file" : `Click a name first, then ${byMouse ? "this button" : "hold the key"}`, x, y);
          return null;
        };
        if (byMouse) hold.toggle(squeeze);
        else hold.press(squeeze);
        return;
      }
      else {
        if (id === "ask" || id === "wider") pickHere(view, path, getDoc, live.current.onPick, id === "ask");
        return;
      }
      view.focus();
    };
    return () => {
      commands.current = null;
      hold.release();
      onView(null);
      viewRef.current = null;
      view.destroy();
    };
  }, [path, extensions, onView]);

  // The document changed: edit it in place.
  useEffect(() => {
    const view = viewRef.current;
    if (!view || shown.current === doc) return;
    const before = shown.current;
    const at = view.state.doc.lineAt(view.state.selection.main.head);
    const edits = docEdits(before, doc) ?? [{ from: 0, to: view.state.doc.length, insert: doc.text }];
    shown.current = doc;
    const changes = view.state.changes(edits);
    const { index, exact } = sameLine(before, at.number - 1, doc);
    const after = changes.apply(view.state.doc);
    const head = view.state.selection.main.head;
    const anchor = index >= 0 ? after.line(index + 1).from + (exact ? head - at.from : 0) : changes.mapPos(head);
    holdScroll(view, () => {
      // Back in the diff, the line being read must not end up in a fold.
      const line = before.whole && !doc.whole ? doc.lineMeta[index]?.newNo : 0;
      view.dispatch({ changes, selection: { anchor }, effects: [...(line ? [openLine.of(line)] : []), refresh.of(null)] });
      return (pos) => (pos === head ? anchor : changes.mapPos(pos, 1));
    });
  }, [doc]);

  // Before the code is taken off the page, while it still knows how it is scrolled.
  useLayoutEffect(
    () => () => {
      if (viewRef.current) live.current.onLeave(path, whereIs(viewRef.current, shown.current));
    },
    [path],
  );

  useEffect(() => {
    pending.current = reveal;
  }, [reveal]);

  // Runs after both effects above: the line may only become visible with a later document.
  useEffect(() => {
    const view = viewRef.current;
    const r = pending.current;
    if (!view || !r) return;
    const top = r.view ? indexOf(doc, r.view) : -1;
    const scroll = r.view && top >= 0 ? EditorView.scrollIntoView(view.state.doc.line(top + 1).from, { y: "start", yMargin: r.view.top }) : null;
    if (r.line === 0) {
      if (!scroll) return;
      pending.current = null;
      view.dispatch({ effects: scroll });
      return;
    }
    const idx = indexOf(doc, r);
    if (idx < 0) return;
    pending.current = null;
    releaseScroll(view);
    const line = view.state.doc.line(idx + 1);
    view.dispatch({ selection: { anchor: line.from + (r.col ? utf16Col(line.text, r.col) : 0) }, effects: [openLine.of(doc.lineMeta[idx].newNo), scroll ?? EditorView.scrollIntoView(line.from, { y: "center" })] });
    focusCode(view);
  }, [doc, reveal]);

  useEffect(() => {
    viewRef.current?.dispatch({ effects: refresh.of(null) });
  }, [reviewed]);

  return <div className={`diff-host${props.library ? " library" : ""}${doc.whole ? " whole" : ""}`} ref={host} />;
}
