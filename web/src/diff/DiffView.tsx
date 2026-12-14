import { useEffect, useMemo, useRef } from "react";
import { EditorState, RangeSetBuilder, StateEffect, type Extension } from "@codemirror/state";
import {
  Decoration, EditorView, GutterMarker, ViewPlugin, drawSelection, gutter, highlightActiveLine, keymap,
  type DecorationSet, type ViewUpdate,
} from "@codemirror/view";
import { syntaxHighlighting } from "@codemirror/language";
import { ideHighlight } from "./highlight";
import { go } from "@codemirror/lang-go";
import { standardKeymap } from "@codemirror/commands";
import type { FileDiff } from "../types";
import { diffDoc, type DiffDoc } from "./diffDoc";

class NumMarker extends GutterMarker {
  constructor(readonly n: number) {
    super();
  }
  eq(o: NumMarker) {
    return o.n === this.n;
  }
  toDOM() {
    return document.createTextNode(this.n ? String(this.n) : "");
  }
}

function numberGutter(doc: DiffDoc, side: "old" | "new"): Extension {
  return gutter({
    class: `cm-num-${side}`,
    lineMarker(view, line) {
      const m = doc.lineMeta[view.state.doc.lineAt(line.from).number - 1];
      return m ? new NumMarker(side === "old" ? m.oldNo : m.newNo) : null;
    },
    initialSpacer: () => new NumMarker(99999),
  });
}

/** Dispatched to make decorations re-read external state (reviewed marks, comments). */
export const refresh = StateEffect.define<null>();

function lineClasses(doc: DiffDoc, reviewed: () => Record<string, boolean>): Extension {
  const build = (view: EditorView): DecorationSet => {
    const b = new RangeSetBuilder<Decoration>();
    for (const { from, to } of view.visibleRanges) {
      for (let pos = from; pos <= to; ) {
        const line = view.state.doc.lineAt(pos);
        const m = doc.lineMeta[line.number - 1];
        if (m) {
          const cls = `cm-l-${m.kind}${m.kind === "hunk" && reviewed()[m.hunkId] ? " cm-l-reviewed" : ""}`;
          b.add(line.from, line.from, Decoration.line({ class: cls }));
        }
        pos = line.to + 1;
      }
    }
    return b.finish();
  };
  return ViewPlugin.fromClass(
    class {
      decorations: DecorationSet;
      constructor(view: EditorView) {
        this.decorations = build(view);
      }
      update(u: ViewUpdate) {
        if (u.docChanged || u.viewportChanged || u.transactions.some((t) => t.effects.some((e) => e.is(refresh))))
          this.decorations = build(u.view);
      }
    },
    { decorations: (v) => v.decorations },
  );
}

/** Moves the cursor to the next (dir=1) or previous (dir=-1) hunk start. */
export function jumpHunk(view: EditorView, doc: DiffDoc, dir: 1 | -1): boolean {
  if (doc.hunkStarts.length === 0) return false;
  const cur = view.state.doc.lineAt(view.state.selection.main.head).number - 1;
  const starts = doc.hunkStarts;
  const target =
    dir === 1 ? starts.find((s) => s > cur) ?? starts[0] : [...starts].reverse().find((s) => s < cur) ?? starts[starts.length - 1];
  const line = view.state.doc.line(target + 1);
  view.dispatch({ selection: { anchor: line.from }, effects: EditorView.scrollIntoView(line.from, { y: "start", yMargin: 40 }) });
  return true;
}

export interface DiffViewProps {
  fd: FileDiff;
  reviewed: Record<string, boolean>;
  /** Extra CodeMirror extensions (comments, actions) supplied by the parent. */
  extensions?: (doc: DiffDoc) => Extension[];
  onView?: (view: EditorView | null, doc: DiffDoc) => void;
  /** Line to reveal after mounting (1-based new-side or old-side number). */
  reveal?: { side: "old" | "new"; line: number } | null;
}

export function DiffView({ fd, reviewed, extensions, onView, reveal }: DiffViewProps) {
  const host = useRef<HTMLDivElement>(null);
  const viewRef = useRef<EditorView | null>(null);
  const reviewedRef = useRef(reviewed);
  reviewedRef.current = reviewed;
  const doc = useMemo(() => diffDoc(fd), [fd]);

  useEffect(() => {
    viewRef.current?.dispatch({ effects: refresh.of(null) });
  }, [reviewed]);

  useEffect(() => {
    if (!host.current) return;
    const view = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: doc.text,
        extensions: [
          // Read-only but "editable" so the caret and keyboard navigation work like in an IDE.
          EditorState.readOnly.of(true),
          highlightActiveLine(),
          drawSelection(),
          numberGutter(doc, "old"),
          numberGutter(doc, "new"),
          lineClasses(doc, () => reviewedRef.current),
          fd.path.endsWith(".go") ? go() : [],
          syntaxHighlighting(ideHighlight),
          EditorView.lineWrapping,
          keymap.of([
            { key: "F7", run: (v) => jumpHunk(v, doc, 1), preventDefault: true },
            { key: "Shift-F7", run: (v) => jumpHunk(v, doc, -1), preventDefault: true },
          ]),
          keymap.of(standardKeymap),
          ...(extensions ? extensions(doc) : []),
        ],
      }),
    });
    viewRef.current = view;
    onView?.(view, doc);
    if (reveal) {
      const idx = doc.lineMeta.findIndex((m) => (reveal.side === "old" ? m.oldNo : m.newNo) === reveal.line && m.kind !== "hunk");
      if (idx >= 0) {
        const line = view.state.doc.line(idx + 1);
        view.dispatch({ selection: { anchor: line.from }, effects: EditorView.scrollIntoView(line.from, { y: "center" }) });
      }
    }
    view.focus();
    return () => {
      onView?.(null, doc);
      viewRef.current = null;
      view.destroy();
    };
    // Rebuild the editor only when the file, extensions or reveal target change.
  }, [doc, extensions, reveal]); // eslint-disable-line react-hooks/exhaustive-deps

  return <div className="diff-host" ref={host} />;
}
