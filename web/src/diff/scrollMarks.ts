import type { EditorState, Extension } from "@codemirror/state";
import { ViewPlugin, type EditorView, type ViewUpdate } from "@codemirror/view";

export interface ScrollMark {
  /** Position in the document. */
  pos: number;
  className?: string;
}

/** Marks beside the scrollbar, in a bar of the given class; none while the whole file fits on the screen. */
export function scrollMarks(barClass: string, marks: (state: EditorState) => ScrollMark[], changed: (u: ViewUpdate) => boolean): Extension {
  return ViewPlugin.fromClass(
    class {
      bar = document.createElement("div");
      constructor(readonly view: EditorView) {
        this.bar.className = `cm-scroll-marks ${barClass}`;
        view.dom.append(this.bar);
      }
      update(u: ViewUpdate) {
        if (u.geometryChanged || changed(u)) this.draw();
      }
      draw() {
        this.view.requestMeasure({
          key: this,
          read: (view) => {
            const { scrollHeight, clientHeight } = view.scrollDOM;
            if (scrollHeight <= clientHeight) return [];
            const at = new Map<string, { top: number; className: string }>();
            for (const { pos, className = "" } of marks(view.state)) {
              const top = Math.round((view.lineBlockAt(pos).top / scrollHeight) * 1000) / 10;
              at.set(`${top} ${className}`, { top, className });
            }
            return [...at.values()];
          },
          write: (all) =>
            this.bar.replaceChildren(
              ...all.map(({ top, className }) => {
                const m = document.createElement("i");
                m.className = className;
                m.style.top = `${top}%`;
                return m;
              }),
            ),
        });
      }
      destroy() {
        this.bar.remove();
      }
    },
  );
}
