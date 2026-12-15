import { StateEffect, StateField, type EditorState, type Extension } from "@codemirror/state";
import { Decoration, EditorView, type DecorationSet } from "@codemirror/view";
import type { DiffDoc } from "../diff/diffDoc";
import { byteCol, utf16Col } from "../nav/columns";
import { lineSpans, type Fragment, type OnPick, type Spot, type Surface } from "./fragment";

const setMark = StateEffect.define<DecorationSet>();
const picked = Decoration.mark({ class: "cm-picked" });

const field = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(d, tr) {
    d = d.map(tr.changes);
    for (const e of tr.effects) if (e.is(setMark)) d = e.value;
    return d;
  },
  provide: (f) => EditorView.decorations.from(f),
});

function spotOf(state: EditorState, doc: DiffDoc, pos: number): Spot | null {
  const at = state.doc.lineAt(pos);
  const m = doc.lineMeta[at.number - 1];
  return m && m.newNo > 0 && m.kind !== "hunk" && m.kind !== "gap" ? { line: m.newNo, col: byteCol(at.text, pos - at.from) } : null;
}

/** The parts of the document a piece covers; deleted lines in between are left out. */
function ranges(state: EditorState, doc: DiffDoc, f: Fragment): { from: number; to: number }[] {
  const at = new Map(doc.lineMeta.map((m, i) => [m.kind === "hunk" || m.kind === "gap" ? 0 : m.newNo, i + 1]));
  return lineSpans(f).flatMap((s) => {
    const n = at.get(s.line);
    if (!n || n > state.doc.lines) return [];
    const line = state.doc.line(n);
    const indent = line.text.length - line.text.trimStart().length;
    const from = line.from + Math.max(indent, utf16Col(line.text, s.from));
    const to = line.from + (s.to ? utf16Col(line.text, s.to) : line.text.trimEnd().length);
    return from < to ? [{ from, to }] : [];
  });
}

export function editorSurface(view: EditorView, path: string, getDoc: () => DiffDoc): Surface {
  return {
    path,
    mark: (f) => {
      if (!view.dom.isConnected) return;
      view.dispatch({ effects: setMark.of(f ? Decoration.set(ranges(view.state, getDoc(), f).map((r) => picked.range(r.from, r.to))) : Decoration.none) });
    },
    rect: (f) => {
      const [first] = ranges(view.state, getDoc(), f);
      const c = first && view.dom.isConnected ? view.coordsAtPos(first.from, 1) : null;
      const box = view.scrollDOM.getBoundingClientRect();
      return c && c.bottom > box.top && c.top < box.bottom ? { x: c.left, top: c.top, bottom: c.bottom } : null;
    },
  };
}

/** Picks the piece of code at the cursor. */
export function pickHere(view: EditorView, path: string, getDoc: () => DiffDoc, onPick: OnPick, ask: boolean) {
  const { from, to } = view.state.selection.main;
  const spot = (p: number) => spotOf(view.state, getDoc(), p);
  onPick(editorSurface(view, path, getDoc), spot(from), spot(to), ask);
}

/** A click picks the piece of code under it, a selection the smallest whole piece around it. */
export function editorPick(path: string, getDoc: () => DiffDoc, onPick: OnPick): Extension {
  return [
    field,
    EditorView.domEventHandlers({
      mousedown(e, view) {
        if (e.button !== 0 || e.ctrlKey || e.metaKey || !path.endsWith(".go")) return false;
        const up = () => setTimeout(() => view.dom.isConnected && pickHere(view, path, getDoc, onPick, false)); // after the editor has its selection
        window.addEventListener("mouseup", up, { once: true });
        return false;
      },
    }),
  ];
}
