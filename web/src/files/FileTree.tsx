import { useEffect, useMemo, useRef, useState } from "react";
import { hintsByPath } from "../guide/hints";
import { countByPath } from "../markers/markers";
import type { FileSummary, Hint, Marker } from "../types";
import { keysOf } from "../keys";
import { above, buildTree, testClass, type TreeNode } from "./buildTree";
import { fileMark } from "./reviewed";

const STATUS_LETTER: Record<string, string> = {
  added: "A", deleted: "D", modified: "M", renamed: "R", binary: "B", mode: "X",
};

interface Props {
  files: FileSummary[];
  /** Every file of the project, once it is known. */
  all: string[] | null;
  mode: "changed" | "all";
  onMode: (mode: "changed" | "all") => void;
  active: string | null;
  /** A request to point at a file; a new object means a new request. */
  wanted: { path: string } | null;
  reviewed: Record<string, boolean>;
  hints: Hint[];
  markers: Marker[];
  onOpen: (path: string) => void;
  /** Keeps its tab open. */
  onKeep: (path: string) => void;
  onToggleReviewed: (f: FileSummary) => void;
}

/** The changed files, or the whole project with the changed ones marked. */
export function FileTree({ files, all, mode, onMode, active, wanted, reviewed, hints, markers, onOpen, onKeep, onToggleReviewed }: Props) {
  const changedTree = useMemo(() => buildTree(files.map((f) => f.path)), [files]);
  // Deleted files are not in the commit, but the reviewer looks for them too.
  const allTree = useMemo(() => all && buildTree([...new Set([...all, ...files.map((f) => f.path)])]), [all, files]);
  const changedDirs = useMemo(() => new Set(files.flatMap((f) => above(f.path))), [files]);
  const byPath = useMemo(() => new Map(files.map((f) => [f.path, f])), [files]);
  const hinted = useMemo(() => hintsByPath(hints), [hints]);
  const flagged = useMemo(() => countByPath(markers), [markers]);
  // The few changed files are shown open, the many of the project closed.
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const isOpen = (p: string) => (mode === "all" ? expanded.has(p) : !collapsed.has(p));
  const toggle = (p: string) =>
    (mode === "all" ? setExpanded : setCollapsed)((s) => {
      const n = new Set(s);
      if (!n.delete(p)) n.add(p);
      return n;
    });

  // The file on screen is always to be found in the tree.
  const box = useRef<HTMLDivElement>(null);
  const reveal = useRef(false);
  const point = useRef<string | null>(null);
  useEffect(() => {
    if (!active) return;
    const dirs = above(active);
    setExpanded((s) => (dirs.every((d) => s.has(d)) ? s : new Set([...s, ...dirs])));
    reveal.current = true;
  }, [active, mode]);
  useEffect(() => {
    const row = reveal.current && box.current?.querySelector(".tree-file.active");
    if (!row) return;
    reveal.current = false;
    row.scrollIntoView({ block: "nearest" });
  });
  useEffect(() => {
    if (!wanted) return;
    point.current = wanted.path;
    setExpanded((s) => new Set([...s, ...above(wanted.path)]));
  }, [wanted]);
  // Runs on every change: the list of all files may still be on its way.
  useEffect(() => {
    const row = mode === "all" && point.current && box.current?.querySelector(`.tree-file[data-path="${CSS.escape(point.current)}"]`);
    if (!row) return;
    point.current = null;
    row.scrollIntoView({ block: "center" });
    row.animate([{ backgroundColor: "var(--accent)" }, { backgroundColor: "var(--accent)", offset: 0.2 }, {}], 1200);
  });

  const render = (nodes: TreeNode[], depth: number): React.ReactNode =>
    nodes.map((n) => {
      const pad = { paddingLeft: 8 + depth * 12 };
      if (n.kind === "dir") {
        const open = isOpen(n.path);
        return (
          <div key={"d:" + n.path}>
            <div className="tree-row tree-dir" style={pad} onClick={() => toggle(n.path)}>
              <span className="caret">{open ? "▾" : "▸"}</span> <span className="dir-name">{n.name}</span>
              {mode === "all" && changedDirs.has(n.path) && <span className="dir-changed" title="Has changed files" />}
            </div>
            {open && render(n.children, depth + 1)}
          </div>
        );
      }
      const f = byPath.get(n.path);
      if (!f)
        return (
          <div key={"f:" + n.path} className={`tree-row tree-file unchanged${testClass(n.path)}${active === n.path ? " active" : ""}`} data-path={n.path} style={pad} onClick={() => onOpen(n.path)} onDoubleClick={() => onKeep(n.path)} title={n.path}>
            <span className="st" />
            <span className="fname">{n.name}</span>
          </div>
        );
      const mark = fileMark(f.hunks, reviewed);
      return (
        <div
          key={"f:" + n.path}
          className={`tree-row tree-file${testClass(n.path)}${active === n.path ? " active" : ""}${mark.state === "done" ? " done" : ""}`}
          data-path={n.path}
          style={pad}
          onClick={() => onOpen(n.path)}
          onDoubleClick={() => onKeep(n.path)}
          title={f.oldPath && f.oldPath !== f.newPath && f.newPath ? `${f.oldPath} → ${f.newPath}` : n.path}
        >
          <span className={`st st-${f.status}`}>{STATUS_LETTER[f.status]}</span>
          <span className="fname">{n.name}</span>
          {hinted.has(n.path) && (
            <span className="hinted" title={`The guide suggests to look at ${hinted.get(n.path)} ${hinted.get(n.path) === 1 ? "place" : "places"} here`}>
              ⚠
            </span>
          )}
          {flagged.has(n.path) && (
            <span className="flagged" title={`The rules have found ${flagged.get(n.path)} ${flagged.get(n.path) === 1 ? "thing" : "things"} to look at here; see Markers below`}>
              ⚑{flagged.get(n.path)}
            </span>
          )}
          <span className="counts">
            {f.added > 0 && <span className="plus">+{f.added}</span>}
            {f.deleted > 0 && <span className="minus">−{f.deleted}</span>}
          </span>
          <span
            className={`mark mark-${mark.state}${f.hunks.length ? " mark-toggle" : ""}`}
            title={f.hunks.length ? `${f.hunks.filter((h) => reviewed[h]).length} of ${f.hunks.length} changes reviewed. Click to ${mark.state === "done" ? "unmark" : "mark"} the whole file (${keysOf("fileReviewed")} in the code)` : undefined}
            onDoubleClick={(e) => e.stopPropagation()}
            onClick={(e) => {
              if (!f.hunks.length) return;
              e.stopPropagation();
              onToggleReviewed(f);
            }}
          >
            {mark.text}
          </span>
        </div>
      );
    });

  return (
    <div className="file-tree" ref={box}>
      <div className="panel-title files-title">
        <span className="segments" role="tablist" aria-label="Which files to show">
          <button role="tab" aria-selected={mode === "changed"} onClick={() => onMode("changed")}>
            Changed ({files.length})
          </button>
          <button role="tab" aria-selected={mode === "all"} onClick={() => onMode("all")} title="The whole project at the commit under review, read-only">
            All files
          </button>
        </span>
      </div>
      {mode === "changed" ? render(changedTree, 0) : allTree ? render(allTree, 0) : <div className="empty">Loading files…</div>}
    </div>
  );
}
