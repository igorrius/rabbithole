import { useCallback, useEffect, useRef } from "react";
import { StateField, type EditorState, type Extension, type Range } from "@codemirror/state";
import { Decoration, EditorView, WidgetType, type DecorationSet } from "@codemirror/view";
import type { DiffDoc } from "../diff/diffDoc";
import { refresh } from "../diff/DiffView";
import type { FlowPlace } from "./flow";

/** A quiet mark at the end of a line that is part of a route. */
class Mark extends WidgetType {
  constructor(
    readonly place: FlowPlace,
    readonly open: (id: string) => void,
  ) {
    super();
  }
  eq(o: Mark) {
    return o.place.id === this.place.id && o.place.call === this.place.call;
  }
  toDOM() {
    const b = document.createElement("button");
    b.className = "cm-flow-mark";
    b.textContent = "⇢";
    b.title = this.place.call ? "This call is on a way to the change: show it in Flow (F)" : "This is on a way to the change: show it in Flow (F)";
    b.setAttribute("aria-label", "Show in Flow");
    b.tabIndex = -1;
    b.onmousedown = (e) => {
      e.preventDefault(); // the cursor stays
      e.stopPropagation();
    };
    b.onclick = () => this.open(this.place.id);
    return b;
  }
  ignoreEvent() {
    return true;
  }
}

/** Marks the lines of the open file that are in the flow. */
export function useFlowMarks(lines: Map<number, FlowPlace> | undefined, open: (id: string) => void) {
  const live = useRef({ lines, open });
  live.current = { lines, open };
  const view = useRef<EditorView | null>(null);
  const extensions = useCallback((getDoc: () => DiffDoc): Extension[] => {
    const build = (state: EditorState): DecorationSet => {
      const out: Range<Decoration>[] = [];
      const { lines } = live.current;
      if (lines)
        getDoc().lineMeta.forEach((m, i) => {
          const place = m.kind === "hunk" || m.kind === "gap" || m.kind === "del" ? undefined : lines.get(m.newNo);
          if (place && i < state.doc.lines) out.push(Decoration.widget({ side: 1, widget: new Mark(place, (id) => live.current.open(id)) }).range(state.doc.line(i + 1).to));
        });
      return Decoration.set(out);
    };
    return [
      StateField.define<DecorationSet>({
        create: build,
        update: (d, tr) => (tr.docChanged || tr.effects.some((e) => e.is(refresh)) ? build(tr.state) : d),
        provide: (f) => EditorView.decorations.from(f),
      }),
    ];
  }, []);
  const onView = useCallback((v: EditorView | null) => {
    view.current = v;
  }, []);
  useEffect(() => {
    view.current?.dispatch({ effects: refresh.of(null) });
  }, [lines]);
  return { extensions, onView };
}
