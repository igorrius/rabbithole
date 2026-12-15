import { syntaxTree } from "@codemirror/language";
import { StateEffect, StateField, type EditorState, type Extension } from "@codemirror/state";
import { Decoration, EditorView, ViewPlugin, type DecorationSet } from "@codemirror/view";

interface Lines {
  from: number;
  to: number;
}

const isComment = (state: EditorState, pos: number) => syntaxTree(state).resolveInner(pos, 1).name.endsWith("Comment");

/** Whether a line has nothing but a comment, also in the middle of a long one. */
function onlyComment(state: EditorState, n: number): boolean {
  const line = state.doc.line(n);
  const indent = line.text.search(/\S/);
  return indent >= 0 && isComment(state, line.from + indent);
}

/** The lines of the comment a line belongs to, counted from 1. */
export function commentAround(state: EditorState, n: number): Lines | null {
  if (!onlyComment(state, n)) {
    const { from, to } = state.doc.line(n);
    return to > from && syntaxTree(state).resolveInner(to, -1).name.endsWith("Comment") ? { from: n, to: n } : null;
  }
  let [from, to] = [n, n];
  while (from > 1 && onlyComment(state, from - 1)) from--;
  while (to < state.doc.lines && onlyComment(state, to + 1)) to++;
  return { from, to };
}

const setLit = StateEffect.define<Lines | null>();
const lit = Decoration.line({ class: "cm-comment-lit" });

const litField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    if (tr.docChanged) deco = Decoration.none;
    for (const e of tr.effects)
      if (e.is(setLit)) {
        const lines = e.value;
        deco = lines ? Decoration.set(Array.from({ length: lines.to - lines.from + 1 }, (_, i) => lit.range(tr.state.doc.line(lines.from + i).from))) : Decoration.none;
      }
    return deco;
  },
  provide: (f) => EditorView.decorations.from(f),
});

/** Comments are quiet, see theme.css; the one under the mouse is shown in full. */
export const commentHover: Extension = [
  litField,
  ViewPlugin.define((view) => {
    const clear = () => view.state.field(litField).size > 0 && view.dispatch({ effects: setLit.of(null) });
    const move = (e: MouseEvent) => {
      const line = e.target instanceof Element ? e.target.closest(".cm-line") : null;
      if (!line || !view.contentDOM.contains(line)) return clear();
      const at = view.state.doc.lineAt(view.posAtDOM(line));
      const found = commentAround(view.state, at.number);
      if (!found) return clear();
      const first = view.state.field(litField).iter();
      if (first.value && first.from === view.state.doc.line(found.from).from) return; // it is already lit
      view.dispatch({ effects: setLit.of(found) });
    };
    view.scrollDOM.addEventListener("mousemove", move);
    view.scrollDOM.addEventListener("mouseleave", clear);
    return {
      destroy() {
        view.scrollDOM.removeEventListener("mousemove", move);
        view.scrollDOM.removeEventListener("mouseleave", clear);
      },
    };
  }),
];
