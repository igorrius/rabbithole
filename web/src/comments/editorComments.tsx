import { useCallback, useEffect, useRef } from "react";
import { createRoot, type Root } from "react-dom/client";
import { RangeSetBuilder, StateField, type EditorState, type Extension } from "@codemirror/state";
import { Decoration, EditorView, GutterMarker, WidgetType, gutter, keymap, type DecorationSet } from "@codemirror/view";
import type { DiffDoc } from "../diff/diffDoc";
import { refresh } from "../diff/DiffView";
import { scrollMarks } from "../diff/scrollMarks";
import type { CodeLinks } from "../guide/names";
import { HintCard } from "./HintCard";
import { hintMarks } from "./hintMarks";
import { DiscussionCard } from "../discussions/DiscussionCard";
import type { Comment, CommentKind, Discussion, Hint } from "../types";
import { anchorFor, changeAt, metaIndexFor, type Anchor } from "./anchor";
import { CommentBox, CommentCard } from "./CommentBox";
import { Boxes, newKey, unsaved } from "./drafts";

export interface CommentHandlers {
  add: (a: Anchor, kind: CommentKind, body: string) => Promise<void>;
  update: (id: number, kind: CommentKind, body: string) => Promise<void>;
  remove: (id: number) => Promise<void>;
  toggleReviewed: (hunkId: string) => void;
  finishHint: (h: Hint, done: "dismissed" | "commented") => void;
  settle: (c: Comment, settled: boolean) => void;
  /** Comments whose discussions in the merge request are open. */
  openThere: ReadonlySet<number>;
  /** Where the discussions are: GitLab or GitHub. */
  service: string;
  /** Opens the window that replaces the text of a sent comment, if there is a merge request. */
  updateThere?: (c: Comment) => void;
  /** Settles a comment and resolves its discussion. */
  resolveComment: (c: Comment) => void;
  resolve: (d: Discussion, resolved: boolean) => Promise<void>;
  reply: (d: Discussion, body: string) => Promise<void>;
  links: CodeLinks;
  openPlace: (path: string, line: number) => void;
}

interface Live {
  comments: Comment[];
  hints: Hint[];
  discussions: Discussion[];
  unfolded: Set<string>; // discussions; a card is made anew when it scrolls into view
  path: string;
  boxes: Boxes; // for new comments
  h: CommentHandlers;
  /** Shows the boxes as they are now. */
  update: () => void;
}

export class ReactWidget extends WidgetType {
  private root: Root | null = null;
  constructor(readonly id: string, readonly render: (view: EditorView) => React.ReactNode, readonly className = "cm-comment-widget") {
    super();
  }
  eq(o: ReactWidget) {
    return o.id === this.id;
  }
  toDOM(view: EditorView) {
    const el = document.createElement("div");
    el.className = this.className;
    this.root = createRoot(el);
    this.root.render(this.render(view));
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

function widgets(getDoc: () => DiffDoc, live: () => Live) {
  const build = (state: EditorState): DecorationSet => {
    const { comments, hints, discussions, unfolded, path, boxes, h } = live();
    const doc = getDoc();
    const drafts = new Map<number, Anchor>();
    for (const a of boxes.of(path)) {
      const i = metaIndexFor(doc.lineMeta, a.side, a.line);
      if (i >= 0) drafts.set(i, anchorFor(doc.lineMeta[i]) ?? a);
    }
    const byLine = new Map<number, Comment[]>();
    for (const c of comments) {
      const i = metaIndexFor(doc.lineMeta, c.side, c.line);
      if (i >= 0) byLine.set(i, [...(byLine.get(i) ?? []), c]);
    }
    const hintLines = new Map<number, Hint[]>();
    for (const x of hints) {
      const i = metaIndexFor(doc.lineMeta, "new", x.line);
      if (i >= 0) hintLines.set(i, [...(hintLines.get(i) ?? []), x]);
    }
    const talks = new Map<number, Discussion[]>();
    for (const d of discussions) {
      const i = metaIndexFor(doc.lineMeta, d.side, d.line);
      if (i >= 0) talks.set(i, [...(talks.get(i) ?? []), d]);
    }
    const lines = [...new Set([...byLine.keys(), ...talks.keys(), ...hintLines.keys(), ...drafts.keys()])].sort((a, b) => a - b);
    const b = new RangeSetBuilder<Decoration>();
    for (const i of lines) {
      if (i + 1 > state.doc.lines) continue;
      const pos = state.doc.line(i + 1).to;
      for (const x of hintLines.get(i) ?? [])
        b.add(pos, pos, Decoration.widget({
          block: true, side: 1,
          widget: new ReactWidget(`hint${x.id}`, () => (
            <HintCard
              hint={x}
              links={live().h.links}
              onOpen={(path, line) => live().h.openPlace(path, line)}
              onComment={async (k, body) => {
                await live().h.add({ side: "new", line: x.line, hunkId: x.hunkId }, k, body);
                live().h.finishHint(x, "commented");
              }}
              onDismiss={() => live().h.finishHint(x, "dismissed")}
            />
          )),
        }));
      for (const d of talks.get(i) ?? [])
        b.add(pos, pos, Decoration.widget({
          block: true, side: 1,
          widget: new ReactWidget(`talk${d.id}:${d.outdated}:${d.movedFrom}:${d.renamedFrom}:${d.resolvable}:${d.check?.status}:${d.notes.map((n) => n.body).join("\n")}`, () => (
            <DiscussionCard
              d={d}
              service={live().h.service}
              links={live().h.links}
              onOpen={(path, line) => live().h.openPlace(path, line)}
              onResolve={(x, resolved) => live().h.resolve(x, resolved)}
              onReply={(x, body) => live().h.reply(x, body)}
              initial={unfolded.has(d.id)}
              onToggle={(open) => (open ? unfolded.add(d.id) : unfolded.delete(d.id))}
            />
          )),
        }));
      for (const c of byLine.get(i) ?? []) {
        const key = `c${c.id}:${c.updatedAt}:${c.kind}:${c.outdated}:${c.movedFrom}:${c.renamedFrom}:${c.check?.status}:${c.sent?.link}:${c.sent?.changed}:${!!h.updateThere}:${h.openThere.has(c.id)}`;
        b.add(pos, pos, Decoration.widget({
          block: true, side: 1,
          widget: new ReactWidget(key, () => (
            <CommentCard c={c} links={live().h.links} onOpen={(path, line) => live().h.openPlace(path, line)} onUpdate={(k, body) => h.update(c.id, k, body)} onDelete={() => h.remove(c.id)} onSettle={(settled) => live().h.settle(c, settled)} onResolve={h.openThere.has(c.id) ? () => live().h.resolveComment(c) : undefined} service={h.service} onUpdateThere={h.updateThere && (() => live().h.updateThere?.(c))} />
          )),
        }));
      }
      const a = drafts.get(i);
      if (a) {
        const close = (view: EditorView) => {
          boxes.remove(path, a);
          if (live().path !== path) return; // saved after the file was left
          live().update();
          view.focus();
        };
        b.add(pos, pos, Decoration.widget({
          block: true, side: 2,
          widget: new ReactWidget(`draft:${a.side}:${a.line}`, (view) => (
            <CommentBox
              at={{ key: newKey(path, a), path, line: a.line, side: a.side }}
              onSave={async (k, body) => {
                await h.add(a, k, body);
                close(view);
              }}
              onCancel={() => close(view)}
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

/** Whether there is unsaved text under a deleted line of the file, which is out of sight when that line is no longer shown. */
export const writingOnDeleted = (path: string): boolean => unsaved().some((d) => d.path === path && d.side === "old");

function cursorIndex(view: EditorView): number {
  return view.state.doc.lineAt(view.state.selection.main.head).number - 1;
}

/**
 * Comment widgets, "+" gutter and the comment and reviewed commands for a DiffView. The returned extension
 * factory is stable for the component's lifetime; state changes are pushed via `refresh`.
 */
export function useEditorComments(path: string, comments: Comment[], hints: Hint[], discussions: Discussion[], h: CommentHandlers) {
  const viewRef = useRef<EditorView | null>(null);
  const viewPath = useRef(path);
  const actions = useRef<Record<"comment" | "reviewed", (v: EditorView) => void> | null>(null);
  const live = useRef<Live>({ comments, hints, discussions, unfolded: new Set(), path, boxes: new Boxes(), h, update: () => {} });
  live.current.path = path;
  live.current.comments = comments;
  live.current.hints = hints;
  live.current.discussions = discussions;
  live.current.h = h;
  live.current.update = () => viewRef.current?.dispatch({ effects: refresh.of(null) });

  useEffect(() => {
    viewRef.current?.dispatch({ effects: refresh.of(null) });
  }, [comments, hints, discussions, h.openThere, !h.updateThere]);

  const extensions = useCallback((getDoc: () => DiffDoc): Extension[] => {
    const openDraft = (i: number) => {
      const m = getDoc().lineMeta[i];
      const a = m && anchorFor(m);
      if (!a) return false;
      const { path, boxes, update } = live.current;
      const open = () => document.querySelector<HTMLTextAreaElement>(`[data-draft="${CSS.escape(newKey(path, a))}"] textarea`);
      const there = open();
      if (there) return there.focus(), true;
      boxes.add(path, a);
      update();
      return true;
    };
    actions.current = {
      comment: (v) => void openDraft(cursorIndex(v)),
      reviewed: (v) => {
        const { lineMeta } = getDoc();
        const at = cursorIndex(v);
        const i = changeAt(lineMeta, at); // a route or a link often leads to an unchanged line
        if (i < 0) return;
        live.current.h.toggleReviewed(lineMeta[i].hunkId);
        if (i !== at) v.dispatch({ effects: EditorView.scrollIntoView(v.state.doc.line(i + 1).from, { y: "nearest", yMargin: 40 }) });
      },
    };
    return [
      widgets(getDoc, () => live.current),
      scrollMarks(
        "cm-hint-marks",
        (state) =>
          hintMarks(live.current.hints, getDoc().lineMeta)
            .filter((m) => m.index < state.doc.lines)
            .map((m) => ({ pos: state.doc.line(m.index + 1).from, className: m.security ? "security" : "" })),
        (u) => u.docChanged || u.transactions.some((t) => t.effects.some((e) => e.is(refresh))),
      ),
      gutter({
        class: "cm-comment-gutter",
        lineMarker: (view, line) => (anchorFor(getDoc().lineMeta[view.state.doc.lineAt(line.from).number - 1] ?? { kind: "hunk", oldNo: 0, newNo: 0, hunkId: "" }) ? plus : null),
        domEventHandlers: {
          mousedown(view, line) {
            return openDraft(view.state.doc.lineAt(line.from).number - 1);
          },
        },
      }),
      keymap.of([
        {
          key: "Escape",
          run: () => {
            const { path, boxes, update } = live.current;
            const before = boxes.of(path).length;
            boxes.leave(path); // one with a text in it is closed from inside
            if (boxes.of(path).length === before) return false;
            update();
            return true;
          },
        },
      ]),
    ];
  }, []);

  const onView = useCallback((v: EditorView | null) => {
    viewRef.current = v;
    if (v) viewPath.current = live.current.path;
    else live.current.boxes.leave(viewPath.current);
  }, []);

  /** Runs a comment command at the cursor of the open editor. */
  const run = useCallback((id: "comment" | "reviewed") => {
    if (viewRef.current) actions.current?.[id](viewRef.current);
  }, []);

  /** Gives the keys back to the code. */
  const focus = useCallback(() => viewRef.current?.focus(), []);

  /** Shows texts that were brought back in the open file. */
  const redraw = useCallback(() => live.current.update(), []);

  return { extensions, onView, run, focus, redraw };
}
