import { Fragment, useEffect, useState, type ReactNode } from "react";
import { bridge } from "../editor";
import { keysOf } from "../keys";
import { isLibrary, libraryKind, shownPath } from "./library";
import { shownLevels, type Frame } from "./nav";

interface Props {
  stack: Frame[];
  onTo: (index: number) => void;
  /** Missing when there is nothing to go forward to. */
  onForward?: () => void;
  /** Extra buttons for the file on screen. */
  children?: ReactNode;
}

/** Where the current place is in the repository. Too long a path loses its beginning, not the file name. */
function PlacePath({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  return (
    <>
      <span className="crumb-path" title={`${text}\nClick to copy`} onClick={() => bridge.copy(text).then(() => setCopied(true), () => {})}>
        <bdi dir="ltr">{text}</bdi>
      </span>
      {copied && <span className="crumb-copied">✓ copied</span>}
    </>
  );
}

/** The dive path: every level is clickable, the last one is the current place. */
export function Breadcrumb({ stack, onTo, onForward, children }: Props) {
  const last = stack.length - 1;
  const here = stack[last];
  const [whole, setWhole] = useState(false);
  const levels = whole ? stack.map((_, i) => i) : shownLevels(stack.length);
  useEffect(() => setWhole(false), [stack.length]);
  return (
    <div className="breadcrumb">
      <span className={`crumbs${whole ? " whole" : ""}`}>
        {levels.map((i, n) => (
          <Fragment key={i ?? "more"}>
            {n > 0 && <span className="crumb-sep">›</span>}
            {i === null ? (
              <button className="crumb-more" onClick={() => setWhole(true)} title={`Show ${stack.length - levels.length + 1} more levels`}>
                …
              </button>
            ) : (
              <span className={`crumb${i === last ? " current" : ""}`} title={`${stack[i].label}\n${shownPath(stack[i].path)}:${stack[i].line}`} onClick={() => i < last && onTo(i)}>
                {stack[i].label}
              </span>
            )}
          </Fragment>
        ))}
      </span>
      {here && <PlacePath key={here.path} text={here.line > 0 ? `${shownPath(here.path)}:${here.line}` : shownPath(here.path)} />}
      {here && isLibrary(here.path) && (
        <span className="library-note" title="Read-only, and not part of the change under review">
          {libraryKind(here.path)}
        </span>
      )}
      <span className="crumb-gap" />
      {children}
      {last > 0 && (
        <button className="crumb-back" onClick={() => onTo(last - 1)} title={`One level up (${keysOf("back")} or Esc)`}>
          ← back
        </button>
      )}
      {onForward && (
        <button className="crumb-back" onClick={onForward} title={`Forward again (${keysOf("forward")})`}>
          forward →
        </button>
      )}
    </div>
  );
}
