import { StateEffect, StateField, type EditorState, type Extension } from "@codemirror/state";
import { Decoration, EditorView, type DecorationSet } from "@codemirror/view";
import { isCode } from "../languages";
import type { DiffDoc } from "../diff/diffDoc";
import { scrollHeld } from "../diff/steady";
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
      const all = ranges(view.state, getDoc(), f);
      if (!all.length || !view.dom.isConnected) return null;
      const [first, last] = [all[0], all[all.length - 1]];
      const box = view.scrollDOM.getBoundingClientRect();
      const right = box.left + view.scrollDOM.clientWidth;
      const area = { top: box.top, bottom: box.bottom };
      /** A line as it is drawn; null far from the screen, where the editor draws nothing. */
      const drawn = (r: { from: number }) => {
        const a = view.coordsAtPos(r.from, 1);
        const b = a && view.coordsAtPos(view.state.doc.lineAt(r.from).to, -1);
        return a && b ? { left: a.left, top: a.top, bottom: a.bottom, end: b.top >= a.bottom ? right : b.right } : null; // a wrapped line has no free end
      };
      const c = drawn(first);
      const top = c?.top ?? view.documentTop + view.lineBlockAt(first.from).top;
      const bottom = view.coordsAtPos(last.to, -1)?.bottom ?? view.documentTop + view.lineBlockAt(last.to).bottom;
      if (bottom <= box.top || top >= box.bottom) return null;
      const { from, to } = view.viewport;
      const lines = all.filter((r) => r.to >= from && r.from <= to).flatMap((r) => drawn(r) ?? []);
      const at = c ? view.domAtPos(first.from).node : null;
      const mark = (at instanceof Element ? at : at?.parentElement)?.closest(".cm-line")?.querySelector(".cm-route-mark")?.getBoundingClientRect();
      return {
        x: c?.left ?? Math.min(right, ...lines.map((l) => l.left)),
        top,
        bottom: c?.bottom ?? top,
        // A mark of a route takes a part of the free end.
        end: !c || (mark && mark.top >= c.bottom) ? right : Math.max(c.end, mark?.right ?? 0),
        begins: !!c && c.bottom > box.top && c.top < box.bottom,
        last: bottom,
        widest: Math.max(box.left, ...lines.map((l) => l.end)),
        right,
        area,
      };
    },
    scrollBy: (dy) => scrollHeld(view, dy),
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
        if (e.button !== 0 || e.ctrlKey || e.metaKey || !isCode(path)) return false;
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
