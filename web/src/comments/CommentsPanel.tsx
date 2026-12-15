import type { Comment } from "../types";

interface Props {
  comments: Comment[];
  onJump: (c: Comment) => void;
}

/** All comments grouped by file; outdated ones listed separately. */
export function CommentsPanel({ comments, onJump }: Props) {
  const current = comments.filter((c) => !c.outdated);
  const outdated = comments.filter((c) => c.outdated);
  if (comments.length === 0) return <div className="empty">No comments yet. Click “+” in the gutter or press C on a line.</div>;

  const group = (list: Comment[]) => {
    const byFile = new Map<string, Comment[]>();
    for (const c of list) byFile.set(c.path, [...(byFile.get(c.path) ?? []), c]);
    return [...byFile.entries()].map(([path, cs]) => (
      <div key={path} className="cp-file">
        <div className="cp-path">{path}</div>
        {cs.map((c) => (
          <div key={c.id} className="cp-row" onClick={() => onJump(c)}>
            <span className={`kind-badge kind-${c.kind}`}>{c.kind}</span>
            <span className="cp-line">
              {c.side === "old" ? "−" : ""}
              {c.line}
            </span>
            <span className="cp-body">{c.body.split("\n")[0]}</span>
          </div>
        ))}
      </div>
    ));
  };

  return (
    <div className="comments-panel">
      {group(current)}
      {outdated.length > 0 && (
        <>
          <div className="panel-title">Outdated ({outdated.length})</div>
          <div className="outdated">{group(outdated)}</div>
        </>
      )}
    </div>
  );
}
