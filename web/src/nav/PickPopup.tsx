import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { testClass } from "../files/buildTree";
import { filterRows } from "./filterRows";

export interface PickRow {
  text: string;
  place: string;
  /** The file of the place, to tell tests apart. */
  path?: string;
  /** Found by this too, though it is not shown. */
  find?: string;
  /** Shown at the end. */
  note?: string;
  title?: string;
  /** Heading of the rows it has in common with its neighbours. */
  group?: string;
}

interface Props {
  title: ReactNode;
  rows: PickRow[];
  /** What can be typed to filter. */
  hint?: string;
  /** newTab: picked with Ctrl or ⌘ held. */
  onPick: (index: number, newTab: boolean) => void;
  onClose: () => void;
}

const SHOWN = 300; // a longer list is for filtering, not for reading

/** A list of places to choose from. Typing filters it, arrows select, Enter picks, Esc closes. */
export function PickPopup({ title, rows, hint = "Type to filter by package, path or text…", onPick, onClose }: Props) {
  const [query, setQuery] = useState("");
  const [sel, setSel] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const found = useMemo(() => filterRows(rows, query), [rows, query]);
  const shown = found.slice(0, SHOWN);
  useEffect(() => {
    input.current?.focus();
  }, []);
  // Braces matter: browsers may return a promise here, and React would take it for a cleanup.
  useEffect(() => {
    list.current?.querySelector(".sel")?.scrollIntoView({ block: "nearest" });
  }, [sel, query]);

  return (
    <div className="qo-backdrop" onMouseDown={onClose}>
      <div
        className="qo usages"
        onMouseDown={(e) => {
          e.stopPropagation();
          if (e.target !== input.current) e.preventDefault(); // typing goes on after a click
        }}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "ArrowDown") setSel((s) => Math.min(s + 1, shown.length - 1));
          else if (e.key === "ArrowUp") setSel((s) => Math.max(s - 1, 0));
          else if (e.key === "Enter" && shown[sel] !== undefined) onPick(shown[sel], e.ctrlKey || e.metaKey);
          else if (e.key === "Escape") onClose();
          else return;
          e.preventDefault();
        }}
      >
        <div className="panel-title">
          {title}
          {query.trim() && ` · ${found.length} match`}
        </div>
        <input
          ref={input}
          value={query}
          placeholder={hint}
          spellCheck={false}
          onChange={(e) => {
            setQuery(e.target.value);
            setSel(0);
          }}
        />
        <div className="qo-list" ref={list}>
          {shown.map((row, i) => (
            <Fragment key={row}>
              {rows[row].group && rows[row].group !== rows[shown[i - 1]]?.group && <div className="qo-group">{rows[row].group}</div>}
              <div className={`qo-row${testClass(rows[row].path ?? "")}${i === sel ? " sel" : ""}`} title={rows[row].title} onMouseMove={() => setSel(i)} onClick={(e) => onPick(row, e.ctrlKey || e.metaKey)}>
                <span className="usage-text">{rows[row].text}</span>
                <span className="qo-dir">{rows[row].place}</span>
                {rows[row].note !== undefined && <span className="qo-note">{rows[row].note}</span>}
              </div>
            </Fragment>
          ))}
          {found.length === 0 && <div className="empty">No matches</div>}
          {found.length > SHOWN && <div className="route-more">{found.length - SHOWN} more, type to narrow the list</div>}
        </div>
      </div>
    </div>
  );
}
