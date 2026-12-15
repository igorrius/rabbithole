import { useEffect, useMemo, useRef, useState } from "react";
import type { Frame } from "../nav/nav";
import { symbolLabel } from "../nav/symbols";
import type { Analysis, Hint, RouteTree as Tree } from "../types";
import { hintsOn } from "../guide/hints";
import { firstOccurrence, framesTo, initialExpanded, nodeStatus, panelMessage, unseenText, visibleRows, withAncestors, type Row } from "./routeState";

interface Props {
  analysis: Analysis;
  tree: Tree | null;
  hasGoFiles: boolean;
  reviewed: Record<string, boolean>;
  hints: Hint[];
  /** Opens the window with the modules, at one of them if given. */
  onModules: (id?: string) => void;
  /** Modules the guide proposes. */
  drafts: number;
  /** Lets the guide write a module for handlers that are not visible; absent if it cannot. */
  onFind?: () => void;
  onDive: (frames: Frame[]) => void;
  /** Opens the old file at a deleted declaration. */
  onDeleted: (path: string, oldLine: number) => void;
}

/** Routes from entry points to the changed code, like a call hierarchy. */
export function RouteTree({ analysis, tree, hasGoFiles, reviewed, hints, onModules, drafts, onFind, onDive, onDeleted }: Props) {
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<string | null>(null);
  const [showTests, setShowTests] = useState(false);
  const [showDeleted, setShowDeleted] = useState(false);
  const [showProblems, setShowProblems] = useState(false);
  const [showUnseen, setShowUnseen] = useState(false);
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (tree) setExpanded(initialExpanded(tree));
  }, [tree]);

  const routeRows = useMemo(() => (tree ? visibleRows(tree.routes, "r", expanded) : []), [tree, expanded]);
  const testRows = useMemo(() => (tree && showTests ? visibleRows(tree.tests, "t", expanded) : []), [tree, expanded, showTests]);
  const rows = useMemo(() => [...routeRows, ...testRows], [routeRows, testRows]);

  useEffect(() => {
    box.current?.querySelector(".tree-row.active")?.scrollIntoView({ block: "nearest" });
  }, [selected]);

  const toggle = (key: string, open?: boolean) =>
    setExpanded((s) => {
      const n = new Set(s);
      if (open ?? !n.has(key)) n.add(key);
      else n.delete(key);
      return n;
    });

  const activate = (r: Row) => {
    if (r.node.repeat) {
      const first = firstOccurrence(r.route, r.node.symbol.id, r.key.split(".")[0]);
      if (first) {
        setExpanded((s) => withAncestors(s, first));
        setSelected(first);
      }
    } else setSelected(r.key);
    onDive(framesTo(r.route, r.path));
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    const i = rows.findIndex((r) => r.key === selected);
    const row = rows[i];
    const go = (j: number) => rows[j] && setSelected(rows[j].key);
    if (e.key === "ArrowDown") go(i + 1);
    else if (e.key === "ArrowUp") go(Math.max(i - 1, 0));
    else if (e.key === "ArrowRight" && row && !e.altKey) {
      if (row.node.children?.length && !expanded.has(row.key)) toggle(row.key, true);
      else if (row.node.children?.length) go(i + 1);
    } else if (e.key === "ArrowLeft" && row && !e.altKey) {
      const parent = row.key.lastIndexOf(".");
      if (expanded.has(row.key)) toggle(row.key, false);
      else if (parent > 0) setSelected(row.key.slice(0, parent));
    } else if (e.key === "Enter" && row) activate(row);
    else return;
    e.preventDefault();
  };

  const message = panelMessage(analysis, tree, hasGoFiles);
  const incomplete = analysis.state === "ready" && analysis.mode !== "full";

  const renderRow = (r: Row) => {
    const status = nodeStatus(r.node, reviewed);
    const kids = r.node.children?.length ?? 0;
    return (
      <div
        key={r.key}
        className={`tree-row route-row${r.key === selected ? " active" : ""}${r.node.change ? " changed" : ""}${r.depth === 0 ? " entry" : ""}`}
        style={{ paddingLeft: 6 + r.depth * 12 }}
        title={`${r.node.symbol.signature}\n${r.node.symbol.loc.path}:${r.node.symbol.loc.line}${r.node.via === "dynamic" ? "\ncalled through an interface or function value" : ""}${r.node.when ? `\ncalled ${r.node.when}` : ""}`}
        onClick={() => activate(r)}
      >
        <span
          className="caret"
          onClick={(e) => {
            if (!kids) return;
            e.stopPropagation();
            toggle(r.key);
          }}
        >
          {kids > 0 ? (expanded.has(r.key) ? "▾" : "▸") : ""}
        </span>
        <span className="fname">
          {r.label}
          {r.depth === 0 && r.node.symbol.kind !== "handler" && r.label !== symbolLabel(r.node.symbol) && <span className="route-symbol"> {symbolLabel(r.node.symbol)}</span>}
        </span>
        {r.depth === 0 && <button className="route-kind" tabIndex={-1} title="What finds such routes" onClick={(e) => (e.stopPropagation(), onModules(r.route.entry.kind))}>{r.route.entry.tag}</button>}
        {hintsOn(r.node, hints, expanded.has(r.key)).length > 0 && (
          <span className="hinted" title="The guide suggests to look here">
            ⚠
          </span>
        )}
        <span className={`mark mark-${status}`} title={r.node.repeat ? "Shown above" : undefined}>
          {r.node.repeat ? "↑" : status === "reviewed" ? "✓" : status === "changed" ? "●" : ""}
        </span>
      </div>
    );
  };

  return (
    <div className="route-tree" ref={box} tabIndex={0} onKeyDown={onKeyDown}>
      <div className="panel-title routes-title">
        Routes{tree ? ` (${tree.routes.length + tree.hiddenEntries})` : ""}
        <button className="guide-small" onClick={() => onModules()} title="What finds entry points: HTTP, gRPC, Kafka and others">
          Modules
        </button>
      </div>
      {incomplete && (
        <div className="route-banner">
          <div onClick={() => setShowProblems((v) => !v)}>
            ⚠ {analysis.mode === "ast" ? "The code could not be type-checked: no call graph." : "Some packages do not compile: routes may be incomplete."}
            {analysis.problems.length > 0 && <span className="link"> {showProblems ? "Hide" : "Details"}</span>}
          </div>
          {showProblems &&
            analysis.problems.map((p, i) => (
              <div key={i} className="route-problem">
                <b>{p.package}</b> {p.message}
              </div>
            ))}
        </div>
      )}
      {drafts > 0 && (
        <div className="route-banner link" onClick={() => onModules()}>
          {drafts === 1 ? "A module is" : `${drafts} modules are`} waiting for your decision
        </div>
      )}
      {analysis.unseen.length > 0 && (
        <div className="route-banner">
          <div onClick={() => setShowUnseen((v) => !v)} title="The handler is passed in from elsewhere, for example through a wrapper of the library">
            {unseenText(analysis.unseen)}
            <span className="link"> {showUnseen ? "Hide" : "Show"}</span>
          </div>
          {onFind && drafts === 0 && (
            <button onClick={onFind} title="The guide writes a module that knows your wrapper. You decide whether to use it.">
              Find them with the guide
            </button>
          )}
          {showUnseen &&
            analysis.unseen.map((u, i) => (
              <div key={i} className="route-problem link" onClick={() => onDive([{ path: u.site.path, line: u.site.line, col: u.site.col, label: u.label }])}>
                {u.label} <span className="ctx-dim">{`${u.site.path}:${u.site.line}`}</span>
              </div>
            ))}
        </div>
      )}
      {message && <div className="empty">{message}</div>}
      {routeRows.map(renderRow)}
      {tree && tree.hiddenEntries > 0 && <div className="route-more">{tree.hiddenEntries} more entry points lead here</div>}
      {tree?.truncated && <div className="route-more">Long routes are shortened</div>}
      {tree && tree.tests.length > 0 && (
        <div className="tree-row tree-dir" onClick={() => setShowTests((v) => !v)}>
          <span className="caret">{showTests ? "▾" : "▸"}</span> Tests ({tree.tests.length + tree.hiddenTests})
        </div>
      )}
      {testRows.map(renderRow)}
      {showTests && tree && (tree.hiddenTests > 0 || tree.testsTruncated) && (
        <div className="route-more">{tree.hiddenTests > 0 ? `${tree.hiddenTests} more tests lead here` : "Long routes are shortened"}</div>
      )}
      {tree && tree.deleted.length > 0 && (
        <div className="tree-row tree-dir" onClick={() => setShowDeleted((v) => !v)}>
          <span className="caret">{showDeleted ? "▾" : "▸"}</span> Deleted ({tree.deleted.length})
        </div>
      )}
      {showDeleted &&
        tree?.deleted.map((d) => (
          <div key={d.id} className="tree-row route-row" style={{ paddingLeft: 24 }} title={d.signature} onClick={() => onDeleted(d.loc.path, d.loc.line)}>
            <span className="fname deleted">{`${d.pkg.split("/").pop()}.${d.name}`}</span>
          </div>
        ))}
    </div>
  );
}
