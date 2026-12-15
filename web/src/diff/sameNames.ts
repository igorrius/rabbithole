import { StateEffect, StateField, type EditorState, type Extension } from "@codemirror/state";
import { Decoration, EditorView, ViewPlugin, type DecorationSet, type ViewUpdate } from "@codemirror/view";
import { byteCol, utf16Col } from "../nav/columns";
import type { NameSpan } from "../types";
import type { DiffDoc } from "./diffDoc";
import { identifierAt, type Span } from "./identifier";

/** Where the given places of the file are in the document; those not shown are left out. */
export function shownSpans(state: EditorState, doc: DiffDoc, places: NameSpan[]): Span[] {
  const at = new Map<number, number>();
  doc.lineMeta.forEach((m, i) => m.newNo > 0 && m.kind !== "hunk" && m.kind !== "gap" && at.set(m.newNo, i + 1));
  return places.flatMap((p) => {
    const n = at.get(p.line);
    if (!n || n > state.doc.lines) return [];
    const line = state.doc.line(n);
    const [from, to] = [line.from + utf16Col(line.text, p.col), line.from + utf16Col(line.text, p.end)];
    return from < to ? [{ from, to }] : [];
  });
}

const setPlaces = StateEffect.define<NameSpan[]>();
export const same = Decoration.mark({ class: "cm-same" });

interface Found {
  places: NameSpan[];
  deco: DecorationSet;
}

function found(getDoc: () => DiffDoc) {
  const build = (state: EditorState, places: NameSpan[]): Found => {
    // One place alone is nothing to look for.
    const spans = places.length > 1 ? shownSpans(state, getDoc(), places) : [];
    return { places, deco: Decoration.set(spans.map((s) => same.range(s.from, s.to)), true) };
  };
  return StateField.define<Found>({
    create: () => ({ places: [], deco: Decoration.none }),
    update(value, tr) {
      for (const e of tr.effects) if (e.is(setPlaces)) return build(tr.state, e.value);
      return tr.docChanged ? build(tr.state, value.places) : value;
    },
    provide: (f) => EditorView.decorations.from(f, (v) => v.deco),
  });
}

/** Asks for all places of a file that name the same thing as the one given. */
export type LoadSame = (line: number, col: number) => Promise<NameSpan[]>;

/**
 * Highlights the name at the cursor wherever the file has it, with marks beside the scrollbar.
 * places are all of them, also those outside the document.
 */
export function sameNames(getDoc: () => DiffDoc, load: LoadSame): { extension: Extension; places: (state: EditorState) => NameSpan[] } {
  const field = found(getDoc);
  const marks = ViewPlugin.fromClass(
    class {
      bar = document.createElement("div");
      asked = 0;
      constructor(readonly view: EditorView) {
        this.bar.className = "cm-same-marks";
        view.dom.append(this.bar);
      }
      update(u: ViewUpdate) {
        if (u.selectionSet) this.look(u.transactions.some((t) => t.isUserEvent("select.pointer")));
        if (u.geometryChanged || u.startState.field(field) !== u.state.field(field)) this.draw();
      }
      look(clicked: boolean) {
        const now = ++this.asked;
        const { state } = this.view;
        const { main } = state.selection;
        const line = state.doc.lineAt(main.head);
        const at = main.empty ? identifierAt(line.text, main.head - line.from) : null;
        const no = getDoc().lineMeta[line.number - 1]?.newNo ?? 0;
        // A click beside the code puts the cursor at the end of the line.
        const beside = clicked && main.head === line.to;
        const asking = at && no > 0 && !beside ? load(no, byteCol(line.text, at.from)).catch(() => []) : Promise.resolve([]);
        void asking.then((places) => {
          if (now !== this.asked || !this.view.dom.isConnected) return;
          if (places.length > 0 || state.field(field).places.length > 0) this.view.dispatch({ effects: setPlaces.of(places) });
        });
      }
      draw() {
        this.view.requestMeasure({
          key: this,
          read: (view) => {
            const { scrollHeight, clientHeight } = view.scrollDOM;
            if (scrollHeight <= clientHeight) return [];
            const tops = new Set<number>();
            view.state.field(field).deco.between(0, view.state.doc.length, (from) => void tops.add(Math.round((view.lineBlockAt(from).top / scrollHeight) * 1000) / 10));
            return [...tops];
          },
          write: (tops) =>
            this.bar.replaceChildren(
              ...tops.map((top) => {
                const m = document.createElement("i");
                m.style.top = `${top}%`;
                return m;
              }),
            ),
        });
      }
      destroy() {
        this.asked++;
        this.bar.remove();
      }
    },
  );
  return { extension: [field, marks], places: (state) => state.field(field).places };
}
