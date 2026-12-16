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
  onGo: (p: Place) => void;
}

/**
 * Lays the file over its editor, squeezed to the places of one name, until the
 * key is released. Returns what ends it early.
 */
export function holdOnlySame({ over, doc: whole, places, line, look, onGo }: Options): () => void {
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
  count.textContent = `${spans.length} places in this file · click to go there`;
  layer.append(count);

  const remove = () => {
    view.destroy();
    layer.remove();
  };
  return remove;
}

/** How long to hold the key before the file is squeezed, in ms: a tap must not make it flicker. */
const DELAY = 200;

/**
 * Runs start once the key has been held for a while, and its answer when it is
 * released. Without a key it is switched on and off.
 */
export class Hold {
  private latched = false;
  /** onChange hears whether the file is squeezed now. */
  constructor(private readonly onChange: (on: boolean) => void) {}
  private end: (() => void) | null = null;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private stop: AbortController | null = null;

  press(start: () => (() => void) | null) {
    if (this.stop) return; // a held key repeats
    this.stop = new AbortController();
    const { signal } = this.stop;
    window.addEventListener("blur", this.release, { signal }); // it may be released in another window
    window.addEventListener("keyup", (e) => holds("only", e) && this.release(), { capture: true, signal });
    this.timer = setTimeout(() => this.begin(start), DELAY);
  }
  toggle(start: () => (() => void) | null) {
    if (this.stop) return this.release();
    this.stop = new AbortController();
    this.latched = true;
    // Any key means the code again; Esc and the key of the mode itself mean nothing else.
    const onKey = (e: KeyboardEvent) => {
      if (["Control", "Meta", "Shift", "Alt"].includes(e.key)) return;
      if (e.key === "Escape" || holds("only", e)) {
        e.preventDefault();
        e.stopPropagation();
      }
      this.release();
    };
    window.addEventListener("keydown", onKey, { capture: true, signal: this.stop.signal });
    // So does a click beside it; the button itself comes back here.
    const onDown = (e: MouseEvent) => !(e.target instanceof Element && e.target.closest(".only-same, .only-name")) && this.release();
    window.addEventListener("mousedown", onDown, { capture: true, signal: this.stop.signal });
    this.begin(start);
    if (!this.end) this.release();
  }
  private begin(start: () => (() => void) | null) {
    this.end = start();
    if (this.end) this.onChange(true);
  }
  /** The reader went to a line, which has ended it; a key may still be down and must not start it again. */
  left() {
    this.onChange(false);
    if (this.latched) this.release();
  }
  release = () => {
    clearTimeout(this.timer);
    this.stop?.abort();
    this.stop = null;
    this.latched = false;
    if (!this.end) return;
    this.end();
    this.end = null;
    this.onChange(false);
  };
}
