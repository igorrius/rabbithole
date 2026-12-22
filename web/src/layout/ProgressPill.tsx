import type { ReactNode } from "react";

interface Props {
  /** How much is done, from 0 to 1. */
  part: number;
  className?: string;
  title?: string;
  children: ReactNode;
}

/** Work that is going on, told in the header: it fills up behind its text. */
export function ProgressPill({ part, className = "", title, children }: Props) {
  return (
    <span className={`indexing ${className}`.trim()} role="status" title={title}>
      <span className="indexing-bar" style={{ width: `${part * 100}%` }} />
      <span className="spinner" />
      <span className="indexing-text">{children}</span>
    </span>
  );
}
