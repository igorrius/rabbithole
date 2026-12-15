import { StateEffect, StateField, type Extension } from "@codemirror/state";
import { Decoration, EditorView, ViewPlugin, type DecorationSet } from "@codemirror/view";
import { identifierAt } from "./identifier";

interface Range {
  from: number;
  to: number;
}

const setLink = StateEffect.define<Range | null>();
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

/**
 * While Ctrl/Cmd is held, shows the identifier under the mouse as a link if a
 * click on it would lead somewhere. `leads` gets the identifier's position.
 */
export function linkHover(leads: (view: EditorView, pos: number) => Promise<boolean>): Extension {
  const plugin = ViewPlugin.fromClass(
    class {
      mouse: { x: number; y: number } | null = null;
      wanted: Range | null = null;

      constructor(readonly view: EditorView) {
        window.addEventListener("keydown", this.onKey);
        window.addEventListener("keyup", this.onKey);
        window.addEventListener("blur", this.clear);
      }
      destroy() {
        this.wanted = null;
        window.removeEventListener("keydown", this.onKey);
        window.removeEventListener("keyup", this.onKey);
        window.removeEventListener("blur", this.clear);
      }

      onKey = (e: KeyboardEvent) => {
        if (e.key === "Control" || e.key === "Meta") this.look(e.type === "keydown");
      };

      clear = () => {
        if (!this.wanted) return;
        this.wanted = null;
        this.view.dispatch({ effects: setLink.of(null) });
      };

      look(held: boolean) {
        const word = held ? this.wordUnderMouse() : null;
        if (!word) return this.clear();
        if (this.wanted?.from === word.from && this.wanted.to === word.to) return;
        this.clear();
        this.wanted = word;
        leads(this.view, word.from).then((yes) => {
          if (yes && this.wanted === word) this.view.dispatch({ effects: setLink.of(word) });
        });
      }

      wordUnderMouse(): Range | null {
        const pos = this.mouse && this.view.posAtCoords(this.mouse);
        if (!this.mouse || pos === null) return null;
        const line = this.view.state.doc.lineAt(pos);
        const word = identifierAt(line.text, pos - line.from);
        if (!word) return null;
        // Beside the end of a line the closest position still belongs to its last word.
        if (pos === line.to && this.mouse.x > (this.view.coordsAtPos(pos, -1)?.right ?? 0)) return null;
        return { from: line.from + word.from, to: line.from + word.to };
      }
    },
    {
      eventHandlers: {
        mousemove(e) {
          this.mouse = { x: e.clientX, y: e.clientY };
          this.look(e.ctrlKey || e.metaKey);
        },
        mouseleave() {
          this.mouse = null;
          this.clear();
        },
        mousedown() {
          this.clear();
        },
      },
      provide: () => linkField,
    },
  );
  return plugin;
}
