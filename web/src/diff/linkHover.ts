import { StateEffect, StateField, type Extension } from "@codemirror/state";
import { Decoration, EditorView, ViewPlugin, type DecorationSet, type ViewUpdate } from "@codemirror/view";
import { Hover } from "../nav/hover";
import type { Explained, HintAt } from "../nav/SymbolHint";
import { identifierAt, type Span } from "./identifier";

const setLink = StateEffect.define<Span | null>();
const mark = Decoration.mark({ class: "cm-link" });

const linkField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(link, tr) {
    if (tr.docChanged) link = Decoration.none;
    for (const e of tr.effects) if (e.is(setLink)) link = e.value ? Decoration.set(mark.range(e.value.from, e.value.to)) : Decoration.none;
    return link;
  },
  provide: (f) => EditorView.decorations.from(f),
});

interface Options {
  /** Explains the identifier that starts at a position, or null if nothing is known. */
  explain: (view: EditorView, pos: number) => Promise<Explained | null>;
  /** held: Ctrl/Cmd is down. */
  onHint: (e: Explained | null, at?: HintAt, held?: boolean) => void;
}

/**
 * Explains the identifier under the mouse. While Ctrl/Cmd is held it also looks
 * like a link, but only if a click on it would lead somewhere.
 */
export function linkHover({ explain, onHint }: Options): Extension {
  return ViewPlugin.fromClass(
    class {
      mouse: { x: number; y: number } | null = null;
      linked = false;
      hover = new Hover<Span, Explained>({
        same: (a, b) => a.from === b.from && a.to === b.to,
        find: (w) => explain(this.view, w.from),
        show: (w, found, held) => {
          this.link(held ? w : null);
          const c = this.view.coordsAtPos(w.from, 1);
          if (c) onHint(found, { x: c.left, top: c.top, bottom: c.bottom }, held);
        },
        hide: () => {
          this.link(null);
          onHint(null);
        },
      });

      constructor(readonly view: EditorView) {
        window.addEventListener("keydown", this.onKey);
        window.addEventListener("keyup", this.onKey);
        window.addEventListener("blur", this.leave);
        // Not eventHandlers of the plugin: those do not see the mouse enter a widget.
        view.scrollDOM.addEventListener("mousemove", this.onMove);
        view.scrollDOM.addEventListener("mouseleave", this.leave);
        view.scrollDOM.addEventListener("mousedown", this.leave);
        view.scrollDOM.addEventListener("scroll", this.leave);
      }
      update(u: ViewUpdate) {
        if (!u.docChanged) return;
        this.hover.stop();
        this.linked = false;
        onHint(null);
      }
      destroy() {
        this.hover.stop();
        window.removeEventListener("keydown", this.onKey);
        window.removeEventListener("keyup", this.onKey);
        window.removeEventListener("blur", this.leave);
        const s = this.view.scrollDOM;
        s.removeEventListener("mousemove", this.onMove);
        s.removeEventListener("mouseleave", this.leave);
        s.removeEventListener("mousedown", this.leave);
        s.removeEventListener("scroll", this.leave);
      }

      onKey = (e: KeyboardEvent) => {
        if (e.key === "Control" || e.key === "Meta") this.hover.over(this.wordUnderMouse(), e.type === "keydown");
      };
      onMove = (e: MouseEvent) => {
        const inWidget = (e.target as Element).closest(".cm-context-widget, .cm-comment-widget, .cm-route-mark");
        this.mouse = inWidget ? null : { x: e.clientX, y: e.clientY };
        this.hover.over(this.wordUnderMouse(), e.ctrlKey || e.metaKey);
      };
      leave = () => {
        this.mouse = null;
        this.hover.over(null, false);
      };

      link(w: Span | null) {
        if (!w && !this.linked) return;
        this.linked = w !== null;
        this.view.dispatch({ effects: setLink.of(w) });
      }

      wordUnderMouse(): Span | null {
        const pos = this.mouse && this.view.posAtCoords(this.mouse);
        if (!this.mouse || pos === null) return null;
        const line = this.view.state.doc.lineAt(pos);
        const word = identifierAt(line.text, pos - line.from);
        if (!word) return null;
        const span = { from: line.from + word.from, to: line.from + word.to };
        // The closest position may belong to a word the mouse is not on, as beside the end of a line.
        const [a, b] = [this.view.coordsAtPos(span.from, 1), this.view.coordsAtPos(span.to, -1)];
        const wrapped = a && b && b.top > a.bottom;
        return a && b && (wrapped || (this.mouse.x >= a.left - 1 && this.mouse.x <= b.right + 1)) ? span : null;
      }
    },
    { provide: () => linkField },
  );
}
