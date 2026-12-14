import { useCallback, useEffect, useRef } from "react";
import { createRoot, type Root } from "react-dom/client";
import { RangeSetBuilder, StateField, type EditorState, type Extension } from "@codemirror/state";
import { Decoration, EditorView, GutterMarker, WidgetType, gutter, keymap, type DecorationSet } from "@codemirror/view";
import type { DiffDoc } from "../diff/diffDoc";
import { refresh } from "../diff/DiffView";
import type { Comment, CommentKind } from "../types";
import { anchorFor, metaIndexFor, type Anchor } from "./anchor";
import { CommentBox, CommentCard } from "./CommentBox";

export interface CommentHandlers {
  add: (a: Anchor, kind: CommentKind, body: string) => Promise<void>;
  update: (id: number, kind: CommentKind, body: string) => Promise<void>;
  remove: (id: number) => Promise<void>;
  toggleReviewed: (hunkId: string) => void;
}

interface Live {
  comments: Comment[];
  draft: number | null; // doc line index with an open new-comment box
  h: CommentHandlers;
  setDraft: (line: number | null) => void;
}

class ReactWidget extends WidgetType {
  private root: Root | null = null;
  constructor(readonly id: string, readonly render: () => React.ReactNode) {
    super();
  }
  eq(o: ReactWidget) {
    return o.id === this.id;
  }
  toDOM() {
    const el = document.createElement("div");
    el.className = "cm-comment-widget";
    this.root = createRoot(el);
    this.root.render(this.render());
    return el;
  }
  destroy() {
    const r = this.root;
    this.root = null;
    queueMicrotask(() => r?.unmount());
  }
  ignoreEvent() {
    return true;
  }
}

class PlusMarker extends GutterMarker {
  toDOM() {
    const s = document.createElement("span");
    s.className = "cm-add-comment";
    s.textContent = "+";
    s.title = "Add comment (C)";
    return s;
  }
}
const plus = new PlusMarker();

function widgets(doc: DiffDoc, live: () => Live) {
  const build = (state: EditorState): DecorationSet => {
    const { comments, draft, h, setDraft } = live();
    const byLine = new Map<number, Comment[]>();
    for (const c of comments) {
      const i = metaIndexFor(doc.lineMeta, c.side, c.line);
      if (i >= 0) byLine.set(i, [...(byLine.get(i) ?? []), c]);
    }
    const lines = [...new Set([...byLine.keys(), ...(draft !== null ? [draft] : [])])].sort((a, b) => a - b);
    const b = new RangeSetBuilder<Decoration>();
    for (const i of lines) {
      if (i + 1 > state.doc.lines) continue;
      const pos = state.doc.line(i + 1).to;
      for (const c of byLine.get(i) ?? []) {
        const key = `c${c.id}:${c.updatedAt}:${c.kind}:${c.outdated}`;
        b.add(pos, pos, Decoration.widget({
          block: true, side: 1,
          widget: new ReactWidget(key, () => (
            <CommentCard c={c} onUpdate={(k, body) => h.update(c.id, k, body)} onDelete={() => h.remove(c.id)} />
          )),
        }));
      }
      if (i === draft) {
        const a = anchorFor(doc.lineMeta[i]);
        if (a)
          b.add(pos, pos, Decoration.widget({
            block: true, side: 2,
            widget: new ReactWidget(`draft${i}`, () => (
              <CommentBox
                onSave={async (k, body) => {
                  await h.add(a, k, body);
                  setDraft(null);
                }}
                onCancel={() => setDraft(null)}
              />
            )),
          }));
      }
    }
    return b.finish();
  };
  return StateField.define<DecorationSet>({
    create: build,
    update: (deco, tr) => (tr.effects.some((e) => e.is(refresh)) ? build(tr.state) : deco.map(tr.changes)),
    provide: (f) => EditorView.decorations.from(f),
  });
}

function cursorIndex(view: EditorView): number {
  return view.state.doc.lineAt(view.state.selection.main.head).number - 1;
}

/**
 * Comment widgets, "+" gutter and C/R keys for a DiffView. The returned extension
 * factory is stable for the component's lifetime; state changes are pushed via `refresh`.
 */
export function useEditorComments(comments: Comment[], h: CommentHandlers) {
  const viewRef = useRef<EditorView | null>(null);
  const live = useRef<Live>({ comments, draft: null, h, setDraft: () => {} });
  live.current.comments = comments;
  live.current.h = h;
  live.current.setDraft = (line) => {
    live.current.draft = line;
    viewRef.current?.dispatch({ effects: refresh.of(null) });
    if (line === null) viewRef.current?.focus();
  };

  useEffect(() => {
    viewRef.current?.dispatch({ effects: refresh.of(null) });
  }, [comments]);

  const extensions = useCallback((doc: DiffDoc): Extension[] => {
    const openDraft = (i: number) => {
      if (!anchorFor(doc.lineMeta[i])) return false;
      live.current.setDraft(i);
      return true;
    };
    return [
      widgets(doc, () => live.current),
      gutter({
        class: "cm-comment-gutter",
        lineMarker: (view, line) => (anchorFor(doc.lineMeta[view.state.doc.lineAt(line.from).number - 1] ?? { kind: "hunk", oldNo: 0, newNo: 0, hunkId: "" }) ? plus : null),
        domEventHandlers: {
          mousedown(view, line) {
            return openDraft(view.state.doc.lineAt(line.from).number - 1);
          },
        },
      }),
      keymap.of([
        { key: "c", run: (v) => openDraft(cursorIndex(v)) },
        {
          key: "r",
          run: (v) => {
            const m = doc.lineMeta[cursorIndex(v)];
            if (!m) return false;
            live.current.h.toggleReviewed(m.hunkId);
            return true;
          },
        },
      ]),
    ];
  }, []);

  const onView = useCallback((v: EditorView | null) => {
    viewRef.current = v;
    if (v === null) live.current.draft = null;
  }, []);

  return { extensions, onView };
}
