import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import type { Frame } from "../nav/nav";
import { incompleteText, isBroken, withoutProgram } from "../nav/analysisText";
import { baseName, symbolLabel } from "../nav/symbols";
import type { Analysis, Hint, Route, RouteTree as Tree } from "../types";
import { hintsOn } from "../guide/hints";
import { apartRoutes, structureOnly, firstOccurrence, framesTo, initialExpanded, matchRoutes, nodeStatus, panelMessage, splitLabel, unseenText, visibleRows, type Matches, withAncestors, type Row } from "./routeState";
import { keysOf } from "../keys";
import { Gear } from "../nav/Gear";
import { PathText } from "../nav/PathText";

interface Props {
  analysis: Analysis;
  tree: Tree | null;
  hasCode: boolean;
  /** The review has no files at all. */
  nothing?: boolean;
  /** Shows where language servers are installed. */
  onInstall: () => void;
  reviewed: Record<string, boolean>;
  hints: Hint[];
  /** Opens the window with the modules, at one of them if given. */
  onModules: (id?: string) => void;
  /** A route to show; a new object means a new request. */
  wanted: { index: number } | null;
  /** The field to search in, for the shortcut. */
  search: RefObject<HTMLInputElement | null>;
  /** Modules the guide proposes. */
  drafts: number;
  /** Lets the guide write a module for handlers that are not visible; absent if it cannot. */
  onFind?: () => void;
  onDive: (frames: Frame[]) => void;
  /** Opens the old file at a deleted declaration. */
  onDeleted: (path: string, oldLine: number) => void;
}

/** Routes from entry points to the changed code, like a call hierarchy. */
export function RouteTree({ analysis, tree, hasCode, nothing, onInstall, reviewed, hints, wanted, search, onModules, drafts, onFind, onDive, onDeleted }: Props) {
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<string | null>(null);
  const [showTests, setShowTests] = useState(false);
  const [showDeleted, setShowDeleted] = useState(false);
  const [showProblems, setShowProblems] = useState(false);
  const [showApart, setShowApart] = useState(true);
  const [showUnseen, setShowUnseen] = useState(false);
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (tree) setExpanded(initialExpanded(tree));
  }, [tree]);

  const [query, setQuery] = useState("");
  const hits = useMemo(() => (tree ? matchRoutes(tree.routes, "r", query) : null), [tree, query]);
  const testHits = useMemo(() => (tree ? matchRoutes(tree.tests, "t", query) : null), [tree, query]);
  const testsOpen = showTests || (testHits?.roots.size ?? 0) > 0;
  // A search opens what it needs and forgets it afterwards.
  const opened = useMemo(() => new Set([...expanded, ...(hits?.open ?? []), ...(testHits?.open ?? [])]), [expanded, hits, testHits]);
  const rowsOf = (routes: Route[], prefix: string, found: Matches | null) => visibleRows(routes, prefix, opened).filter((x) => !found || found.roots.has(x.key.split(".")[0]));
  const routeRows = useMemo(() => (tree ? rowsOf(tree.routes, "r", hits) : []), [tree, opened, hits]);
  const testRows = useMemo(() => (tree && testsOpen ? rowsOf(tree.tests, "t", testHits) : []), [tree, opened, testsOpen, testHits]);
  const apart = useMemo(() => (tree ? apartRoutes(tree) : []), [tree]);
  const apartHits = useMemo(() => matchRoutes(apart, "a", query), [apart, query]);
  const apartOpen = showApart || (apartHits?.roots.size ?? 0) > 0;
  const apartRows = useMemo(() => (apartOpen ? rowsOf(apart, "a", apartHits) : []), [apart, apartOpen, opened, apartHits]);
  const rows = useMemo(() => [...routeRows, ...apartRows, ...testRows], [routeRows, apartRows, testRows]);
  useEffect(() => {
    if (query.trim()) setSelected(rows[0]?.key ?? null);
  }, [query]);

  useEffect(() => {
    box.current?.querySelector(".tree-row.active")?.scrollIntoView({ block: "nearest" });
  }, [selected]);

  useEffect(() => {
    if (!wanted) return;
    setQuery("");
    setSelected(`r${wanted.index}`);
  }, [wanted]);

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
    const inField = e.target === search.current;
    if (inField && e.key === "Escape") {
      setQuery("");
      search.current?.blur();
      e.preventDefault();
      return;
    }
    if (inField && !["ArrowUp", "ArrowDown", "Enter"].includes(e.key)) return;
    const i = rows.findIndex((r) => r.key === selected);
    const row = rows[i];
    const go = (j: number) => rows[j] && setSelected(rows[j].key);
    if (e.key === "ArrowDown") go(i + 1);
    else if (e.key === "ArrowUp") go(Math.max(i - 1, 0));
    else if (e.key === "ArrowRight" && row && !e.altKey) {
      if (row.node.children?.length && !opened.has(row.key)) toggle(row.key, true);
      else if (row.node.children?.length) go(i + 1);
    } else if (e.key === "ArrowLeft" && row && !e.altKey) {
      const parent = row.key.lastIndexOf(".");
      if (opened.has(row.key)) toggle(row.key, false);
      else if (parent > 0) setSelected(row.key.slice(0, parent));
    } else if (e.key === "Enter" && row) activate(row);
    else return;
    e.preventDefault();
  };

  const message = panelMessage(analysis, tree, hasCode, nothing);
  const bare = analysis.state === "ready" ? withoutProgram(analysis.problems) : "";
  const incomplete = analysis.state === "ready" ? incompleteText(analysis) : "";

  const renderRow = (r: Row) => {
    const status = nodeStatus(r.node, reviewed);
    const kids = r.node.children?.length ?? 0;
    const split = r.depth === 0 ? splitLabel(r.label) : null;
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
          {kids > 0 ? (opened.has(r.key) ? "▾" : "▸") : ""}
        </span>
        <span className={`fname${split ? " split" : ""}`}>
          {split ? (
            <>
              {split[0] && <span className="route-method">{split[0]}</span>}
              <span className="route-path">
                <bdi dir="ltr">{split[1]}</bdi>
              </span>
            </>
          ) : (
            r.label
          )}
          {r.route.entry.kind === "apart" && <span className="route-symbol"> {baseName(r.node.symbol.loc.path)}</span>}
          {r.depth === 0 && r.node.symbol.kind !== "handler" && r.label !== symbolLabel(r.node.symbol) && <span className="route-symbol"> {symbolLabel(r.node.symbol)}</span>}
        </span>
        {r.depth === 0 && r.route.entry.tag && <button className="route-kind" tabIndex={-1} title="What finds such routes" onClick={(e) => (e.stopPropagation(), onModules(r.route.entry.kind))}>{r.route.entry.tag}</button>}
        {hintsOn(r.node, hints, opened.has(r.key)).length > 0 && (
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
      <div className="routes-top">
        <div className="panel-title routes-title">
          <span>Routes{tree ? ` (${hits ? `${hits.roots.size} of ` : ""}${tree.routes.length + tree.hiddenEntries})` : ""}</span>
          <button className="panel-button" onClick={() => onModules()} title="Entry point modules: what finds HTTP, gRPC, Kafka and other routes">
            <Gear /> Modules
          </button>
        </div>
        {tree && tree.routes.length + tree.tests.length + tree.apart.length > 0 && (
          <input
            ref={search}
            className="route-search"
            type="search"
            value={query}
            placeholder={`Find a route (${keysOf("routes")})`}
            title="By method, path, topic or any function on the way"
            aria-label="Find a route"
            spellCheck={false}
            onChange={(e) => setQuery(e.target.value)}
          />
        )}
      </div>
      {incomplete && (
        <div className={`route-banner${isBroken(analysis) ? "" : " calm"}`}>
          <div>
            {incomplete}
            {analysis.problems.length > 0 && (
              <>
                {" "}
                <button className="banner-action" onClick={() => setShowProblems((v) => !v)}>
                  {showProblems ? "Hide" : "Details"}
                </button>
              </>
            )}
          </div>
          {showProblems &&
            analysis.problems.map((p, i) => (
              <div key={i} className="route-problem">
                <b>{p.package}</b> {p.message}
              </div>
            ))}
        </div>
      )}
      {bare && (
        <div className="route-banner calm">
          <div>For routes and navigation in {bare} its language server is needed.</div>
          <button onClick={onInstall} title="Opens the settings, where you see what would be downloaded from where">
            Install…
          </button>
        </div>
      )}
      {drafts > 0 && (
        <div className="route-banner">
          <button className="banner-action" onClick={() => onModules()}>
            {drafts === 1 ? "A module is" : `${drafts} modules are`} waiting for your decision
          </button>
        </div>
      )}
      {analysis.unseen.length > 0 && (
        <div className="route-banner">
          <div title="The handler is passed in from elsewhere, for example through a wrapper of the library">
            {unseenText(analysis.unseen)}
{" "}
            <button className="banner-action" onClick={() => setShowUnseen((v) => !v)}>
              {showUnseen ? "Hide" : "Show"}
            </button>
          </div>
          {onFind && drafts === 0 && (
            <button onClick={onFind} title="The guide writes a module that knows your wrapper. You decide whether to use it.">
              Find them with the guide
            </button>
          )}
          {showUnseen &&
            analysis.unseen.map((u, i) => (
              <button key={i} className="route-unseen" onClick={() => onDive([{ path: u.site.path, line: u.site.line, col: u.site.col, label: u.label }])}>
                <span>{u.label}</span>
                <PathText path={`${u.site.path}:${u.site.line}`} />
              </button>
            ))}
        </div>
      )}
      {message && <div className="empty">{message}</div>}
      {hits && rows.length === 0 && <div className="route-more">No route has all of these words</div>}
      {routeRows.map(renderRow)}
      {tree && !hits && tree.hiddenEntries > 0 && <div className="route-more">{tree.hiddenEntries} more entry points lead here</div>}
      {tree?.truncated && !hits && <div className="route-more">Long routes are shortened</div>}
      {apart.length > 0 && (!hits || apartHits!.roots.size > 0) && (
        <div className="tree-row tree-dir route-part" onClick={() => setShowApart((v) => !v)}>
          <span className="caret">{apartOpen ? "▾" : "▸"}</span> Without routes ({apart.length})
        </div>
      )}
      {apartOpen && !apartHits && apart.length > 0 && <div className="route-more">What calls {structureOnly(analysis.languages)} code is not known yet</div>}
      {apartRows.map(renderRow)}
      {tree && tree.tests.length > 0 && (!hits || testHits!.roots.size > 0) && (
        <div className="tree-row tree-dir route-part" onClick={() => setShowTests((v) => !v)}>
          <span className="caret">{testsOpen ? "▾" : "▸"}</span> Tests ({tree.tests.length + tree.hiddenTests})
        </div>
      )}
      {testRows.map(renderRow)}
      {testsOpen && !testHits && tree && (tree.hiddenTests > 0 || tree.testsTruncated) && (
        <div className="route-more">{tree.hiddenTests > 0 ? `${tree.hiddenTests} more tests lead here` : "Long routes are shortened"}</div>
      )}
      {tree && !hits && tree.deleted.length > 0 && (
        <div className="tree-row tree-dir route-part" onClick={() => setShowDeleted((v) => !v)}>
          <span className="caret">{showDeleted ? "▾" : "▸"}</span> Deleted ({tree.deleted.length})
        </div>
      )}
      {showDeleted && !hits &&
        tree?.deleted.map((d) => (
          <div key={d.id} className="tree-row route-row" style={{ paddingLeft: 22 }} title={d.signature} onClick={() => onDeleted(d.loc.path, d.loc.line)}>
            <span className="fname deleted">{`${d.pkg.split("/").pop()}.${d.name}`}</span>
          </div>
        ))}
    </div>
  );
}
