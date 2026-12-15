import { EditorState, type Extension } from "@codemirror/state";
import { Decoration, EditorView, WidgetType, highlightActiveLine } from "@codemirror/view";
import { holds } from "../keys";
import { byteCol } from "../nav/columns";
import type { NameSpan } from "../types";
import type { DiffDoc } from "./diffDoc";
import { same, shownSpans } from "./sameNames";

/** Lines shown above and below a place. */
const AROUND = 2;

/** 0-based line indexes, both included. */
interface Run {
  from: number;
  to: number;
}

/** What to hide of a document so that the given lines and a little around them stay. */
export function hiddenRuns(lines: number, keep: number[]): Run[] {
  const shown = new Set(keep.flatMap((k) => Array.from({ length: 2 * AROUND + 1 }, (_, i) => k - AROUND + i)));
  const runs: Run[] = [];
  for (let i = 0; i < lines; i++) {
    if (shown.has(i)) continue;
    const from = i;
    while (i + 1 < lines && !shown.has(i + 1)) i++;
    if (i > from) runs.push({ from, to: i }); // a separator is as high as the one line it would hide
  }
  return runs;
}

/** The headers of changes say nothing between lines taken from all over the file. */
export function withoutHunks(doc: DiffDoc): DiffDoc {
  const keep = (_: unknown, i: number) => doc.lineMeta[i].kind !== "hunk";
  return { text: doc.text.split("\n").filter(keep).join("\n"), lineMeta: doc.lineMeta.filter(keep), hunkStarts: [] };
}

class Separator extends WidgetType {
  constructor(readonly lines: number) {
    super();
  }
  eq(o: Separator) {
    return o.lines === this.lines;
  }
  toDOM() {
    const d = document.createElement("div");
    d.className = "only-same-gap";
    d.textContent = `⋯ ${this.lines} lines`;
    return d;
  }
}

/** A line of the file, as the reader clicked it. */
export interface Place {
  side: "old" | "new";
  line: number;
  /** 1-based byte column. */
  col: number;
}

interface Options {
  /** The editor of the file: it stays as it is, underneath. */
  over: EditorView;
  doc: DiffDoc;
  places: NameSpan[];
  /** New-side line of the cursor. */
  line: number;
  /** How code looks in this file. */
  look: (getDoc: () => DiffDoc) => Extension;
  /** What a click does is said only if the mouse is free for it. */
  byMouse: boolean;
  onGo: (p: Place) => void;
}

/**
 * Lays the file over its editor, squeezed to the places of one name, until the
 * key or the mouse button is released. Returns what ends it early.
 */
export function holdOnlySame({ over, doc: whole, places, line, look, byMouse, onGo }: Options): () => void {
  const doc = withoutHunks(whole);
  const base = EditorState.create({ doc: doc.text, extensions: EditorState.lineSeparator.of("\n") });
  const spans = shownSpans(base, doc, places);
  const runs = hiddenRuns(base.doc.lines, spans.map((s) => base.doc.lineAt(s.from).number - 1));
  const folds = runs.map((r) => Decoration.replace({ block: true, widget: new Separator(r.to - r.from + 1) }).range(base.doc.line(r.from + 1).from, base.doc.line(r.to + 1).to));

  const here = doc.lineMeta.findIndex((m) => m.newNo === line && m.kind !== "gap");
  const at = here >= 0 ? base.doc.line(here + 1).from : 0;
  // The line being read stays where the eyes are, if the rest leaves room for it.
  const top = (over.coordsAtPos(over.state.selection.main.head)?.top ?? 0) - over.scrollDOM.getBoundingClientRect().top;

  const layer = document.createElement("div");
  layer.className = "only-same";
  over.dom.parentElement!.append(layer);
  const view = new EditorView({
    parent: layer,
    scrollTo: EditorView.scrollIntoView(at, { y: "start", yMargin: Math.max(top, 0) }),
    state: EditorState.create({
      doc: base.doc,
      selection: { anchor: at },
      extensions: [
        EditorState.readOnly.of(true),
        EditorState.lineSeparator.of("\n"),
        EditorView.editable.of(false),
        highlightActiveLine(),
        look(() => doc),
        EditorView.lineWrapping,
        EditorView.decorations.of(Decoration.set(folds)),
        EditorView.decorations.of(Decoration.set(spans.map((s) => same.range(s.from, s.to)), true)),
        EditorView.domEventHandlers({
          mousedown(e, v) {
            e.preventDefault(); // the focus stays in the editor
            const onLine = e.target instanceof Element && e.target.closest(".cm-line");
            const pos = onLine ? v.posAtCoords({ x: e.clientX, y: e.clientY }) : null;
            if (e.button !== 0 || pos === null) return true;
            const l = v.state.doc.lineAt(pos);
            const m = doc.lineMeta[l.number - 1];
            const col = byteCol(l.text, pos - l.from);
            remove();
            onGo(m.newNo ? { side: "new", line: m.newNo, col } : { side: "old", line: m.oldNo, col });
            return true;
          },
        }),
      ],
    }),
  });
  const count = document.createElement("div");
  count.className = "only-same-count";
  count.textContent = `${spans.length} places in this file · ${byMouse ? "release to go back" : "click to go there"}`;
  layer.append(count);

  const remove = () => {
    view.destroy();
    layer.remove();
  };
  return remove;
}

/** How long to hold before the file is squeezed: a tap or a click must not make it flicker. A resting hand on the mouse needs more. */
const DELAY = { key: 200, mouse: 400 };
/** A mouse that moves further than this is selecting text. */
const STILL = 4;

/** Runs start once the key or the mouse button has been held for a while, and its answer when it is released. */
export class Hold {
  private end: (() => void) | null = null;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private stop: AbortController | null = null;

  press(by: "key" | { x: number; y: number }, start: () => (() => void) | null) {
    if (this.stop) return; // a held key repeats
    this.stop = new AbortController();
    const on = { capture: true, signal: this.stop.signal };
    window.addEventListener("blur", this.release, { signal: on.signal }); // it may be released in another window
    if (by === "key") window.addEventListener("keyup", (e) => holds("only", e) && this.release(), on);
    else {
      window.addEventListener("mouseup", this.release, on);
      window.addEventListener(
        "mousemove",
        (e) => {
          if (this.end) e.stopPropagation(); // the editor underneath must not select
          else if (Math.hypot(e.clientX - by.x, e.clientY - by.y) > STILL) this.release();
        },
        on,
      );
    }
    this.timer = setTimeout(() => (this.end = start()), by === "key" ? DELAY.key : DELAY.mouse);
  }
  release = () => {
    clearTimeout(this.timer);
    this.stop?.abort();
    this.stop = null;
    this.end?.();
    this.end = null;
  };
}
