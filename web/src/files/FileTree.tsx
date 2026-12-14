import { useMemo, useState } from "react";
import type { FileSummary } from "../types";
import { buildTree, type TreeNode } from "./buildTree";

const STATUS_LETTER: Record<string, string> = {
  added: "A", deleted: "D", modified: "M", renamed: "R", binary: "B", mode: "X",
};

interface Props {
  files: FileSummary[];
  active: string | null;
  reviewed: Record<string, boolean>;
  onOpen: (path: string) => void;
}

export function isFileReviewed(f: FileSummary, reviewed: Record<string, boolean>): boolean {
  return f.hunks.length > 0 && f.hunks.every((h) => reviewed[h]);
}

export function FileTree({ files, active, reviewed, onOpen }: Props) {
  const tree = useMemo(() => buildTree(files.map((f) => f.path)), [files]);
  const byPath = useMemo(() => new Map(files.map((f) => [f.path, f])), [files]);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());

  const toggle = (p: string) =>
    setCollapsed((s) => {
      const n = new Set(s);
      n.has(p) ? n.delete(p) : n.add(p);
      return n;
    });

  const render = (nodes: TreeNode[], depth: number): React.ReactNode =>
    nodes.map((n) => {
      const pad = { paddingLeft: 8 + depth * 12 };
      if (n.kind === "dir") {
        const open = !collapsed.has(n.path);
        return (
          <div key={"d:" + n.path}>
            <div className="tree-row tree-dir" style={pad} onClick={() => toggle(n.path)}>
              <span className="caret">{open ? "▾" : "▸"}</span> {n.name}
            </div>
            {open && render(n.children, depth + 1)}
          </div>
        );
      }
      const f = byPath.get(n.path)!;
      const done = isFileReviewed(f, reviewed);
      return (
        <div
          key={"f:" + n.path}
          className={`tree-row tree-file${active === n.path ? " active" : ""}${done ? " done" : ""}`}
          style={pad}
          onClick={() => onOpen(n.path)}
          title={f.oldPath && f.oldPath !== f.newPath && f.newPath ? `${f.oldPath} → ${f.newPath}` : n.path}
        >
          <span className={`st st-${f.status}`}>{STATUS_LETTER[f.status]}</span>
          <span className="fname">{n.name}</span>
          <span className="counts">
            {f.added > 0 && <span className="plus">+{f.added}</span>}
            {f.deleted > 0 && <span className="minus">−{f.deleted}</span>}
          </span>
          <span className="mark">{done ? "✓" : "●"}</span>
        </div>
      );
    });

  return (
    <div className="file-tree">
      <div className="panel-title">Changed files ({files.length})</div>
      {render(tree, 0)}
    </div>
  );
}
