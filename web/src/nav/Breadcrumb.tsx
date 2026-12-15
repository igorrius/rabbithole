import { Fragment, type ReactNode } from "react";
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

/** The dive path: every level is clickable, the file of the current place is on the right. */
export function Breadcrumb({ stack, onTo, onForward, children }: Props) {
  const last = stack.length - 1;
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
      <span className="crumb-path">{stack[last]?.path}</span>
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
