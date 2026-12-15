import { Fragment, useEffect, useState, type ReactNode } from "react";
import { keysOf } from "../keys";
import type { Frame } from "./nav";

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
      <span className="crumb-path" title={`${text}\nClick to copy`} onClick={() => navigator.clipboard.writeText(text).then(() => setCopied(true), () => {})}>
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
  return (
    <div className="breadcrumb">
      <span className="crumbs">
        {stack.map((f, i) => (
          <Fragment key={i}>
            {i > 0 && <span className="crumb-sep">›</span>}
            <span className={`crumb${i === last ? " current" : ""}`} title={`${f.path}:${f.line}`} onClick={() => i < last && onTo(i)}>
              {f.label}
            </span>
          </Fragment>
        ))}
      </span>
      {here && <PlacePath key={here.path} text={here.line > 0 ? `${here.path}:${here.line}` : here.path} />}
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
