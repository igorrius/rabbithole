import { useState } from "react";
import { advice } from "../guide/answer";
import { Linked } from "../guide/Rendered";
import type { CodeLinks } from "../guide/names";
import { PathText } from "../nav/PathText";
import type { Comment } from "../types";
import { CommentText } from "./CommentBox";
import { byState, STATUS, unchecked } from "./checks";

interface Props {
  comments: Comment[];
  /** The commit under review. */
  head: string;
  /** Whether the guide can check them. */
  canCheck: boolean;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onJump: (c: Comment) => void;
  /** Asks the guide which ones are settled; resolves with the problem, if there is one. */
  onCheck: () => Promise<{ problem?: string; detail?: string }>;
  onSettle: (c: Comment, settled: boolean) => void;
}

/** All comments of the review by file; after new commits, what is left of them. */
export function CommentsPanel({ comments, head, canCheck, links, onOpen, onJump, onCheck, onSettle }: Props) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [showSettled, setShowSettled] = useState(false);
  if (comments.length === 0) return <div className="empty">No comments yet. Click “+” in the gutter or press C on a line.</div>;

  const { proposed, current, changed, settled } = byState(comments);
  const left = unchecked(comments, head).length;
  const check = async () => {
    setBusy(true);
    const r = await onCheck().catch((e) => ({ problem: "failed", detail: String((e as Error).message ?? e) }));
    const help = r.problem ? advice(r.problem, r.detail ?? "") : null;
    setProblem(help ? [help.text, help.command].filter(Boolean).join(" ") : "");
    setBusy(false);
  };

  const row = (c: Comment) => (
    <div key={c.id} className={`cp-item${c.check && c.check.status !== "open" && !c.settled ? " to-confirm" : ""}`}>
      <div className="cp-row" onClick={() => onJump(c)}>
        <span className={`kind-badge kind-${c.kind}`}>{c.kind}</span>
        <span className="cp-line">
          {c.side === "old" ? "−" : ""}
          {c.line}
        </span>
        <span className="cp-body" onClick={(e) => e.target instanceof Element && e.target.closest(".guide-link") && e.stopPropagation()}>
          <CommentText c={c} text={c.body.split("\n")[0]} links={links} onOpen={onOpen} />
        </span>
        {(c.headSha !== head || c.settled) && (
          <span className="cp-tools" onClick={(e) => e.stopPropagation()}>
            {c.settled ? (
              <button onClick={() => onSettle(c, false)}>Reopen</button>
            ) : (
              <>
                <button onClick={() => onSettle(c, true)} title="Nothing is left to do: fold it and leave it out of the report">
                  Settle
                </button>
                {c.check && c.check.status !== "open" && (
                  <button onClick={() => onSettle(c, false)} title="The guide is wrong: the comment stays open">
                    Still open
                  </button>
                )}
              </>
            )}
          </span>
        )}
      </div>
      {c.check && !c.settled && (
        <div className="cp-check">
          <span className={`status status-${c.check.status}`}>{STATUS[c.check.status]}</span>
          <span>{c.check.by === "reviewer" ? "as you said" : <Linked text={c.check.reason} links={links} onOpen={onOpen} near={{ path: c.path, line: c.line }} />}</span>
        </div>
      )}
    </div>
  );
  const group = (list: Comment[]) => {
    const byFile = new Map<string, Comment[]>();
    for (const c of list) byFile.set(c.path, [...(byFile.get(c.path) ?? []), c]);
    return [...byFile.entries()].map(([path, cs]) => (
      <div key={path} className="cp-file">
        <PathText path={path} className="cp-path" />
        {cs.map(row)}
      </div>
    ));
  };
  const part = (title: string, list: Comment[], className = "") =>
    list.length > 0 && (
      <>
        <div className="panel-title">
          {title} ({list.length})
        </div>
        <div className={className}>{group(list)}</div>
      </>
    );

  return (
    <div className="comments-panel">
      {((left > 0 && canCheck) || problem) && (
        <div className="cp-news" role="status">
          <span>{problem || `The code has changed since ${left === 1 ? "1 comment was" : `${left} comments were`} written.`}</span>
          <button onClick={() => void check()} disabled={busy}>
            {busy ? "Checking…" : "Check what is fixed"}
          </button>
        </div>
      )}
      {part("To confirm", proposed)}
      {group(current)}
      {part("The line has changed", changed, "outdated")}
      {settled.length > 0 && (
        <>
          <button className="guide-toggle panel-title" onClick={() => setShowSettled(!showSettled)} aria-expanded={showSettled}>
            {showSettled ? "▾" : "▸"} Settled ({settled.length})
          </button>
          {showSettled && <div className="outdated">{group(settled)}</div>}
        </>
      )}
    </div>
  );
}
