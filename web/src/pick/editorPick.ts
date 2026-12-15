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
      const end = first && c ? view.coordsAtPos(view.state.doc.lineAt(first.from).to, -1) : null;
      const box = view.scrollDOM.getBoundingClientRect();
      if (!c || !end || c.bottom <= box.top || c.top >= box.bottom) return null;
      const right = box.left + view.scrollDOM.clientWidth;
      const at = view.domAtPos(first.from).node;
      const mark = (at instanceof Element ? at : at.parentElement)?.closest(".cm-line")?.querySelector(".cm-route-mark")?.getBoundingClientRect();
      // A wrapped line has no free end, and a mark of a route takes a part of it.
      return { x: c.left, top: c.top, bottom: c.bottom, end: end.top >= c.bottom || (mark && mark.top >= c.bottom) ? right : Math.max(end.right, mark?.right ?? 0), right };
    },
    holds: (e, f) => {
      const line = e.target instanceof Element ? e.target.closest(".cm-line") : null;
      if (!line || !view.contentDOM.contains(line)) return false;
      const pos = view.state.doc.lineAt(view.posAtDOM(line));
      return ranges(view.state, getDoc(), f).some((r) => r.from >= pos.from && r.from <= pos.to);
    },
  };
}

/** Picks the piece of code at the cursor. */
export function pickHere(view: EditorView, path: string, getDoc: () => DiffDoc, onPick: OnPick, ask: boolean) {
  const { from, to } = view.state.selection.main;
  const spot = (p: number) => spotOf(view.state, getDoc(), p);
  onPick(editorSurface(view, path, getDoc), spot(from), spot(to), ask);
}

/** Whether the mouse is on the text of a line and not in the space around it. */
function onText(view: EditorView, e: MouseEvent): boolean {
  const pos = view.posAtCoords({ x: e.clientX, y: e.clientY });
  if (pos === null) return false;
  const line = view.state.doc.lineAt(pos);
  const indent = line.text.length - line.text.trimStart().length;
  const [a, b] = [view.coordsAtPos(line.from + indent, 1), view.coordsAtPos(line.to, -1)];
  if (!a || !b || !line.text.trim()) return false;
  return b.top >= a.bottom || (e.clientX >= a.left - 2 && e.clientX <= b.right + 2);
}

/** A click on code picks the piece under it, a selection the smallest whole piece around it. */
export function editorPick(path: string, getDoc: () => DiffDoc, onPick: OnPick): Extension {
  return [
    field,
    EditorView.domEventHandlers({
      mousedown(e, view) {
        if (e.button !== 0 || e.ctrlKey || e.metaKey || !path.endsWith(".go")) return false;
        const text = onText(view, e);
        const up = () =>
          setTimeout(() => {
            // after the editor has its selection
            if (view.dom.isConnected && (text || !view.state.selection.main.empty)) pickHere(view, path, getDoc, onPick, false);
          });
        window.addEventListener("mouseup", up, { once: true });
        return false;
      },
    }),
  ];
}
